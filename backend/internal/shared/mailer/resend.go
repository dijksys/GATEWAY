package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"math"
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
	// Text es la alternativa en texto plano que Resend envía para clientes sin HTML.
	Text string `json:"text"`
}

func (s *ResendSender) SendOTP(ctx context.Context, msg OTPMessage) error {
	subject, title, intro := emailCopy(msg.Purpose)
	preheader := emailPreheader(msg.Purpose)

	payload, err := json.Marshal(resendRequest{
		From:    s.from,
		To:      []string{msg.To},
		Subject: subject,
		HTML:    renderOTPEmail(preheader, title, intro, msg.Code, msg.ExpiresIn),
		Text:    renderOTPText(title, intro, msg.Code, msg.ExpiresIn),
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

// emailCopy devuelve el asunto, título e introducción según el propósito del OTP.
func emailCopy(purpose string) (subject, title, intro string) {
	if purpose == PurposeRegister {
		return "Verifica tu correo electrónico | GATEWAY",
			"Verifica tu correo electrónico",
			"Introduce este código para confirmar tu dirección de correo y completar el registro."
	}
	return "Tu código de acceso a GATEWAY",
		"Inicia sesión en GATEWAY",
		"Introduce este código en la pantalla de acceso para continuar."
}

// emailPreheader devuelve el texto de vista previa de la bandeja. Nunca incluye el código.
func emailPreheader(purpose string) string {
	if purpose == PurposeRegister {
		return "Confirma tu correo electrónico para completar el registro."
	}
	return "Tu código de acceso a GATEWAY está listo."
}

// expiryMinutes redondea hacia arriba para no mostrar "0 minutos" con duraciones positivas.
func expiryMinutes(expiresIn time.Duration) int {
	if expiresIn <= 0 {
		return 1
	}
	minutes := int(math.Ceil(expiresIn.Minutes()))
	if minutes < 1 {
		return 1
	}
	return minutes
}

func expiryNotice(expiresIn time.Duration) string {
	minutes := expiryMinutes(expiresIn)
	if minutes == 1 {
		return "Este código vence en 1 minuto y solo puede utilizarse una vez."
	}
	return fmt.Sprintf("Este código vence en %d minutos y solo puede utilizarse una vez.", minutes)
}

// otpBoxCount es el número de casillas del OTP en el correo.
const otpBoxCount = 6

// otpCodeDigits separa el OTP en un elemento por casilla, conservando ceros iniciales.
// El emisor real siempre entrega seis dígitos ASCII; si llegara algo más corto se
// completan casillas vacías y si llegara más largo solo se usan los seis primeros.
func otpCodeDigits(code string) []string {
	runes := []rune(code)
	digits := make([]string, otpBoxCount)
	for i := 0; i < otpBoxCount && i < len(runes); i++ {
		digits[i] = string(runes[i])
	}
	return digits
}

type otpEmailData struct {
	Preheader  string
	Title      string
	Intro      string
	CodeDigits []string
	Expiry     string
}

// renderOTPText construye la alternativa en texto plano del correo (sin HTML ni recursos).
func renderOTPText(title, intro, code string, expiresIn time.Duration) string {
	return fmt.Sprintf("GATEWAY\n\n%s\n\n%s\n\nCódigo: %s\n\n%s\n\nSi no solicitaste este código, puedes ignorar este correo. Nunca compartas el código con nadie.\n\nEste mensaje fue enviado automáticamente por GATEWAY. No respondas a este correo.\n",
		title, intro, code, expiryNotice(expiresIn))
}

// otpEmailHTML es la única plantilla para login y registro; solo cambian los textos.
// Usa tablas, estilos inline y ningún recurso externo para maximizar compatibilidad.
const otpEmailHTML = `<!doctype html>
<html lang="es">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <meta name="color-scheme" content="light">
    <meta name="supported-color-schemes" content="light">
    <title>{{.Title}}</title>
    <style>
      /* Ajuste para pantallas estrechas; los estilos inline conservan el tamano de escritorio como respaldo. */
      @media only screen and (max-width: 480px) {
        .email-outer { padding-left: 8px !important; padding-right: 8px !important; }
        .email-card-pad { padding-left: 12px !important; padding-right: 12px !important; }
        .otp-digit { width: 40px !important; height: 46px !important; font-size: 21px !important; line-height: 21px !important; }
        .otp-gap { width: 4px !important; height: 48px !important; }
      }
    </style>
  </head>
  <body style="margin:0;padding:0;width:100%;background-color:#F8FAFC;color:#111827;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;-webkit-text-size-adjust:100%;-ms-text-size-adjust:100%;">
    <div style="display:none;font-size:1px;line-height:1px;max-height:0;max-width:0;opacity:0;overflow:hidden;mso-hide:all;color:#F8FAFC;">{{.Preheader}}</div>
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;background-color:#F8FAFC;">
      <tr>
        <td align="center" class="email-outer" style="padding:24px 16px;">
          <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" align="center" style="width:100%;max-width:560px;border-collapse:collapse;">
            <tr>
              <td style="padding:0;background-color:#FFFFFF;border:1px solid #E5E7EB;border-radius:16px;">
                <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;">
                  <tr>
                    <td class="email-card-pad" style="padding:36px 36px 32px 36px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#111827;">
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;">
                        <tr>
                          <td style="font-size:12px;line-height:16px;font-weight:600;letter-spacing:0.12em;text-transform:uppercase;color:#111827;">GATEWAY</td>
                        </tr>
                      </table>
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;">
                        <tr>
                          <td style="padding-top:28px;font-size:25px;line-height:32px;font-weight:600;letter-spacing:-0.2px;color:#111827;">{{.Title}}</td>
                        </tr>
                      </table>
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;">
                        <tr>
                          <td style="padding-top:12px;font-size:15px;line-height:24px;color:#6B7280;">{{.Intro}}</td>
                        </tr>
                      </table>
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;margin-top:28px;border-collapse:collapse;">
                        <tr>
                          <td align="center" style="padding:0;">
                            <table role="presentation" cellpadding="0" cellspacing="0" border="0" align="center" style="border-collapse:separate;border-spacing:0;margin:0 auto;">
                              <tr>
                                {{- range $index, $digit := .CodeDigits}}
                                {{- if $index}}<td width="8" height="52" class="otp-gap" style="width:8px;height:52px;padding:0;font-size:0;line-height:0;"></td>{{end}}
                                <td width="46" height="50" align="center" valign="middle" class="otp-digit" style="width:46px;height:50px;padding:0;background-color:#FFFFFF;border:1px solid #D1D5DB;border-radius:12px;font-family:'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:24px;line-height:24px;font-weight:700;color:#111827;text-align:center;vertical-align:middle;mso-line-height-rule:exactly;">{{$digit}}</td>
                                {{- end}}
                              </tr>
                            </table>
                          </td>
                        </tr>
                      </table>
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;">
                        <tr>
                          <td style="padding-top:12px;font-size:13px;line-height:20px;color:#6B7280;">{{.Expiry}}</td>
                        </tr>
                      </table>
                      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;margin-top:24px;border-collapse:collapse;">
                        <tr>
                          <td style="padding-top:20px;border-top:1px solid #E5E7EB;font-size:13px;line-height:20px;color:#6B7280;">Si no solicitaste este código, puedes ignorar este correo. Por seguridad, nunca compartas el código con nadie.</td>
                        </tr>
                      </table>
                    </td>
                  </tr>
                </table>
              </td>
            </tr>
            <tr>
              <td align="center" style="padding:20px 8px 0 8px;font-family:Inter,-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:12px;line-height:18px;color:#6B7280;">Este mensaje fue enviado automáticamente por GATEWAY. No respondas a este correo.</td>
            </tr>
          </table>
        </td>
      </tr>
    </table>
  </body>
</html>`

var otpEmailTemplate = template.Must(template.New("otp_email").Parse(otpEmailHTML))

// renderOTPEmail usa html/template para escapar contextualmente todos los valores dinámicos.
func renderOTPEmail(preheader, title, intro, code string, expiresIn time.Duration) string {
	var buf bytes.Buffer
	data := otpEmailData{
		Preheader:  preheader,
		Title:      title,
		Intro:      intro,
		CodeDigits: otpCodeDigits(code),
		Expiry:     expiryNotice(expiresIn),
	}
	// La plantilla es constante y solo recibe cadenas; escribir en bytes.Buffer no falla.
	_ = otpEmailTemplate.Execute(&buf, data)
	return buf.String()
}
