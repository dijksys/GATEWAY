package config

import (
	"strings"
	"testing"
)

func TestLoadGoogleOAuthDefaults(t *testing.T) {
	for _, key := range []string{"GOOGLE_OAUTH_ENABLED", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "GOOGLE_REDIRECT_URL"} {
		t.Setenv(key, "")
	}

	cfg := Load()
	if cfg.GoogleOAuthEnabled {
		t.Error("GOOGLE_OAUTH_ENABLED debe ser false por defecto")
	}
	if cfg.GoogleClientID != "" || cfg.GoogleClientSecret != "" {
		t.Errorf("Client ID/Secret deben estar vacíos por defecto: %q %q", cfg.GoogleClientID, cfg.GoogleClientSecret)
	}
	if cfg.GoogleRedirectURL != "http://localhost:3000/api/v1/auth/google/callback" {
		t.Errorf("GoogleRedirectURL por defecto = %q", cfg.GoogleRedirectURL)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("con Google deshabilitado Validate() no debe exigir credenciales: %v", err)
	}
}

func TestValidateGoogleOAuthEnabled(t *testing.T) {
	valid := Config{
		AppEnv:             "development",
		FrontendOrigin:     "http://localhost:3000",
		CookieSecure:       false,
		GoogleOAuthEnabled: true,
		GoogleClientID:     "client-id.apps.googleusercontent.com",
		GoogleClientSecret: "client-secret",
		GoogleRedirectURL:  "http://localhost:3000/api/v1/auth/google/callback",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("configuración válida rechazada: %v", err)
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantSub string
	}{
		{"sin client id", func(c *Config) { c.GoogleClientID = "" }, "GOOGLE_CLIENT_ID"},
		{"sin client secret", func(c *Config) { c.GoogleClientSecret = "" }, "GOOGLE_CLIENT_SECRET"},
		{"sin redirect url", func(c *Config) { c.GoogleRedirectURL = "" }, "GOOGLE_REDIRECT_URL"},
		{"redirect relativa", func(c *Config) { c.GoogleRedirectURL = "/api/v1/auth/google/callback" }, "GOOGLE_REDIRECT_URL"},
		{"redirect sin host", func(c *Config) { c.GoogleRedirectURL = "https:///callback" }, "GOOGLE_REDIRECT_URL"},
		{"redirect con esquema invalido", func(c *Config) { c.GoogleRedirectURL = "ftp://localhost/callback" }, "GOOGLE_REDIRECT_URL"},
		{"redirect con fragmento", func(c *Config) { c.GoogleRedirectURL = "http://localhost:3000/callback#x" }, "GOOGLE_REDIRECT_URL"},
		{"redirect con espacios", func(c *Config) { c.GoogleRedirectURL = "http://localhost:3000/callback x" }, "GOOGLE_REDIRECT_URL"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want error que mencione %q", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("Validate() error = %q, want mención a %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestValidateFrontendOriginLocalNormalizesTrailingSlash(t *testing.T) {
	cfg := Config{
		AppEnv:         "development",
		FrontendOrigin: "http://localhost:3000/",
		CookieSecure:   false,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.FrontendOrigin != "http://localhost:3000" {
		t.Errorf("FrontendOrigin = %q, want http://localhost:3000", cfg.FrontendOrigin)
	}
	if cfg.CookieSecure {
		t.Error("COOKIE_SECURE=false debe permitirse en desarrollo local por HTTP")
	}
	if !cfg.IsLocalFrontendOrigin() {
		t.Error("http://localhost:3000 debe considerarse origen local")
	}
}

func TestValidateFrontendOriginLocalhostIP(t *testing.T) {
	cfg := Config{
		AppEnv:         "development",
		FrontendOrigin: "http://127.0.0.1:3000",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !cfg.IsLocalFrontendOrigin() {
		t.Error("http://127.0.0.1:3000 debe considerarse origen local")
	}
}

func TestValidateFrontendOriginDevelopmentNonLocalIsAllowedWithFlag(t *testing.T) {
	cfg := Config{
		AppEnv:         "development",
		FrontendOrigin: "https://ejemplo.example",
	}
	copyCfg := cfg
	if err := copyCfg.Validate(); err != nil {
		t.Fatalf("Validate() no debe bloquear un proxy local documentado: %v", err)
	}
	if copyCfg.IsLocalFrontendOrigin() {
		t.Error("un dominio externo no debe marcarse como origen local")
	}
}

func TestValidateFrontendOriginRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		origin  string
		wantSub string
	}{
		{"vacío", "", "FRONTEND_ORIGIN"},
		{"relativo", "/login", "FRONTEND_ORIGIN"},
		{"sin host", "https:///continue", "FRONTEND_ORIGIN"},
		{"esquema inválido", "ftp://localhost:3000", "FRONTEND_ORIGIN"},
		{"con query", "http://localhost:3000?next=https://evil.example", "query"},
		{"con fragmento", "http://localhost:3000#fragmento", "fragmento"},
		{"con userinfo", "http://user:pass@localhost:3000", "usuario"},
		{"con ruta", "http://localhost:3000/continue", "ruta"},
		{"con espacios", "http://localhost:3000 extra", "espacios"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				AppEnv:             "development",
				FrontendOrigin:     tc.origin,
				GoogleOAuthEnabled: false,
			}
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want error que mencione %q", tc.wantSub)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantSub)) {
				t.Errorf("Validate() error = %q, want mención a %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestValidateProductionRequiresHTTPSAndSecureCookie(t *testing.T) {
	base := Config{
		AppEnv:             "production",
		FrontendOrigin:     "https://gateway.example",
		CookieSecure:       true,
		GoogleOAuthEnabled: false,
	}
	valid := base
	if err := valid.Validate(); err != nil {
		t.Fatalf("configuración de producción válida rechazada: %v", err)
	}

	httpOrigin := base
	httpOrigin.FrontendOrigin = "http://localhost:3000"
	if err := httpOrigin.Validate(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "https") {
		t.Errorf("producción con FRONTEND_ORIGIN HTTP: error = %v, want mención a https", err)
	}

	insecureCookie := base
	insecureCookie.CookieSecure = false
	if err := insecureCookie.Validate(); err == nil || !strings.Contains(err.Error(), "COOKIE_SECURE") {
		t.Errorf("producción con COOKIE_SECURE=false: error = %v, want mención a COOKIE_SECURE", err)
	}
}

func TestLoadFrontendOriginDefault(t *testing.T) {
	t.Setenv("FRONTEND_ORIGIN", "")
	cfg := Load()
	if cfg.FrontendOrigin != "http://localhost:3000" {
		t.Errorf("FrontendOrigin por defecto = %q, want http://localhost:3000", cfg.FrontendOrigin)
	}
}

func TestLoadGoogleOAuthEnabledFromEnv(t *testing.T) {
	t.Setenv("GOOGLE_OAUTH_ENABLED", "true")
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	cfg := Load()
	if !cfg.GoogleOAuthEnabled {
		t.Fatal("GOOGLE_OAUTH_ENABLED=true no se reflejó en Config")
	}
	if err := cfg.Validate(); err == nil {
		t.Error("Validate() debe fallar si Google está habilitado sin credenciales")
	}
}
