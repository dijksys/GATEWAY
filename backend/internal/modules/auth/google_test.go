package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"

	"gateway/internal/config"
)

func signTestIDToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	opts := (&jose.SignerOptions{}).WithType("JWT").WithHeader(jose.HeaderKey("kid"), kid)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, opts)
	if err != nil {
		t.Fatalf("crear firmante JWT: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("serializar claims: %v", err)
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		t.Fatalf("firmar JWT: %v", err)
	}
	token, err := jws.CompactSerialize()
	if err != nil {
		t.Fatalf("serializar JWT: %v", err)
	}
	return token
}

func TestGoogleOAuthAuthCodeURL(t *testing.T) {
	cfg := config.Config{
		AppEnv:             "development",
		FrontendOrigin:     "http://localhost:3000",
		GoogleOAuthEnabled: true,
		GoogleClientID:     "client-id.apps.googleusercontent.com",
		GoogleClientSecret: "super-secret-value",
		GoogleRedirectURL:  "http://localhost:3000/api/v1/auth/google/callback",
	}
	provider, err := NewGoogleOAuth(cfg)
	if err != nil {
		t.Fatalf("NewGoogleOAuth() error = %v", err)
	}
	client, ok := provider.(*googleOAuthClient)
	if !ok {
		t.Fatalf("proveedor = %T, want *googleOAuthClient", provider)
	}
	if got := strings.Join(client.oauth.Scopes, " "); got != "openid email profile" {
		t.Errorf("scopes = %q, want solo openid email profile", got)
	}

	rawURL := client.AuthCodeURL("state-123", "nonce-456", "verifier-789")
	if strings.Contains(rawURL, cfg.GoogleClientSecret) {
		t.Error("la URL de autorización no debe contener el client secret")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parsear AuthCodeURL: %v", err)
	}
	if u.Scheme != "https" || u.Host != "accounts.google.com" || u.Path != "/o/oauth2/v2/auth" {
		t.Errorf("endpoint de autorización inesperado: %s", rawURL)
	}
	q := u.Query()
	sum := sha256.Sum256([]byte("verifier-789"))
	wantChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
	checks := map[string]string{
		"client_id":             cfg.GoogleClientID,
		"redirect_uri":          cfg.GoogleRedirectURL,
		"response_type":         "code",
		"scope":                 "openid email profile",
		"state":                 "state-123",
		"nonce":                 "nonce-456",
		"code_challenge":        wantChallenge,
		"code_challenge_method": "S256",
	}
	for key, want := range checks {
		if got := q.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
	if q.Has("client_secret") {
		t.Error("la URL de autorización no debe incluir client_secret")
	}
}

func TestNewGoogleOAuthConfiguration(t *testing.T) {
	if provider, err := NewGoogleOAuth(config.Config{GoogleOAuthEnabled: false}); provider != nil || err != nil {
		t.Errorf("deshabilitado: provider=%v err=%v, want nil, nil", provider, err)
	}
	if provider, err := NewGoogleOAuth(config.Config{GoogleOAuthEnabled: true, GoogleClientID: "solo-id"}); provider != nil || err == nil {
		t.Errorf("habilitado sin credenciales: provider=%v err=%v, want nil y error", provider, err)
	}
	provider, err := NewGoogleOAuth(config.Config{
		AppEnv:             "development",
		FrontendOrigin:     "http://localhost:3000",
		GoogleOAuthEnabled: true,
		GoogleClientID:     "id",
		GoogleClientSecret: "secret",
		GoogleRedirectURL:  "http://localhost:3000/api/v1/auth/google/callback",
	})
	if err != nil || provider == nil {
		t.Fatalf("configuración válida: provider=%v err=%v", provider, err)
	}
}

func TestGoogleOAuthExchangeCode(t *testing.T) {
	const (
		clientID  = "client-id.apps.googleusercontent.com"
		nonce     = "nonce-esperado"
		kid       = "kid-prueba"
		verifier  = "pkce-verifier-1234567890"
		redirectU = "http://localhost:3000/api/v1/auth/google/callback"
	)

	tests := []struct {
		name             string
		mutateClaims     func(base string, claims map[string]any)
		signWithOtherKey bool
		dropIDToken      bool
		wantErr          bool
	}{
		{name: "valido", mutateClaims: nil, wantErr: false},
		{name: "audience incorrecta", mutateClaims: func(_ string, c map[string]any) { c["aud"] = "otro-cliente" }, wantErr: true},
		{name: "issuer incorrecto", mutateClaims: func(_ string, c map[string]any) { c["iss"] = "https://evil.example" }, wantErr: true},
		{name: "token expirado", mutateClaims: func(_ string, c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, wantErr: true},
		{name: "firma invalida", mutateClaims: nil, signWithOtherKey: true, wantErr: true},
		{name: "nonce ausente", mutateClaims: func(_ string, c map[string]any) { delete(c, "nonce") }, wantErr: true},
		{name: "nonce incorrecto", mutateClaims: func(_ string, c map[string]any) { c["nonce"] = "otro-nonce" }, wantErr: true},
		{name: "email_verified false", mutateClaims: func(_ string, c map[string]any) { c["email_verified"] = false }, wantErr: true},
		{name: "email_verified ausente", mutateClaims: func(_ string, c map[string]any) { delete(c, "email_verified") }, wantErr: true},
		{name: "email ausente", mutateClaims: func(_ string, c map[string]any) { delete(c, "email") }, wantErr: true},
		{name: "email invalido", mutateClaims: func(_ string, c map[string]any) { c["email"] = "sin-arroba" }, wantErr: true},
		{name: "subject vacio", mutateClaims: func(_ string, c map[string]any) { c["sub"] = "" }, wantErr: true},
		{name: "id_token ausente", mutateClaims: nil, dropIDToken: true, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatalf("generar clave RSA: %v", err)
			}
			otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatalf("generar clave RSA alternativa: %v", err)
			}

			var mu sync.Mutex
			var gotForm url.Values

			mux := http.NewServeMux()
			mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
				base := "http://" + r.Host
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                                base,
					"authorization_endpoint":                base + "/auth",
					"token_endpoint":                        base + "/token",
					"jwks_uri":                              base + "/jwks",
					"response_types_supported":              []string{"code"},
					"subject_types_supported":               []string{"public"},
					"id_token_signing_alg_values_supported": []string{"RS256"},
				})
			})
			mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
					Key:       &signingKey.PublicKey,
					KeyID:     kid,
					Algorithm: "RS256",
					Use:       "sig",
				}}})
			})
			mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				mu.Lock()
				gotForm = r.PostForm
				mu.Unlock()

				base := "http://" + r.Host
				claims := map[string]any{
					"iss":            base,
					"aud":            clientID,
					"sub":            "google-sub-123",
					"email":          "User@Example.com",
					"email_verified": true,
					"name":           "Ana Pérez",
					"nonce":          nonce,
					"exp":            time.Now().Add(time.Hour).Unix(),
					"iat":            time.Now().Unix(),
				}
				if tc.mutateClaims != nil {
					tc.mutateClaims(base, claims)
				}
				keyToUse := signingKey
				if tc.signWithOtherKey {
					keyToUse = otherKey
				}
				response := map[string]any{
					"access_token": "access-token",
					"token_type":   "Bearer",
					"expires_in":   3600,
				}
				if !tc.dropIDToken {
					response["id_token"] = signTestIDToken(t, keyToUse, kid, claims)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(response)
			})

			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)

			client := newGoogleOAuthClient(&oauth2.Config{
				ClientID:     clientID,
				ClientSecret: "secret",
				RedirectURL:  redirectU,
				Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
				Endpoint:     oauth2.Endpoint{AuthURL: server.URL + "/auth", TokenURL: server.URL + "/token"},
			}, server.URL)

			identity, err := client.ExchangeCode(context.Background(), "auth-code", verifier, nonce)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ExchangeCode() = %+v, want error", identity)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExchangeCode() error = %v", err)
			}
			want := GoogleIdentity{
				Subject:       "google-sub-123",
				Email:         "user@example.com",
				EmailVerified: true,
				Name:          "Ana Pérez",
			}
			if identity != want {
				t.Errorf("identity = %+v, want %+v", identity, want)
			}

			mu.Lock()
			form := gotForm
			mu.Unlock()
			if form.Get("code") != "auth-code" {
				t.Errorf("code enviado = %q, want auth-code", form.Get("code"))
			}
			if form.Get("code_verifier") != verifier {
				t.Errorf("code_verifier enviado = %q, want %q", form.Get("code_verifier"), verifier)
			}
			if form.Get("redirect_uri") != redirectU {
				t.Errorf("redirect_uri enviado = %q, want %q", form.Get("redirect_uri"), redirectU)
			}
		})
	}
}

func TestRandomURLSafeToken(t *testing.T) {
	a, err := randomURLSafeToken(googleRandomBytes)
	if err != nil {
		t.Fatalf("randomURLSafeToken() error = %v", err)
	}
	b, err := randomURLSafeToken(googleRandomBytes)
	if err != nil {
		t.Fatalf("randomURLSafeToken() error = %v", err)
	}
	if len(a) != 43 {
		t.Errorf("longitud del token = %d, want 43 (32 bytes base64url)", len(a))
	}
	if a == b {
		t.Error("dos tokens generados no deben coincidir")
	}
	for _, r := range a {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", r) {
			t.Errorf("carácter no base64url en token: %q", r)
		}
	}
}

func TestGoogleFullName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"vacio usa fallback", "", "Usuario de Google"},
		{"demasiado corto usa fallback", "A", "Usuario de Google"},
		{"normaliza espacios", "  Ana   María  ", "Ana María"},
		{"limita a 120 caracteres", strings.Repeat("x", 130), strings.Repeat("x", 120)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := googleFullName(tc.in); got != tc.want {
				t.Errorf("googleFullName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
