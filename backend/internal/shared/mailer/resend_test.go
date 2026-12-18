package mailer

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	loginSubject    = "Tu código de acceso a GATEWAY"
	loginTitle      = "Inicia sesión en GATEWAY"
	loginIntro      = "Introduce este código en la pantalla de acceso para continuar."
	registerSubject = "Verifica tu correo electrónico | GATEWAY"
	registerTitle   = "Verifica tu correo electrónico"
	registerIntro   = "Introduce este código para confirmar tu dirección de correo y completar el registro."
)

var (
	hiddenPreheaderPattern = regexp.MustCompile(`(?s)<div style="[^"]*display:none[^"]*">(.*?)</div>`)
	otpDigitCellPattern    = regexp.MustCompile(`(?s)<td\b[^>]*class="otp-digit"[^>]*>(.*?)</td>`)
	otpDigitTagPattern     = regexp.MustCompile(`<td\b[^>]*class="otp-digit"[^>]*>`)
	otpGapCellPattern      = regexp.MustCompile(`(?s)<td\b[^>]*class="otp-gap"[^>]*>(.*?)</td>`)
	otpGapTagPattern       = regexp.MustCompile(`<td\b[^>]*class="otp-gap"[^>]*>`)
)

// extractOTPDigits devuelve el contenido de cada casilla OTP en el orden del HTML.
func extractOTPDigits(html string) []string {
	matches := otpDigitCellPattern.FindAllStringSubmatch(html, -1)
	digits := make([]string, len(matches))
	for i, match := range matches {
		digits[i] = match[1]
	}
	return digits
}

func TestEmailCopy(t *testing.T) {
	subject, title, intro := emailCopy(PurposeLogin)
	if subject != loginSubject || title != loginTitle || intro != loginIntro {
		t.Errorf("login copy = (%q, %q, %q)", subject, title, intro)
	}

	subject, title, intro = emailCopy(PurposeRegister)
	if subject != registerSubject || title != registerTitle || intro != registerIntro {
		t.Errorf("register copy = (%q, %q, %q)", subject, title, intro)
	}

	loginSub, _, _ := emailCopy(PurposeLogin)
	registerSub, _, _ := emailCopy(PurposeRegister)
	if loginSub == registerSub {
		t.Error("login y register deben tener asuntos distintos")
	}
}

func TestEmailPreheaderHasNoOTP(t *testing.T) {
	digits := regexp.MustCompile(`\d`)
	for _, purpose := range []string{PurposeLogin, PurposeRegister} {
		preheader := emailPreheader(purpose)
		if preheader == "" || len(preheader) > 120 {
			t.Errorf("preheader(%q) vacío o demasiado largo: %q", purpose, preheader)
		}
		if digits.MatchString(preheader) {
			t.Errorf("preheader(%q) no debe contener dígitos ni OTP: %q", purpose, preheader)
		}
	}
}

func TestExpiryNoticeFromDuration(t *testing.T) {
	tests := []struct {
		name      string
		expiresIn time.Duration
		want      string
	}{
		{"diez minutos", 10 * time.Minute, "Este código vence en 10 minutos y solo puede utilizarse una vez."},
		{"siete minutos", 7 * time.Minute, "Este código vence en 7 minutos y solo puede utilizarse una vez."},
		{"un minuto exacto", time.Minute, "Este código vence en 1 minuto y solo puede utilizarse una vez."},
		{"treinta segundos no muestra cero", 30 * time.Second, "Este código vence en 1 minuto y solo puede utilizarse una vez."},
		{"noventa segundos redondea hacia arriba", 90 * time.Second, "Este código vence en 2 minutos y solo puede utilizarse una vez."},
		{"diez minutos y un segundo redondea hacia arriba", 10*time.Minute + time.Second, "Este código vence en 11 minutos y solo puede utilizarse una vez."},
		{"duracion cero usa minimo de un minuto", 0, "Este código vence en 1 minuto y solo puede utilizarse una vez."},
		{"duracion negativa usa minimo de un minuto", -5 * time.Minute, "Este código vence en 1 minuto y solo puede utilizarse una vez."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := expiryNotice(tc.expiresIn); got != tc.want {
				t.Errorf("expiryNotice(%v) = %q, want %q", tc.expiresIn, got, tc.want)
			}
		})
	}
}

