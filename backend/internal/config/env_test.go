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
