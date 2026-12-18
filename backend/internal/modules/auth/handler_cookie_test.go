package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateway/internal/config"
)

func newTestHandler(cookieSecure bool) *Handler {
	return NewHandler(nil, config.Config{
		CookieSecure:       cookieSecure,
		SessionTTL:         12 * time.Hour,
		RememberSessionTTL: 30 * 24 * time.Hour,
	}, nil)
}

func TestSetSessionCookieRememberMe(t *testing.T) {
	h := newTestHandler(true)
	rec := httptest.NewRecorder()
	before := time.Now().UTC()

	h.setSessionCookie(rec, "token-recordado", true)

	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, "Max-Age=2592000") {
		t.Errorf("Set-Cookie sin Max-Age=2592000: %q", raw)
	}
	if !strings.Contains(raw, "Expires=") {
		t.Errorf("Set-Cookie sin Expires: %q", raw)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != "auth_session" || cookie.Value != "token-recordado" {
		t.Errorf("cookie = %s=%s", cookie.Name, cookie.Value)
	}
	if cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || !cookie.Secure {
		t.Errorf("atributos inesperados: path=%q httpOnly=%v sameSite=%v secure=%v", cookie.Path, cookie.HttpOnly, cookie.SameSite, cookie.Secure)
	}
	if cookie.MaxAge != 2592000 {
		t.Errorf("MaxAge = %d, want 2592000", cookie.MaxAge)
	}
	wantExpires := before.Add(30 * 24 * time.Hour)
	if cookie.Expires.Before(wantExpires.Add(-5*time.Second)) || cookie.Expires.After(wantExpires.Add(5*time.Second)) {
		t.Errorf("Expires = %v, want ~%v", cookie.Expires, wantExpires)
	}
}

func TestSetSessionCookieWithoutRememberMe(t *testing.T) {
	h := newTestHandler(false)
	rec := httptest.NewRecorder()

	h.setSessionCookie(rec, "token-sesion", false)

	raw := rec.Header().Get("Set-Cookie")
	if strings.Contains(raw, "Max-Age") {
		t.Errorf("la cookie de sesion no debe incluir Max-Age: %q", raw)
	}
	if strings.Contains(raw, "Expires") {
		t.Errorf("la cookie de sesion no debe incluir Expires: %q", raw)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != "auth_session" || cookie.Value != "token-sesion" {
		t.Errorf("cookie = %s=%s", cookie.Name, cookie.Value)
	}
	if cookie.MaxAge != 0 || !cookie.Expires.IsZero() {
		t.Errorf("MaxAge=%d Expires=%v, want 0 y cero", cookie.MaxAge, cookie.Expires)
	}
	if cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure {
		t.Errorf("atributos inesperados: path=%q httpOnly=%v sameSite=%v secure=%v", cookie.Path, cookie.HttpOnly, cookie.SameSite, cookie.Secure)
	}
}

func TestClearSessionCookie(t *testing.T) {
	h := newTestHandler(false)
	rec := httptest.NewRecorder()

	h.clearSessionCookie(rec)

	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, "Max-Age=0") {
		t.Errorf("Set-Cookie sin Max-Age=0: %q", raw)
	}
	if !strings.Contains(raw, "Expires=Thu, 01 Jan 1970 00:00:00 GMT") {
		t.Errorf("Set-Cookie sin Expires epoch: %q", raw)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Value != "" || cookie.MaxAge != -1 || !cookie.Expires.Equal(time.Unix(0, 0)) {
		t.Errorf("cookie de borrado inesperada: value=%q maxAge=%d expires=%v", cookie.Value, cookie.MaxAge, cookie.Expires)
	}
	if cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("atributos inesperados: path=%q httpOnly=%v sameSite=%v", cookie.Path, cookie.HttpOnly, cookie.SameSite)
	}
}

func TestSessionDurations(t *testing.T) {
	cfg := config.Load()
	if got := cfg.SessionDuration(false); got != 12*time.Hour {
		t.Errorf("SessionDuration(false) = %v, want 12h", got)
	}
	if got := cfg.SessionDuration(true); got != 30*24*time.Hour {
		t.Errorf("SessionDuration(true) = %v, want 720h", got)
	}
}
