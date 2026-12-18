package config

import (
	"errors"
	"net/url"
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

	GoogleOAuthEnabled bool
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string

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
		GoogleOAuthEnabled: getenvBool("GOOGLE_OAUTH_ENABLED", false),
		GoogleClientID:     strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURL:  getenv("GOOGLE_REDIRECT_URL", "http://localhost:3000/api/v1/auth/google/callback"),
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

// IsLocalFrontendOrigin indica si FRONTEND_ORIGIN apunta a loopback local.
func (c Config) IsLocalFrontendOrigin() bool {
	u, err := url.Parse(c.FrontendOrigin)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func normalizeFrontendOrigin(raw string, production bool) (string, error) {
	if raw == "" {
		return "", errors.New("FRONTEND_ORIGIN es obligatorio (por ejemplo http://localhost:3000)")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("FRONTEND_ORIGIN no debe contener espacios")
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("FRONTEND_ORIGIN debe ser una URL absoluta http/https válida")
	}
	if u.User != nil {
		return "", errors.New("FRONTEND_ORIGIN no debe incluir usuario ni contraseña")
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("FRONTEND_ORIGIN no debe incluir query")
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return "", errors.New("FRONTEND_ORIGIN no debe incluir fragmento")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("FRONTEND_ORIGIN debe ser solo un origen, sin ruta")
	}
	if production && u.Scheme != "https" {
		return "", errors.New("FRONTEND_ORIGIN debe usar https en producción")
	}
	u.Path = ""
	u.RawPath = ""
	return u.Scheme + "://" + u.Host, nil
}

// Validate comprueba y normaliza la configuración que debe ser válida al arrancar la API.
// Con GOOGLE_OAUTH_ENABLED=false no exige credenciales de Google.
func (c *Config) Validate() error {
	origin, err := normalizeFrontendOrigin(c.FrontendOrigin, c.IsProduction())
	if err != nil {
		return err
	}
	c.FrontendOrigin = origin

	if c.IsProduction() && !c.CookieSecure {
		return errors.New("COOKIE_SECURE debe ser true en producción (requiere HTTPS)")
	}

	if !c.GoogleOAuthEnabled {
		return nil
	}
	if c.GoogleClientID == "" || c.GoogleClientSecret == "" {
		return errors.New("GOOGLE_OAUTH_ENABLED=true requiere GOOGLE_CLIENT_ID y GOOGLE_CLIENT_SECRET")
	}
	if c.GoogleRedirectURL == "" {
		return errors.New("GOOGLE_OAUTH_ENABLED=true requiere GOOGLE_REDIRECT_URL")
	}
	if strings.ContainsAny(c.GoogleRedirectURL, " \t\r\n") {
		return errors.New("GOOGLE_REDIRECT_URL no debe contener espacios")
	}
	u, err := url.Parse(c.GoogleRedirectURL)
	if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Fragment != "" {
		return errors.New("GOOGLE_REDIRECT_URL debe ser una URL absoluta http/https válida")
	}
	return nil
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
