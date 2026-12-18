package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gateway/internal/config"
)

type fakeGoogleProvider struct {
	authURL     string
	identity    GoogleIdentity
	exchangeErr error

	calls        int
	lastState    string
	lastNonce    string
	lastVerifier string
	lastCode     string
	authURLHit   int
}

func (f *fakeGoogleProvider) AuthCodeURL(state, nonce, codeVerifier string) string {
	f.calls++
	f.authURLHit++
	f.lastState = state
	f.lastNonce = nonce
	f.lastVerifier = codeVerifier
	if f.authURL == "" {
		return "https://accounts.google.com/o/oauth2/v2/auth?state=" + url.QueryEscape(state)
	}
	return f.authURL
}

func (f *fakeGoogleProvider) ExchangeCode(_ context.Context, code, codeVerifier, nonce string) (GoogleIdentity, error) {
	f.calls++
	f.lastCode = code
	f.lastVerifier = codeVerifier
	f.lastNonce = nonce
	if f.exchangeErr != nil {
		return GoogleIdentity{}, f.exchangeErr
	}
	return f.identity, nil
}

func googleTestConfig(enabled bool) config.Config {
	return config.Config{
		GoogleOAuthEnabled: enabled,
		GoogleClientID:     "client-id.apps.googleusercontent.com",
		GoogleClientSecret: "super-secret-value",
		GoogleRedirectURL:  "http://localhost:3000/api/v1/auth/google/callback",
		FrontendOrigin:     "http://localhost:3000",
		SessionTTL:         12 * time.Hour,
		RememberSessionTTL: 30 * 24 * time.Hour,
	}
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func hasSessionCookie(rec *httptest.ResponseRecorder) bool {
	return findCookie(rec.Result().Cookies(), "auth_session") != nil
}

func validGoogleCallbackRequest(state, nonce, verifier string) *http.Request {
	req := httptest.NewRequest(http.MethodGet,
		googleCallbackPath+"?code=auth-code&state="+url.QueryEscape(state)+
			"&return_to="+url.QueryEscape("https://evil.example")+
			"&redirect="+url.QueryEscape("https://evil.example/redirect")+
			"&redirect_uri="+url.QueryEscape("https://evil.example/callback")+
			"&next="+url.QueryEscape("https://evil.example/next"),
		nil,
	)
	req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: state})
	req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: nonce})
	req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: verifier})
	return req
}

