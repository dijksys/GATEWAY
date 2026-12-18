package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"gateway/internal/shared/httpresp"
)

// Códigos internos estables que el frontend traduce a mensajes en español.
const (
	googleErrorCancelled     = "google_oauth_cancelled"
	googleErrorFailed        = "google_oauth_failed"
	googleErrorNotConfigured = "google_oauth_not_configured"
	googleErrorAccountExists = "google_oauth_account_exists"
)

func (h *Handler) googleEnabled() bool {
	return h.cfg.GoogleOAuthEnabled && h.google != nil
}

// Providers informa qué métodos alternativos están configurados, sin revelar secretos.
func (h *Handler) Providers(w http.ResponseWriter, _ *http.Request) {
	httpresp.OK(w, map[string]any{"google": h.googleEnabled()})
}

// GoogleStart genera state, nonce y PKCE, los guarda en cookies HttpOnly temporales
// y redirige al consentimiento de Google.
func (h *Handler) GoogleStart(w http.ResponseWriter, r *http.Request) {
	if !h.googleEnabled() {
		h.redirectGoogleError(w, r, googleErrorNotConfigured)
		return
	}

	state, err := randomURLSafeToken(googleRandomBytes)
	if err != nil {
		h.logGoogleError("generate_state")
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}
	nonce, err := randomURLSafeToken(googleRandomBytes)
	if err != nil {
		h.logGoogleError("generate_nonce")
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}
	codeVerifier := oauth2.GenerateVerifier()
	if codeVerifier == "" {
		h.logGoogleError("generate_pkce")
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}

	h.setGoogleTempCookies(w, state, nonce, codeVerifier)
	http.Redirect(w, r, h.google.AuthCodeURL(state, nonce, codeVerifier), http.StatusFound)
}

// GoogleCallback valida la transacción OAuth, verifica el ID token, resuelve el usuario
// local, crea la sesión de GATEWAY y redirige a FRONTEND_ORIGIN/continue.
func (h *Handler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	// Las cookies temporales se borran siempre (éxito, cancelación o error).
	h.clearGoogleTempCookies(w)

	if !h.googleEnabled() {
		h.redirectGoogleError(w, r, googleErrorNotConfigured)
		return
	}

	query := r.URL.Query()
	if providerErr := query.Get("error"); providerErr != "" {
		if providerErr == "access_denied" {
			h.redirectGoogleError(w, r, googleErrorCancelled)
			return
		}
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}

	stateCookie, errState := r.Cookie(googleStateCookie)
	nonceCookie, errNonce := r.Cookie(googleNonceCookie)
	pkceCookie, errPKCE := r.Cookie(googlePKCECookie)
	queryState := query.Get("state")
	code := query.Get("code")

	if errState != nil || errNonce != nil || errPKCE != nil ||
		stateCookie.Value == "" || nonceCookie.Value == "" || pkceCookie.Value == "" ||
		queryState == "" || code == "" {
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(queryState)) != 1 {
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	identity, err := h.google.ExchangeCode(ctx, code, pkceCookie.Value, nonceCookie.Value)
	if err != nil {
		h.logGoogleError("exchange_or_verify")
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}

	_, token, err := h.svc.LoginWithGoogle(ctx, identity, r.UserAgent())
	if err != nil {
		if errors.Is(err, ErrGoogleAccountExists) {
			h.logGoogleError("account_exists")
			h.redirectGoogleError(w, r, googleErrorAccountExists)
			return
		}
		h.logGoogleError("resolve_user")
		h.redirectGoogleError(w, r, googleErrorFailed)
		return
	}

	// Sesión de GATEWAY normal (remember_me=false): cookie volátil sin Max-Age/Expires.
	h.setSessionCookie(w, token, false)
	http.Redirect(w, r, h.frontendURL("/continue"), http.StatusSeeOther)
}

func (h *Handler) setGoogleTempCookies(w http.ResponseWriter, state, nonce, codeVerifier string) {
	expires := time.Now().UTC().Add(googleTempCookieMaxAge * time.Second)
	for name, value := range map[string]string{
		googleStateCookie: state,
		googleNonceCookie: nonce,
		googlePKCECookie:  codeVerifier,
	} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    value,
			Path:     googleCallbackPath,
			HttpOnly: true,
			Secure:   h.cfg.CookieSecure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   googleTempCookieMaxAge,
			Expires:  expires,
		})
	}
}

func (h *Handler) clearGoogleTempCookies(w http.ResponseWriter) {
	expired := time.Unix(0, 0)
	for _, name := range []string{googleStateCookie, googleNonceCookie, googlePKCECookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     googleCallbackPath,
			HttpOnly: true,
			Secure:   h.cfg.CookieSecure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
			Expires:  expired,
		})
	}
}

// frontendURL construye URLs de salida solo con rutas conocidas bajo FRONTEND_ORIGIN.
func (h *Handler) frontendURL(pathAndQuery string) string {
	return strings.TrimRight(h.cfg.FrontendOrigin, "/") + pathAndQuery
}

func (h *Handler) redirectGoogleError(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, h.frontendURL("/login?error="+url.QueryEscape(code)), http.StatusSeeOther)
}

// logGoogleError registra solo la etapa interna, nunca tokens, códigos, state, nonce ni emails.
func (h *Handler) logGoogleError(stage string) {
	if h.svc != nil && h.svc.logger != nil {
		h.svc.logger.Warn("google oauth callback failed", "stage", stage)
	}
}
