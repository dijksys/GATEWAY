package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateway/internal/config"
)

const persistentSessionTTL = 30 * 24 * time.Hour

func newTestHandler(cookieSecure bool) *Handler {
	return NewHandler(nil, config.Config{
		CookieSecure:         cookieSecure,
		PersistentSessionTTL: persistentSessionTTL,
	}, nil)
}

func TestSetSessionCookieAlwaysPersistent(t *testing.T) {
	for _, secure := range []bool{true, false} {
		name := "insecure_local"
		if secure {
			name = "secure_https"
		}
		t.Run(name, func(t *testing.T) {
			h := newTestHandler(secure)
			rec := httptest.NewRecorder()
			before := time.Now().UTC()

			h.setSessionCookie(rec, "token-persistente")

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
			if cookie.Name != "auth_session" || cookie.Value != "token-persistente" {
				t.Errorf("cookie = %s=%s", cookie.Name, cookie.Value)
			}
			if cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure != secure {
				t.Errorf("atributos inesperados: path=%q httpOnly=%v sameSite=%v secure=%v", cookie.Path, cookie.HttpOnly, cookie.SameSite, cookie.Secure)
			}
			if cookie.Domain != "" {
				t.Errorf("la cookie debe ser host-only sin Domain: %q", cookie.Domain)
			}
			if cookie.MaxAge != 2592000 {
				t.Errorf("MaxAge = %d, want 2592000", cookie.MaxAge)
			}
			wantExpires := before.Add(persistentSessionTTL)
			if cookie.Expires.Before(wantExpires.Add(-5*time.Second)) || cookie.Expires.After(wantExpires.Add(5*time.Second)) {
				t.Errorf("Expires = %v, want ~%v", cookie.Expires, wantExpires)
			}
		})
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

func TestSessionDurationIsAlwaysPersistent(t *testing.T) {
	cfg := config.Load()
	if cfg.PersistentSessionTTL != persistentSessionTTL {
		t.Errorf("PersistentSessionTTL = %v, want %v", cfg.PersistentSessionTTL, persistentSessionTTL)
	}
	if got := cfg.SessionDuration(); got != persistentSessionTTL {
		t.Errorf("SessionDuration() = %v, want %v", got, persistentSessionTTL)
	}
}