func TestRenderOTPEmailPerPurpose(t *testing.T) {
	const code = "482913"
	tests := []struct {
		name    string
		purpose string
		subject string
		title   string
		intro   string
	}{
		{"login", PurposeLogin, loginSubject, loginTitle, loginIntro},
		{"register", PurposeRegister, registerSubject, registerTitle, registerIntro},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			subject, title, intro := emailCopy(tc.purpose)
			if subject != tc.subject {
				t.Errorf("subject = %q, want %q", subject, tc.subject)
			}
			preheader := emailPreheader(tc.purpose)
			html := renderOTPEmail(preheader, title, intro, code, 10*time.Minute)

			if !strings.HasPrefix(html, "<!doctype html>") {
				t.Error("el documento debe empezar por <!doctype html>")
			}
			for _, want := range []string{
				`<html lang="es">`,
				">GATEWAY</td>",
				tc.title,
				tc.intro,
				"Este código vence en 10 minutos y solo puede utilizarse una vez.",
				"Si no solicitaste este código, puedes ignorar este correo.",
				"nunca compartas el código con nadie.",
				"enviado automáticamente por GATEWAY",
				"No respondas a este correo.",
				`role="presentation"`,
				`cellpadding="0" cellspacing="0" border="0"`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("HTML sin %q", want)
				}
			}

			// Seis casillas independientes, un dígito por casilla y en el orden original.
			digits := extractOTPDigits(html)
			if len(digits) != 6 {
				t.Fatalf("casillas OTP = %d, want 6", len(digits))
			}
			for i, digit := range digits {
				if len([]rune(digit)) != 1 || strings.TrimSpace(digit) != digit {
					t.Errorf("casilla %d = %q, debe contener un único dígito sin espacios", i, digit)
				}
			}
			if got := strings.Join(digits, ","); got != "4,8,2,9,1,3" || strings.Join(digits, "") != code {
				t.Errorf("dígitos OTP = %s (join %q), want 4,8,2,9,1,3 (%s)", got, strings.Join(digits, ""), code)
			}
			if strings.Contains(html, ">"+code+"</td>") {
				t.Error("el OTP no debe renderizarse como un único bloque")
			}
			gaps := otpGapCellPattern.FindAllStringSubmatch(html, -1)
			if len(gaps) != 5 {
				t.Errorf("celdas separadoras = %d, want 5", len(gaps))
			}
			for i, gap := range gaps {
				if gap[1] != "" {
					t.Errorf("la celda separadora %d no debe contener caracteres: %q", i, gap[1])
				}
			}
			tags := otpDigitTagPattern.FindAllString(html, -1)
			if len(tags) != 6 {
				t.Fatalf("etiquetas de casilla OTP = %d, want 6", len(tags))
			}
			for i, tag := range tags {
				if strings.Contains(tag, "letter-spacing") {
					t.Errorf("casilla %d no debe depender de letter-spacing: %s", i, tag)
				}
				// Tamano de escritorio en atributos HTML y estilos inline (respaldo sin CSS).
				for _, attr := range []string{
					`width="46"`, `height="50"`,
					"width:46px", "height:50px",
					"font-size:24px", "line-height:24px", "font-weight:700",
					"border:1px solid #D1D5DB", "background-color:#FFFFFF", "border-radius:12px",
				} {
					if !strings.Contains(tag, attr) {
						t.Errorf("casilla %d sin %q: %s", i, attr, tag)
					}
				}
			}
			gapTags := otpGapTagPattern.FindAllString(html, -1)
			if len(gapTags) != 5 {
				t.Fatalf("etiquetas separadoras = %d, want 5", len(gapTags))
			}
			for i, tag := range gapTags {
				for _, attr := range []string{`width="8"`, `height="52"`, "width:8px", "height:52px"} {
					if !strings.Contains(tag, attr) {
						t.Errorf("separador %d sin %q: %s", i, attr, tag)
					}
				}
			}
			if strings.Contains(html, "&nbsp;") {
				t.Error("el HTML no debe usar &nbsp; para separar los dígitos")
			}

			// Ajuste responsive por clase dentro de <style>; los estilos inline siguen siendo el respaldo.
			for _, want := range []string{
				"<style>",
				"@media only screen and (max-width: 480px)",
				".email-outer { padding-left: 8px !important; padding-right: 8px !important; }",
				".email-card-pad { padding-left: 12px !important; padding-right: 12px !important; }",
				".otp-digit { width: 40px !important; height: 46px !important; font-size: 21px !important; line-height: 21px !important; }",
				".otp-gap { width: 4px !important; height: 48px !important; }",
				`class="email-outer"`,
				`class="email-card-pad"`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("HTML responsive sin %q", want)
				}
			}

			// El preheader está oculto, es breve y no contiene el OTP.
			match := hiddenPreheaderPattern.FindStringSubmatch(html)
			if len(match) != 2 {
				t.Fatalf("no se encontró el preheader oculto en el HTML")
			}
			if match[1] != preheader {
				t.Errorf("preheader renderizado = %q, want %q", match[1], preheader)
			}
			if strings.Contains(match[1], code) {
				t.Errorf("el preheader no debe contener el OTP: %q", match[1])
			}

			// Estructura basada en tablas; el único <div> es el preheader oculto.
			if strings.Count(html, "<div") != 1 {
				t.Errorf("solo debe existir un <div> (preheader oculto), hay %d", strings.Count(html, "<div"))
			}
			if strings.Count(html, "<table") < 5 {
				t.Errorf("la estructura debe usar tablas de presentación; hay %d", strings.Count(html, "<table"))
			}

			// Sin JavaScript, hojas externas, imágenes remotas ni recursos externos.
			lower := strings.ToLower(html)
			for _, forbidden := range []string{"<script", "javascript:", "<link", "<img", "<iframe", "url(", "@import", "http://", "https://"} {
				if strings.Contains(lower, forbidden) {
					t.Errorf("el HTML no debe contener %q", forbidden)
				}
			}
			if strings.Contains(html, "%!") {
				t.Errorf("el HTML contiene artefactos de formato: %q", html)
			}
		})
	}
}

