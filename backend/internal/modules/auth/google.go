package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"gateway/internal/config"
	"gateway/internal/modules/users"
)

const (
	googleProviderName = "google"
	googleIssuer       = "https://accounts.google.com"
	googleCallbackPath = "/api/v1/auth/google/callback"

	// Cookies temporales de la transacción OAuth (específicas de GATEWAY).
	googleStateCookie = "gw_google_state"
	googleNonceCookie = "gw_google_nonce"
	googlePKCECookie  = "gw_google_pkce"

	googleTempCookieMaxAge = 600 // 10 minutos
	googleRandomBytes      = 32
)

// Endpoints oficiales de Google OAuth 2.0 / OpenID Connect.
var googleEndpoint = oauth2.Endpoint{
	AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
	TokenURL: "https://oauth2.googleapis.com/token",
}

// GoogleIdentity contiene los datos verificados del ID token de Google.
// Subject (claim sub) es el identificador estable, no el email.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// GoogleOAuthProvider abstrae la parte OAuth/OIDC para inyectar un doble en pruebas.
type GoogleOAuthProvider interface {
	AuthCodeURL(state, nonce, codeVerifier string) string
	ExchangeCode(ctx context.Context, code, codeVerifier, nonce string) (GoogleIdentity, error)
}

type googleOAuthClient struct {
	oauth    *oauth2.Config
	issuer   string
	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
}

// NewGoogleOAuth construye el proveedor OIDC real si GOOGLE_OAUTH_ENABLED=true.
// Devuelve (nil, nil) cuando Google OAuth está deshabilitado.
func NewGoogleOAuth(cfg config.Config) (GoogleOAuthProvider, error) {
	if !cfg.GoogleOAuthEnabled {
		return nil, nil
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return newGoogleOAuthClient(&oauth2.Config{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleClientSecret,
		RedirectURL:  cfg.GoogleRedirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		Endpoint:     googleEndpoint,
	}, googleIssuer), nil
}

// newGoogleOAuthClient permite construir el cliente con endpoints/issuer de prueba.
func newGoogleOAuthClient(oauthConfig *oauth2.Config, issuer string) *googleOAuthClient {
	return &googleOAuthClient{oauth: oauthConfig, issuer: issuer}
}

func (c *googleOAuthClient) AuthCodeURL(state, nonce, codeVerifier string) string {
	return c.oauth.AuthCodeURL(state,
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.S256ChallengeOption(codeVerifier),
	)
}

func (c *googleOAuthClient) ExchangeCode(ctx context.Context, code, codeVerifier, nonce string) (GoogleIdentity, error) {
	token, err := c.oauth.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return GoogleIdentity{}, fmt.Errorf("google: exchange authorization code: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawIDToken) == "" {
		return GoogleIdentity{}, errors.New("google: id_token missing in token response")
	}

	verifier, err := c.idTokenVerifier(ctx)
	if err != nil {
		return GoogleIdentity{}, err
	}
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return GoogleIdentity{}, fmt.Errorf("google: verify id_token: %w", err)
	}
	return identityFromIDToken(idToken, nonce)
}

// identityFromIDToken completa las comprobaciones que go-oidc no hace por sí solo:
// nonce, sub presente, email válido y email_verified verdadero.
func identityFromIDToken(idToken *oidc.IDToken, expectedNonce string) (GoogleIdentity, error) {
	if expectedNonce == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(expectedNonce)) != 1 {
		return GoogleIdentity{}, errors.New("google: nonce mismatch")
	}
	if strings.TrimSpace(idToken.Subject) == "" {
		return GoogleIdentity{}, errors.New("google: missing subject")
	}

	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return GoogleIdentity{}, fmt.Errorf("google: decode id_token claims: %w", err)
	}

	email := users.NormalizeEmail(claims.Email)
	if !users.IsValidEmail(email) {
		return GoogleIdentity{}, errors.New("google: invalid email claim")
	}
	if !claims.EmailVerified {
		return GoogleIdentity{}, errors.New("google: email not verified")
	}

	return GoogleIdentity{
		Subject:       idToken.Subject,
		Email:         email,
		EmailVerified: true,
		Name:          claims.Name,
	}, nil
}

func (c *googleOAuthClient) idTokenVerifier(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.verifier != nil {
		return c.verifier, nil
	}
	provider, err := oidc.NewProvider(ctx, c.issuer)
	if err != nil {
		return nil, fmt.Errorf("google: oidc discovery: %w", err)
	}
	c.verifier = provider.Verifier(&oidc.Config{ClientID: c.oauth.ClientID})
	return c.verifier, nil
}

// randomURLSafeToken genera state/nonce con crypto/rand en base64url sin relleno.
func randomURLSafeToken(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// googleFullName normaliza el nombre del perfil y lo limita a las reglas de users.
func googleFullName(profileName string) string {
	const fallback = "Usuario de Google"
	normalized := users.NormalizeFullName(profileName)
	if runes := []rune(normalized); len(runes) > 120 {
		normalized = strings.TrimSpace(string(runes[:120]))
	}
	if !users.IsValidFullName(normalized) {
		return fallback
	}
	return normalized
}
