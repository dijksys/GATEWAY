package auth

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gateway/internal/modules/users"
)

const (
	PurposeLogin    = "login"
	PurposeRegister = "register"
)

// Proveedores e orígenes canónicos de identidad. La autenticación se resuelve
// exclusivamente por la pareja (provider, provider_subject).
const (
	ProviderEmailOTP = "email_otp"
	ProviderGoogle   = "google"

	LinkOriginOTPSignup      = "otp_signup"
	LinkOriginGoogleSignup   = "google_signup"
	LinkOriginLegacyAutoLink = "legacy_auto_link"
	LinkOriginNeedsReview    = "needs_review"
)

// Acciones de Turnstile esperadas por cada endpoint. El widget del frontend
// debe declarar exactamente la misma acción para que el token sea válido.
const (
	TurnstileActionLogin          = "login"
	TurnstileActionRegister       = "register"
	TurnstileActionLoginVerify    = "login_verify"
	TurnstileActionRegisterVerify = "register_verify"
)

var (
	ErrOTPNotFound     = errors.New("otp not found")
	ErrInvalidOTP      = errors.New("invalid otp")
	ErrOTPExpired      = errors.New("otp expired")
	ErrTooManyAttempts = errors.New("too many otp attempts")
	ErrSessionNotFound = errors.New("session not found")
	ErrInvalidSession  = errors.New("invalid session")

	ErrGoogleInvalidIdentity = errors.New("invalid google identity")
)

var codePattern = regexp.MustCompile(`^\d{6}$`)

type OTPCode struct {
	ID        string
	Email     string
	CodeHash  string
	Purpose   string
	Attempts  int
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	RememberMe bool
	UserAgent  *string
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

// CooldownError indica cuánto falta para poder solicitar otro OTP.
type CooldownError struct {
	RetryAfter time.Duration
}

func (e *CooldownError) Error() string {
	return fmt.Sprintf("otp cooldown: retry after %s", e.RetryAfter)
}

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type RegisterRequestOTPInput struct {
	FullName       string `json:"full_name"`
	Email          string `json:"email"`
	TurnstileToken string `json:"turnstile_token"`
}

func (in *RegisterRequestOTPInput) Normalize() {
	in.FullName = users.NormalizeFullName(in.FullName)
	in.Email = users.NormalizeEmail(in.Email)
	in.TurnstileToken = strings.TrimSpace(in.TurnstileToken)
}

func (in RegisterRequestOTPInput) Validate() error {
	if !users.IsValidFullName(in.FullName) {
		return &ValidationError{Message: "Ingresa tu nombre completo (entre 2 y 120 caracteres)."}
	}
	if !users.IsValidEmail(in.Email) {
		return &ValidationError{Message: "Ingresa un correo electrónico válido."}
	}
	return nil
}

type RegisterVerifyInput struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Code     string `json:"code"`
	// Deprecated: campo legado aceptado por compatibilidad; se ignora porque toda sesión es persistente.
	RememberMe     bool   `json:"remember_me"`
	TurnstileToken string `json:"turnstile_token"`
}

func (in *RegisterVerifyInput) Normalize() {
	in.FullName = users.NormalizeFullName(in.FullName)
	in.Email = users.NormalizeEmail(in.Email)
	in.Code = strings.TrimSpace(in.Code)
	in.TurnstileToken = strings.TrimSpace(in.TurnstileToken)
}

func (in RegisterVerifyInput) Validate() error {
	if !users.IsValidFullName(in.FullName) {
		return &ValidationError{Message: "Ingresa tu nombre completo (entre 2 y 120 caracteres)."}
	}
	if !users.IsValidEmail(in.Email) {
		return &ValidationError{Message: "Ingresa un correo electrónico válido."}
	}
	if !codePattern.MatchString(in.Code) {
		return &ValidationError{Message: "El código debe tener 6 dígitos."}
	}
	return nil
}

type LoginRequestOTPInput struct {
	Email          string `json:"email"`
	TurnstileToken string `json:"turnstile_token"`
}

func (in *LoginRequestOTPInput) Normalize() {
	in.Email = users.NormalizeEmail(in.Email)
	in.TurnstileToken = strings.TrimSpace(in.TurnstileToken)
}

func (in LoginRequestOTPInput) Validate() error {
	if !users.IsValidEmail(in.Email) {
		return &ValidationError{Message: "Ingresa un correo electrónico válido."}
	}
	return nil
}

type LoginVerifyInput struct {
	Email string `json:"email"`
	Code  string `json:"code"`
	// Deprecated: campo legado aceptado por compatibilidad; se ignora porque toda sesión es persistente.
	RememberMe     bool   `json:"remember_me"`
	TurnstileToken string `json:"turnstile_token"`
}

func (in *LoginVerifyInput) Normalize() {
	in.Email = users.NormalizeEmail(in.Email)
	in.Code = strings.TrimSpace(in.Code)
	in.TurnstileToken = strings.TrimSpace(in.TurnstileToken)
}

func (in LoginVerifyInput) Validate() error {
	if !users.IsValidEmail(in.Email) {
		return &ValidationError{Message: "Ingresa un correo electrónico válido."}
	}
	if !codePattern.MatchString(in.Code) {
		return &ValidationError{Message: "El código debe tener 6 dígitos."}
	}
	return nil
}
