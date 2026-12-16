package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port            string
	DatabaseURL     string
	ResendAPIKey    string
	ResendFromEmail string
	OTPSecret       string
	AppEnv          string
	CookieSecure    bool
	FrontendOrigin  string

	TurnstileSecretKey string
	TurnstileEnabled   bool

	OTPExpiry          time.Duration
	OTPCooldown        time.Duration
	OTPMaxAttempts     int
	SessionTTL         time.Duration
	RememberSessionTTL time.Duration
}

func Load() Config {
	return Config{
		Port:               getenv("PORT", "8080"),
		DatabaseURL:        getenv("DATABASE_URL", "postgres://gateway:gateway@localhost:5432/gateway?sslmode=disable"),
		ResendAPIKey:       strings.TrimSpace(os.Getenv("RESEND_API_KEY")),
		ResendFromEmail:    getenv("RESEND_FROM_EMAIL", "GATEWAY <onboarding@resend.dev>"),
		OTPSecret:          getenv("OTP_SECRET", "dev-otp-secret-change-me"),
		AppEnv:             getenv("APP_ENV", "development"),
		CookieSecure:       getenvBool("COOKIE_SECURE", false),
		FrontendOrigin:     getenv("FRONTEND_ORIGIN", "http://localhost:3000"),
		TurnstileSecretKey: getenv("TURNSTILE_SECRET_KEY", "1x0000000000000000000000000000000AA"),
		TurnstileEnabled:   getenvBool("TURNSTILE_ENABLED", true),
		OTPExpiry:          10 * time.Minute,
		OTPCooldown:        60 * time.Second,
		OTPMaxAttempts:     5,
		// Sesion de navegador (remember_me=false): respaldo corto en servidor.
		SessionTTL: 12 * time.Hour,
		// Sesion recordada (remember_me=true): 30 dias.
		RememberSessionTTL: 30 * 24 * time.Hour,
	}
}

func (c Config) IsProduction() bool {
	return strings.EqualFold(c.AppEnv, "production")
}

func (c Config) UsingMockMailer() bool {
	return c.ResendAPIKey == "" || c.ResendAPIKey == "dev_mock"
}

// UsingTestTurnstile indica si se configuró una de las secret keys oficiales de prueba de Cloudflare.
func (c Config) UsingTestTurnstile() bool {
	return strings.HasPrefix(c.TurnstileSecretKey, "1x0000000000") ||
		strings.HasPrefix(c.TurnstileSecretKey, "2x0000000000") ||
		strings.HasPrefix(c.TurnstileSecretKey, "3x0000000000")
}

func (c Config) SessionDuration(remember bool) time.Duration {
	if remember {
		return c.RememberSessionTTL
	}
	return c.SessionTTL
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