func TestOTPCodeDigits(t *testing.T) {
	if got := strings.Join(otpCodeDigits("012345"), ","); got != "0,1,2,3,4,5" {
		t.Errorf("otpCodeDigits(012345) = %s, debe conservar el cero inicial", got)
	}
	if got := otpCodeDigits("012345"); len(got) != 6 || got[0] != "0" {
		t.Errorf("otpCodeDigits(012345) = %#v, want seis elementos empezando por 0", got)
	}
	if got := strings.Join(otpCodeDigits("12"), ","); got != "1,2,,,," {
		t.Errorf("otpCodeDigits(12) = %q, want seis casillas con relleno vacío", got)
	}
	if got := strings.Join(otpCodeDigits("1234567"), ""); got != "123456" {
		t.Errorf("otpCodeDigits(1234567) = %q, want solo los seis primeros", got)
	}
}

func TestOTPEmailSixBoxesKeepLeadingZeros(t *testing.T) {
	html := renderOTPEmail("Vista previa", "Título", "Introducción", "012345", 10*time.Minute)
	digits := extractOTPDigits(html)
	want := []string{"0", "1", "2", "3", "4", "5"}
	if len(digits) != len(want) {
		t.Fatalf("casillas OTP = %v, want %v", digits, want)
	}
	for i := range want {
		if digits[i] != want[i] {
			t.Errorf("casilla %d = %q, want %q", i, digits[i], want[i])
		}
	}
	if strings.Join(digits, "") != "012345" {
		t.Errorf("OTP renderizado = %q, want 012345", strings.Join(digits, ""))
	}
}

func TestRenderOTPEmailExpiryUsesArgument(t *testing.T) {
	preheader := "Vista previa"
	html := renderOTPEmail(preheader, "Título", "Introducción", "123456", 7*time.Minute)
	if !strings.Contains(html, "Este código vence en 7 minutos y solo puede utilizarse una vez.") {
		t.Error("la caducidad debe reflejar los 7 minutos recibidos")
	}
	if strings.Contains(html, "10 minutos") {
		t.Error("la caducidad no debe estar fijada en 10 minutos")
	}

	short := renderOTPEmail(preheader, "Título", "Introducción", "123456", 45*time.Second)
	if !strings.Contains(short, "Este código vence en 1 minuto y solo puede utilizarse una vez.") {
		t.Error("una duración positiva menor a un minuto debe mostrar 1 minuto")
	}
	if strings.Contains(short, "0 minutos") {
		t.Error("nunca debe mostrarse 0 minutos con una duración positiva")
	}
}