func TestProviders(t *testing.T) {
	tests := []struct {
		name     string
		cfg      config.Config
		provider GoogleOAuthProvider
		want     bool
	}{
		{"deshabilitado", googleTestConfig(false), nil, false},
		{"habilitado sin proveedor", googleTestConfig(true), nil, false},
		{"habilitado con proveedor", googleTestConfig(true), &fakeGoogleProvider{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(nil, tc.cfg, tc.provider)
			rec := httptest.NewRecorder()
			h.Providers(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var body struct {
				Data struct {
					Google bool `json:"google"`
				} `json:"data"`
				Error any `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("JSON inválido: %v (%s)", err, rec.Body.String())
			}
			if body.Data.Google != tc.want {
				t.Errorf("google = %v, want %v", body.Data.Google, tc.want)
			}
			if body.Error != nil {
				t.Errorf("error = %v, want nil", body.Error)
			}
			if strings.Contains(rec.Body.String(), tc.cfg.GoogleClientSecret) || strings.Contains(rec.Body.String(), tc.cfg.GoogleClientID) {
				t.Error("providers no debe revelar credenciales")
			}
		})
	}
}

func TestGoogleStartDisabled(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cfg      config.Config
		provider GoogleOAuthProvider
	}{
		{"deshabilitado", googleTestConfig(false), nil},
		{"habilitado sin proveedor", googleTestConfig(true), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(nil, tc.cfg, tc.provider)
			rec := httptest.NewRecorder()
			h.GoogleStart(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/start", nil))

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_not_configured" {
				t.Errorf("Location = %q", got)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Errorf("no deben emitirse cookies: %v", rec.Result().Cookies())
			}
			if strings.Contains(rec.Header().Get("Location"), "accounts.google.com") {
				t.Error("no debe redirigir a Google cuando está deshabilitado")
			}
		})
	}
}

func TestGoogleStartEnabled(t *testing.T) {
	cfg := googleTestConfig(true)
	cfg.CookieSecure = true
	provider := &fakeGoogleProvider{authURL: "https://accounts.google.com/o/oauth2/v2/auth?client_id=test&response_type=code"}
	h := NewHandler(nil, cfg, provider)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/start?return_to=https://evil.example&redirect=https://evil.example&redirect_uri=https://evil.example&next=https://evil.example", nil)
	rec := httptest.NewRecorder()
	h.GoogleStart(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != provider.authURL {
		t.Errorf("Location = %q, want %q (sin usar parámetros del navegador)", got, provider.authURL)
	}
	if provider.authURLHit != 1 {
		t.Fatalf("AuthCodeURL llamadas = %d, want 1", provider.authURLHit)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 3 {
		t.Fatalf("cookies temporales = %d, want 3", len(cookies))
	}
	state := findCookie(cookies, googleStateCookie)
	nonce := findCookie(cookies, googleNonceCookie)
	pkce := findCookie(cookies, googlePKCECookie)
	if state == nil || nonce == nil || pkce == nil {
		t.Fatalf("faltan cookies temporales: %v", cookies)
	}
	if state.Value == "" || nonce.Value == "" || pkce.Value == "" || state.Value == nonce.Value {
		t.Errorf("valores temporales inválidos: state=%q nonce=%q", state.Value, nonce.Value)
	}
	if provider.lastState != state.Value || provider.lastNonce != nonce.Value || provider.lastVerifier != pkce.Value {
		t.Error("AuthCodeURL debe recibir el mismo state/nonce/verifier que las cookies")
	}
	now := time.Now().UTC()
	for _, c := range cookies {
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("cookie %s sin HttpOnly/Secure/SameSite=Lax: %+v", c.Name, c)
		}
		if c.Path != googleCallbackPath {
			t.Errorf("cookie %s Path = %q, want %q", c.Name, c.Path, googleCallbackPath)
		}
		if c.MaxAge != googleTempCookieMaxAge {
			t.Errorf("cookie %s MaxAge = %d, want %d", c.Name, c.MaxAge, googleTempCookieMaxAge)
		}
		if c.Expires.Before(now.Add(9*time.Minute)) || c.Expires.After(now.Add(10*time.Minute+5*time.Second)) {
			t.Errorf("cookie %s Expires = %v, want ~10 minutos", c.Name, c.Expires)
		}
	}
}

func assertTempCookiesCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	cookies := rec.Result().Cookies()
	for _, name := range []string{googleStateCookie, googleNonceCookie, googlePKCECookie} {
		c := findCookie(cookies, name)
		if c == nil {
			t.Errorf("falta Set-Cookie de borrado para %s", name)
			continue
		}
		if c.Value != "" || c.MaxAge != -1 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != googleCallbackPath {
			t.Errorf("cookie temporal %s no se borró correctamente: %+v", name, c)
		}
	}
}

func TestGoogleCallbackCancelled(t *testing.T) {
	h := NewHandler(nil, googleTestConfig(true), &fakeGoogleProvider{})
	req := httptest.NewRequest(http.MethodGet,
		googleCallbackPath+"?error=access_denied&error_description=detalle-interno-secreto"+
			"&return_to="+url.QueryEscape("https://evil.example")+
			"&redirect="+url.QueryEscape("https://evil.example/redirect")+
			"&redirect_uri="+url.QueryEscape("https://evil.example/callback")+
			"&next="+url.QueryEscape("https://evil.example/next"), nil)
	req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state"})
	rec := httptest.NewRecorder()

	h.GoogleCallback(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_cancelled" {
		t.Errorf("Location = %q", got)
	}
	if hasSessionCookie(rec) {
		t.Error("una cancelación no debe emitir auth_session")
	}
	assertTempCookiesCleared(t, rec)
	if strings.Contains(rec.Body.String(), "detalle-interno-secreto") {
		t.Error("la respuesta no debe reflejar error_description")
	}
}

func TestGoogleCallbackNotConfigured(t *testing.T) {
	h := NewHandler(nil, googleTestConfig(false), nil)
	rec := httptest.NewRecorder()
	h.GoogleCallback(rec, validGoogleCallbackRequest("state-ok", "nonce-ok", "verifier-ok"))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_not_configured" {
		t.Errorf("Location = %q", got)
	}
	if hasSessionCookie(rec) {
		t.Error("no debe emitir auth_session")
	}
	assertTempCookiesCleared(t, rec)
}

func TestGoogleCallbackStateErrors(t *testing.T) {
	tests := []struct {
		name  string
		build func() *http.Request
	}{
		{
			name: "sin cookies",
			build: func() *http.Request {
				return httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=state-ok", nil)
			},
		},
		{
			name: "sin state en query",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state-ok"})
				req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: "nonce-ok"})
				req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: "verifier-ok"})
				return req
			},
		},
		{
			name: "state distinto",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=state-atacante", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state-ok"})
				req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: "nonce-ok"})
				req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: "verifier-ok"})
				return req
			},
		},
		{
			name: "sin cookie nonce",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=state-ok", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state-ok"})
				req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: "verifier-ok"})
				return req
			},
		},
		{
			name: "sin cookie pkce",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=state-ok", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state-ok"})
				req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: "nonce-ok"})
				return req
			},
		},
		{
			name: "sin code",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?state=state-ok", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: "state-ok"})
				req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: "nonce-ok"})
				req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: "verifier-ok"})
				return req
			},
		},
		{
			name: "cookie state vacia",
			build: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=", nil)
				req.AddCookie(&http.Cookie{Name: googleStateCookie, Value: ""})
				req.AddCookie(&http.Cookie{Name: googleNonceCookie, Value: "nonce-ok"})
				req.AddCookie(&http.Cookie{Name: googlePKCECookie, Value: "verifier-ok"})
				return req
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider := &fakeGoogleProvider{}
			h := NewHandler(nil, googleTestConfig(true), provider)
			rec := httptest.NewRecorder()
			h.GoogleCallback(rec, tc.build())

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_failed" {
				t.Errorf("Location = %q", got)
			}
			if provider.calls != 0 {
				t.Errorf("no debe llamarse al proveedor con state inválido (calls=%d)", provider.calls)
			}
			if hasSessionCookie(rec) {
				t.Error("no debe emitir auth_session")
			}
			assertTempCookiesCleared(t, rec)
		})
	}
}

func TestGoogleCallbackProviderErrorAndReplay(t *testing.T) {
	provider := &fakeGoogleProvider{exchangeErr: errors.New("fallo con codigo-secreto")}
	h := NewHandler(nil, googleTestConfig(true), provider)
	rec := httptest.NewRecorder()
	h.GoogleCallback(rec, validGoogleCallbackRequest("state-ok", "nonce-ok", "verifier-ok"))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_failed" {
		t.Errorf("Location = %q", got)
	}
	if provider.calls != 1 {
		t.Fatalf("ExchangeCode llamadas = %d, want 1", provider.calls)
	}
	if provider.lastCode != "auth-code" || provider.lastVerifier != "verifier-ok" || provider.lastNonce != "nonce-ok" {
		t.Errorf("argumentos al proveedor = code:%q verifier:%q nonce:%q", provider.lastCode, provider.lastVerifier, provider.lastNonce)
	}
	if hasSessionCookie(rec) {
		t.Error("un fallo del proveedor no debe emitir auth_session")
	}
	assertTempCookiesCleared(t, rec)
	if strings.Contains(rec.Body.String(), "codigo-secreto") {
		t.Error("la respuesta no debe exponer detalles internos")
	}

	// Repetir el callback con el mismo state sin las cookies ya borradas debe fallar.
	replay := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?code=auth-code&state=state-ok", nil)
	recReplay := httptest.NewRecorder()
	h.GoogleCallback(recReplay, replay)
	if got := recReplay.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_failed" {
		t.Errorf("replay Location = %q", got)
	}
	if provider.calls != 1 {
		t.Errorf("el replay no debe llamar de nuevo al proveedor (calls=%d)", provider.calls)
	}
	if hasSessionCookie(recReplay) {
		t.Error("el replay no debe emitir auth_session")
	}
}
