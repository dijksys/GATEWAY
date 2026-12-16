package security

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestVerifier(t *testing.T, handler http.HandlerFunc) *turnstileClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &turnstileClient{
		secret:   "test-secret",
		client:   &http.Client{Timeout: 2 * time.Second},
		endpoint: server.URL,
	}
}

func writeTurnstileResponse(t *testing.T, w http.ResponseWriter, result TurnstileResponse) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestTurnstileVerifySuccess(t *testing.T) {
	var gotMethod, gotContentType, gotSecret, gotToken, gotIP string
	verifier := newTestVerifier(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		_ = r.ParseForm()
		gotSecret = r.PostForm.Get("secret")
		gotToken = r.PostForm.Get("response")
		gotIP = r.PostForm.Get("remoteip")
		writeTurnstileResponse(t, w, TurnstileResponse{Success: true, Action: "login"})
	})

	if err := verifier.Verify(context.Background(), "  tok-123  ", "login", "203.0.113.7"); err != nil {
		t.Fatalf("Verify() error = %v, want nil", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %s, want POST", gotMethod)
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Errorf("content-type = %q", gotContentType)
	}
	if gotSecret != "test-secret" || gotToken != "tok-123" || gotIP != "203.0.113.7" {
		t.Errorf("form = secret:%q response:%q remoteip:%q", gotSecret, gotToken, gotIP)
	}
}

func TestTurnstileVerifyRejects(t *testing.T) {
	tests := []struct {
		name       string
		token      string
		expected   string
		response   TurnstileResponse
		wantErr    error
		wantCalled bool
	}{
		{
			name:       "accion distinta (token de register usado en login)",
			token:      "tok",
			expected:   "login",
			response:   TurnstileResponse{Success: true, Action: "register"},
			wantErr:    ErrTurnstileActionMismatch,
			wantCalled: true,
		},
		{
			name:       "respuesta sin action",
			token:      "tok",
			expected:   "login",
			response:   TurnstileResponse{Success: true, Action: ""},
			wantErr:    ErrTurnstileActionMismatch,
			wantCalled: true,
		},
		{
			name:       "success false",
			token:      "tok",
			expected:   "register",
			response:   TurnstileResponse{Success: false, ErrorCodes: []string{"invalid-input-response"}},
			wantErr:    ErrTurnstileInvalid,
			wantCalled: true,
		},
		{
			name:       "token vacio no llama a Cloudflare",
			token:      "   ",
			expected:   "login",
			response:   TurnstileResponse{Success: true, Action: "login"},
			wantErr:    ErrTurnstileMissingToken,
			wantCalled: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			verifier := newTestVerifier(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				writeTurnstileResponse(t, w, tc.response)
			})

			err := verifier.Verify(context.Background(), tc.token, tc.expected, "127.0.0.1")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Verify() error = %v, want %v", err, tc.wantErr)
			}
			if called != tc.wantCalled {
				t.Errorf("siteverify called = %v, want %v", called, tc.wantCalled)
			}
		})
	}
}

func TestTurnstileVerifyUnavailable(t *testing.T) {
	t.Run("status no 2xx", func(t *testing.T) {
		verifier := newTestVerifier(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		err := verifier.Verify(context.Background(), "tok", "login", "")
		if !errors.Is(err, ErrTurnstileUnavailable) {
			t.Fatalf("Verify() error = %v, want ErrTurnstileUnavailable", err)
		}
	})

	t.Run("json invalido", func(t *testing.T) {
		verifier := newTestVerifier(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("no-es-json"))
		})
		err := verifier.Verify(context.Background(), "tok", "login", "")
		if !errors.Is(err, ErrTurnstileUnavailable) {
			t.Fatalf("Verify() error = %v, want ErrTurnstileUnavailable", err)
		}
	})
}

func TestTurnstileVerifyAny(t *testing.T) {
	tests := []struct {
		name    string
		action  string
		allowed []string
		wantErr error
	}{
		{"acepta accion del Paso 1 en request-otp", "login", []string{"login", "login_verify"}, nil},
		{"acepta accion del Paso 2 para reenviar", "login_verify", []string{"login", "login_verify"}, nil},
		{"rechaza accion de otro flujo", "register", []string{"login", "login_verify"}, ErrTurnstileActionMismatch},
		{"rechaza accion de request en verify-otp", "login", []string{"login_verify"}, ErrTurnstileActionMismatch},
		{"rechaza action vacia", "", []string{"login_verify"}, ErrTurnstileActionMismatch},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			verifier := newTestVerifier(t, func(w http.ResponseWriter, _ *http.Request) {
				writeTurnstileResponse(t, w, TurnstileResponse{Success: true, Action: tc.action})
			})

			err := verifier.VerifyAny(context.Background(), "tok", tc.allowed, "127.0.0.1")
			if tc.wantErr == nil && err != nil {
				t.Fatalf("VerifyAny() error = %v, want nil", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("VerifyAny() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestBypassTurnstileVerifier(t *testing.T) {
	if err := (BypassTurnstileVerifier{}).Verify(context.Background(), "", "login", ""); err != nil {
		t.Fatalf("Verify() error = %v, want nil", err)
	}
	if err := (BypassTurnstileVerifier{}).VerifyAny(context.Background(), "", []string{"login"}, ""); err != nil {
		t.Fatalf("VerifyAny() error = %v, want nil", err)
	}
}