func TestRenderOTPEmailEscapesDynamicValues(t *testing.T) {
	preheader := `Vista previa <b>"arma"</b> & más`
	title := `Inicia <script>alert("x")</script> & sesión`
	intro := `Usa <img src=x onerror=alert(1)> y 'comillas'`
	code := `<b>12&34</b>`

	html := renderOTPEmail(preheader, title, intro, code, 10*time.Minute)

	for _, raw := range []string{"<script>", "<img", "<b>", "12&34", `alert("x")`} {
		if strings.Contains(html, raw) {
			t.Errorf("el HTML contiene un valor dinámico sin escapar: %q", raw)
		}
	}
	if regexp.MustCompile(`<\s*(script|img|b)\b`).MatchString(strings.ReplaceAll(html, "<body", "")) {
		// Las etiquetas legítimas de la plantilla no incluyen script/img/b; si aparecen, vienen de datos.
		if regexp.MustCompile(`<\s*(script|img)\b`).MatchString(html) {
			t.Error("el HTML contiene etiquetas ejecutables o de imagen no permitidas")
		}
	}
	for _, escaped := range []string{
		"&lt;script&gt;",
		"alert(&#34;x&#34;)",
		"&amp; sesión",
		"&lt;img src=x onerror=alert(1)&gt;",
		"&#39;comillas&#39;",
		"&lt;b&gt;&#34;arma&#34;&lt;/b&gt; &amp; más",
	} {
		if !strings.Contains(html, escaped) {
			t.Errorf("HTML sin el valor escapado %q", escaped)
		}
	}

	// El código también se escapa dentro de cada casilla (un único carácter por casilla).
	digits := extractOTPDigits(html)
	wantDigits := []string{"&lt;", "b", "&gt;", "1", "2", "&amp;"}
	if len(digits) != len(wantDigits) {
		t.Fatalf("casillas del código escapado = %v, want %v", digits, wantDigits)
	}
	for i := range wantDigits {
		if digits[i] != wantDigits[i] {
			t.Errorf("casilla escapada %d = %q, want %q", i, digits[i], wantDigits[i])
		}
		if strings.ContainsAny(digits[i], "<>") {
			t.Errorf("la casilla %d contiene caracteres sin escapar: %q", i, digits[i])
		}
	}

	// Un código de seis caracteres malicioso no puede inyectar etiquetas ni atributos.
	six := renderOTPEmail("Vista previa", "Título", "Introducción", `<b>&"'`, 10*time.Minute)
	gotSix := extractOTPDigits(six)
	wantSix := []string{"&lt;", "b", "&gt;", "&amp;", "&#34;", "&#39;"}
	if len(gotSix) != len(wantSix) {
		t.Fatalf("casillas del código malicioso = %v, want %v", gotSix, wantSix)
	}
	for i := range wantSix {
		if gotSix[i] != wantSix[i] {
			t.Errorf("casilla maliciosa %d = %q, want %q", i, gotSix[i], wantSix[i])
		}
	}
	if regexp.MustCompile(`<b[\s>]`).MatchString(six) {
		t.Error("el código malicioso inyectó una etiqueta <b>")
	}
}

