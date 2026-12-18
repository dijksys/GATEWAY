package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gateway/internal/config"
	"gateway/internal/database"
	"gateway/internal/modules/auth"
	"gateway/internal/modules/users"
	"gateway/internal/shared/httpresp"
	"gateway/internal/shared/mailer"
	"gateway/internal/shared/middleware"
	"gateway/internal/shared/security"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := cfg.Validate(); err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	logger.Info("effective configuration",
		"app_env", cfg.AppEnv,
		"frontend_origin", cfg.FrontendOrigin,
		"google_redirect_url", cfg.GoogleRedirectURL,
		"google_oauth_enabled", cfg.GoogleOAuthEnabled,
	)
	if !cfg.IsProduction() && !cfg.IsLocalFrontendOrigin() {
		logger.Warn("FRONTEND_ORIGIN is not localhost in development: OAuth redirects will leave the local environment",
			"frontend_origin", cfg.FrontendOrigin)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, logger); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}

	if cfg.UsingMockMailer() {
		logger.Warn("RESEND_API_KEY is empty or dev_mock: OTP codes will be printed to logs")
	}
	if cfg.IsProduction() {
		if len(cfg.OTPSecret) < 32 || cfg.OTPSecret == "dev-otp-secret-change-me" || strings.HasPrefix(cfg.OTPSecret, "change-me") {
			logger.Warn("OTP_SECRET is weak or a placeholder; set a random 32+ byte secret in production")
		}
		if !cfg.CookieSecure {
			logger.Warn("COOKIE_SECURE is false in production: auth_session cookie will be sent over HTTP")
		}
		if cfg.TurnstileEnabled && cfg.UsingTestTurnstile() {
			logger.Warn("TURNSTILE_SECRET_KEY is a Cloudflare test key; replace it with your real secret key in production")
		}
	}

	var turnstileVerifier security.TurnstileVerifier = security.NewTurnstileVerifier(cfg.TurnstileSecretKey, 5*time.Second)
	if !cfg.TurnstileEnabled {
		if cfg.IsProduction() {
			logger.Warn("TURNSTILE_ENABLED=false is ignored in production: Turnstile stays enabled")
		} else {
			logger.Warn("TURNSTILE_ENABLED=false: bypassing Turnstile verification (non-production only)")
			turnstileVerifier = security.BypassTurnstileVerifier{}
		}
	}

	usersSvc := users.NewService(users.NewRepository(pool))
	sender := mailer.NewResendSender(cfg.ResendAPIKey, cfg.ResendFromEmail, logger)
	googleProvider, err := auth.NewGoogleOAuth(cfg)
	if err != nil {
		logger.Error("google oauth configuration failed", "error", err)
		os.Exit(1)
	}
	if googleProvider != nil {
		logger.Info("google oauth enabled")
	} else {
		logger.Info("google oauth disabled")
	}

	authSvc := auth.NewService(auth.NewRepository(pool), usersSvc, sender, turnstileVerifier, cfg, logger)
	authHandler := auth.NewHandler(authSvc, cfg, googleProvider)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", healthHandler(pool))
	// 30 peticiones por minuto y por IP a los endpoints de auth.
	auth.RegisterRoutes(mux, authHandler, authSvc, middleware.NewRateLimiter(30, time.Minute))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		httpresp.Error(w, http.StatusNotFound, "not_found", "Recurso no encontrado.")
	})

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           middleware.CORS(cfg.FrontendOrigin)(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("API listening", "addr", server.Addr, "env", cfg.AppEnv)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down API")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

func healthHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			httpresp.ErrorWithMeta(w, http.StatusServiceUnavailable, "db_unavailable",
				"La base de datos no está disponible.",
				map[string]any{"status": "degraded", "db": "down"})
			return
		}

		httpresp.OK(w, map[string]any{
			"status":  "ok",
			"db":      "up",
			"service": "gateway-api",
			"time":    time.Now().UTC().Format(time.RFC3339),
		})
	}
}
