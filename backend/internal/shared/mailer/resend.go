package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const resendEndpoint = "https://api.resend.com/emails"

type ResendSender struct {
	apiKey string
	from   string
	client *http.Client
}

type devSender struct {
	logger *slog.Logger
}

// NewResendSender devuelve el emisor real de Resend o, si la API key está vacía
// o vale "dev_mock", un emisor que imprime el OTP en los logs del backend.
func NewResendSender(apiKey, from string, logger *slog.Logger) EmailSender {
	if apiKey == "" || apiKey == "dev_mock" {
		return &devSender{logger: logger}
	}
	return &ResendSender{
		apiKey: apiKey,
		from:   from,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *devSender) SendOTP(_ context.Context, msg OTPMessage) error {
	s.logger.Info("DEV EMAIL (Resend mock): OTP code",
		"to", msg.To,
		"purpose", msg.Purpose,
		"code", msg.Code,
		"expires_in", msg.ExpiresIn.String(),
	)
	return nil
}

type resendRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
}

func (s *ResendSender) SendOTP(ctx context.Context, msg OTPMessage) error {
	subject, title, intro := emailCopy(msg.Purpose)
	minutes := int(msg.ExpiresIn.Minutes())

	payload, err := json.Marshal(resendRequest{
		From:    s.from,
		To:      []string{msg.To},
		Subject: subject,
		HTML:    renderOTPEmail(title, intro, msg.Code, minutes),
	})
	if err != nil {
		return fmt.Errorf("resend: encode payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resendEndpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("resend: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend: unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return nil
}

func emailCopy(purpose string) (subject, title, intro string) {
	if purpose == PurposeRegister {
		return "Confirma tu correo — GATEWAY", "Verifica tu correo", "Usa este código para verificar tu correo y crear tu cuenta."
	}
	return "Tu código de inicio de sesión — GATEWAY", "Inicia sesión", "Usa este código para iniciar sesión en tu cuenta."
}

func renderOTPEmail(title, intro, code string, minutes int) string {
	safeTitle := html.EscapeString(title)
	safeIntro := html.EscapeString(intro)
	safeCode := html.EscapeString(code)

	return fmt.Sprintf(`<!doctype html>
<html lang="es">
  <body style="margin:0;padding:24px;background-color:#fafafa;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#18181b;">
    <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;">
      <tr>
        <td align="center">
          <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="max-width:420px;border-collapse:separate;background-color:#ffffff;border:1px solid #e4e4e7;border-radius:24px;padding:32px;">
            <tr>
              <td style="font-size:12px;font-weight:700;letter-spacing:0.12em;text-transform:uppercase;color:#71717a;">GATEWAY</td>
            </tr>
            <tr>
              <td style="padding-top:14px;font-size:22px;font-weight:600;line-height:1.3;color:#18181b;">%s</td>
            </tr>
            <tr>
              <td style="padding-top:8px;font-size:14px;line-height:1.6;color:#52525b;">%s</td>
            </tr>
            <tr>
              <td align="center" style="padding:28px 0;">
                <div style="display:inline-block;background-color:#f4f4f5;border-radius:16px;padding:16px 26px;font-size:34px;font-weight:700;letter-spacing:10px;color:#18181b;">%s</div>
              </td>
            </tr>
            <tr>
              <td style="font-size:13px;line-height:1.6;color:#71717a;">El código expira en %d minutos. Si no lo solicitaste, ignora este correo.</td>
            </tr>
          </table>
          <div style="padding-top:16px;font-size:12px;color:#a1a1aa;">Enviado por GATEWAY</div>
        </td>
      </tr>
    </table>
  </body>
</html>`, safeTitle, safeIntro, safeCode, minutes)
}