func TestRenderOTPText(t *testing.T) {
	const code = "012345"
	tests := []struct {
		name    string
		purpose string
	}{
		{"login", PurposeLogin},
		{"register", PurposeRegister},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, title, intro := emailCopy(tc.purpose)
			text := renderOTPText(title, intro, code, 7*time.Minute)
			if !strings.HasPrefix(text, "GATEWAY\n\n") {
				t.Errorf("el texto plano debe empezar por el wordmark GATEWAY: %q", text)
			}
			for _, want := range []string{
				title,
				intro,
				"Código: 012345",
				"Este código vence en 7 minutos y solo puede utilizarse una vez.",
				"Si no solicitaste este código, puedes ignorar este correo.",
				"Nunca compartas el código con nadie.",
				"enviado automáticamente por GATEWAY",
				"No respondas a este correo.",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("texto plano sin %q:\n%s", want, text)
				}
			}
			if strings.Contains(text, "10 minutos") {
				t.Error("el texto plano no debe usar una caducidad fija de 10 minutos")
			}
			if strings.Contains(text, "0 1 2 3 4 5") {
				t.Error("el código debe ir concatenado sin separadores en el texto plano")
			}
			if strings.ContainsAny(text, "<>") {
				t.Errorf("el texto plano no debe contener etiquetas HTML: %q", text)
			}
		})
	}

	short := renderOTPText(loginTitle, loginIntro, "482913", 45*time.Second)
	if !strings.Contains(short, "Este código vence en 1 minuto y solo puede utilizarse una vez.") || strings.Contains(short, "0 minutos") {
		t.Errorf("caducidad incorrecta en texto plano corto: %q", short)
	}
}

func TestOTPBoxLayoutFitsWithoutOverflow(t *testing.T) {
	// Escritorio: casillas 46+2 de borde, 5 huecos de 8; contenido de tarjeta 560-2-72.
	desktopRow := 6*(46+2) + 5*8
	if desktopRow > 560-2-72 {
		t.Errorf("fila de escritorio = %dpx, excede el ancho interior de la tarjeta", desktopRow)
	}
	// Movil 320px: padding exterior 8, borde de tarjeta 1 y padding interior 12 por lado.
	mobileRow := 6*(40+2) + 5*4
	availableAt320 := 320 - 2*8 - 2*1 - 2*12
	if mobileRow > availableAt320 {
		t.Errorf("fila movil = %dpx, excede %dpx disponibles a 320px", mobileRow, availableAt320)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func fakeResendResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestResendSendOTPPayload(t *testing.T) {
	const (
		apiKey = "re_test_key"
		from   = "GATEWAY <no-reply@example.com>"
		to     = "persona@example.com"
		code   = "482913"
	)

	tests := []struct {
		name        string
		purpose     string
		wantSubject string
		wantTitle   string
	}{
		{"login", PurposeLogin, loginSubject, loginTitle},
		{"register", PurposeRegister, registerSubject, registerTitle},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotReq *http.Request
			var gotBody []byte
			sender := &ResendSender{
				apiKey: apiKey,
				from:   from,
				client: &http.Client{
					Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
						gotReq = req
						body, err := io.ReadAll(req.Body)
						if err != nil {
							return nil, err
						}
						gotBody = body
						return fakeResendResponse(http.StatusOK, `{"id":"email_test"}`), nil
					}),
				},
			}

			msg := OTPMessage{
				To:        to,
				FullName:  "Ana García",
				Code:      code,
				Purpose:   tc.purpose,
				ExpiresIn: 7 * time.Minute,
			}
			if err := sender.SendOTP(context.Background(), msg); err != nil {
				t.Fatalf("SendOTP() error = %v", err)
			}
			if gotReq == nil {
				t.Fatal("no se realizó la petición HTTP simulada")
			}
			if gotReq.Method != http.MethodPost || gotReq.URL.String() != resendEndpoint {
				t.Errorf("request = %s %s, want POST %s", gotReq.Method, gotReq.URL, resendEndpoint)
			}
			if got := gotReq.Header.Get("Authorization"); got != "Bearer "+apiKey {
				t.Errorf("Authorization = %q", got)
			}
			if got := gotReq.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}

			var rawPayload map[string]json.RawMessage
			if err := json.Unmarshal(gotBody, &rawPayload); err != nil {
				t.Fatalf("payload JSON inválido: %v", err)
			}
			for _, key := range []string{"from", "to", "subject", "html", "text"} {
				if _, ok := rawPayload[key]; !ok {
					t.Errorf("el payload JSON debe incluir %q", key)
				}
			}

			var payload resendRequest
			if err := json.Unmarshal(gotBody, &payload); err != nil {
				t.Fatalf("payload JSON inválido: %v", err)
			}
			if payload.From != from {
				t.Errorf("from = %q, want %q", payload.From, from)
			}
			if len(payload.To) != 1 || payload.To[0] != to {
				t.Errorf("to = %v, want [%s]", payload.To, to)
			}
			if payload.Subject != tc.wantSubject {
				t.Errorf("subject = %q, want %q", payload.Subject, tc.wantSubject)
			}
			for _, want := range []string{
				tc.wantTitle,
				"Este código vence en 7 minutos y solo puede utilizarse una vez.",
				"enviado automáticamente por GATEWAY",
			} {
				if !strings.Contains(payload.HTML, want) {
					t.Errorf("html del payload sin %q", want)
				}
			}
			payloadDigits := extractOTPDigits(payload.HTML)
			if len(payloadDigits) != 6 || strings.Join(payloadDigits, "") != code {
				t.Errorf("casillas OTP en payload = %v, want 6 con %s", payloadDigits, code)
			}
			if strings.Contains(payload.HTML, ">"+code+"</td>") {
				t.Error("el html del payload no debe contener el OTP como bloque único")
			}
			if strings.Contains(payload.HTML, "10 minutos") {
				t.Error("el html del payload no debe usar una caducidad fija de 10 minutos")
			}
			if strings.Contains(payload.HTML, "%!") {
				t.Error("el html del payload contiene artefactos de formato")
			}
			if strings.Contains(payload.HTML, msg.FullName) {
				t.Error("el nombre completo no debe incluirse en el cuerpo del correo")
			}
			match := hiddenPreheaderPattern.FindStringSubmatch(payload.HTML)
			if len(match) != 2 || strings.Contains(match[1], code) {
				t.Errorf("preheader ausente o con OTP: %v", match)
			}

			// Alternativa en texto plano: código concatenado sin separadores, caducidad y aviso.
			for _, want := range []string{
				tc.wantTitle,
				"Código: " + code,
				"Este código vence en 7 minutos y solo puede utilizarse una vez.",
				"Si no solicitaste este código, puedes ignorar este correo.",
				"Nunca compartas el código con nadie.",
				"enviado automáticamente por GATEWAY",
			} {
				if !strings.Contains(payload.Text, want) {
					t.Errorf("texto plano del payload sin %q: %q", want, payload.Text)
				}
			}
			if strings.Contains(payload.Text, "4 8 2 9 1 3") || strings.Contains(payload.Text, "10 minutos") {
				t.Errorf("texto plano con separadores o caducidad fija: %q", payload.Text)
			}
			if strings.ContainsAny(payload.Text, "<>") {
				t.Errorf("el texto plano no debe contener etiquetas HTML: %q", payload.Text)
			}
			if strings.Contains(payload.Text, msg.FullName) {
				t.Error("el texto plano no debe incluir el nombre completo")
			}
		})
	}
}

