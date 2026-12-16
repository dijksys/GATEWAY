package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const turnstileSiteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var (
	ErrTurnstileMissingToken   = errors.New("turnstile token missing")
	ErrTurnstileInvalid        = errors.New("turnstile verification failed")
	ErrTurnstileActionMismatch = errors.New("turnstile action mismatch")
	ErrTurnstileUnavailable    = errors.New("turnstile verification unavailable")
)

// TurnstileVerifier valida un token de Cloudflare Turnstile contra siteverify.
type TurnstileVerifier interface {
	Verify(ctx context.Context, token, expectedAction, remoteIP string) error
	// VerifyAny acepta el token si su action coincide con cualquiera de las permitidas.
	VerifyAny(ctx context.Context, token string, expectedActions []string, remoteIP string) error
}

type TurnstileResponse struct {
	Success     bool     `json:"success"`
	ChallengeTS string   `json:"challenge_ts"`
	Hostname    string   `json:"hostname"`
	Action      string   `json:"action"`
	CData       string   `json:"cdata"`
	ErrorCodes  []string `json:"error-codes"`
}

type turnstileClient struct {
	secret   string
	client   *http.Client
	endpoint string
}

func NewTurnstileVerifier(secret string, timeout time.Duration) TurnstileVerifier {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &turnstileClient{
		secret:   secret,
		client:   &http.Client{Timeout: timeout},
		endpoint: turnstileSiteverifyURL,
	}
}

// BypassTurnstileVerifier omite la verificación. Solo debe usarse con
// TURNSTILE_ENABLED=false en entornos de prueba (nunca en producción).
type BypassTurnstileVerifier struct{}

func (BypassTurnstileVerifier) Verify(context.Context, string, string, string) error {
	return nil
}

func (BypassTurnstileVerifier) VerifyAny(context.Context, string, []string, string) error {
	return nil
}

func (c *turnstileClient) Verify(ctx context.Context, token, expectedAction, remoteIP string) error {
	var actions []string
	if expectedAction != "" {
		actions = []string{expectedAction}
	}
	return c.VerifyAny(ctx, token, actions, remoteIP)
}

func (c *turnstileClient) VerifyAny(ctx context.Context, token string, expectedActions []string, remoteIP string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrTurnstileMissingToken
	}

	form := url.Values{}
	form.Set("secret", c.secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return fmt.Errorf("%w: status %d: %s", ErrTurnstileUnavailable, resp.StatusCode, snippet)
	}

	var result TurnstileResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
	}
	if !result.Success {
		return fmt.Errorf("%w: %s", ErrTurnstileInvalid, strings.Join(result.ErrorCodes, ","))
	}
	// El action lo fija el widget y lo firma Cloudflare: impide reutilizar un token de login en registro.
	if len(expectedActions) > 0 {
		allowed := false
		for _, action := range expectedActions {
			if result.Action == action {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("%w: got %q, want one of %q", ErrTurnstileActionMismatch, result.Action, expectedActions)
		}
	}

	return nil
}
