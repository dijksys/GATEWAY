package mailer

import (
	"context"
	"time"
)

const (
	PurposeLogin    = "login"
	PurposeRegister = "register"
)

// OTPMessage describe el correo transaccional que se envía con el código OTP.
type OTPMessage struct {
	To        string
	FullName  string
	Code      string
	Purpose   string
	ExpiresIn time.Duration
}

// EmailSender abstrae el proveedor de correo para poder cambiar Resend por otro.
type EmailSender interface {
	SendOTP(ctx context.Context, msg OTPMessage) error
}