func TestResendSendOTPErrorStatus(t *testing.T) {
	sender := &ResendSender{
		apiKey: "re_test_key",
		from:   "GATEWAY <no-reply@example.com>",
		client: &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return fakeResendResponse(http.StatusInternalServerError, `{"message":"boom"}`), nil
			}),
		},
	}

	err := sender.SendOTP(context.Background(), OTPMessage{
		To:        "persona@example.com",
		Code:      "123456",
		Purpose:   PurposeLogin,
		ExpiresIn: 10 * time.Minute,
	})
	if err == nil || !strings.Contains(err.Error(), "unexpected status 500") {
		t.Fatalf("SendOTP() error = %v, want error de estado 500", err)
	}
}

func TestNewResendSenderSelectsImplementation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, ok := NewResendSender("", "GATEWAY <no-reply@example.com>", logger).(*devSender); !ok {
		t.Error("apiKey vacía debe devolver devSender")
	}
	if _, ok := NewResendSender("dev_mock", "GATEWAY <no-reply@example.com>", logger).(*devSender); !ok {
		t.Error("apiKey dev_mock debe devolver devSender")
	}
	if _, ok := NewResendSender("re_real_key", "GATEWAY <no-reply@example.com>", logger).(*ResendSender); !ok {
		t.Error("apiKey real debe devolver ResendSender")
	}
}
