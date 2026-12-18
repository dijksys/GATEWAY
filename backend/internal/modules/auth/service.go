package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gateway/internal/config"
	"gateway/internal/modules/users"
	"gateway/internal/shared/mailer"
	"gateway/internal/shared/middleware"
	"gateway/internal/shared/security"
)

type Service struct {
	repo      *Repository
	users     *users.Service
	sender    mailer.EmailSender
	turnstile security.TurnstileVerifier
	cfg       config.Config
	logger    *slog.Logger
}

func NewService(repo *Repository, usersSvc *users.Service, sender mailer.EmailSender, turnstile security.TurnstileVerifier, cfg config.Config, logger *slog.Logger) *Service {
	return &Service{
		repo:      repo,
		users:     usersSvc,
		sender:    sender,
		turnstile: turnstile,
		cfg:       cfg,
		logger:    logger,
	}
}

func (s *Service) RequestRegisterOTP(ctx context.Context, in RegisterRequestOTPInput, clientIP string) error {
	// Acepta la acción del Paso 1 ("register") y la del único widget del Paso 2 ("register_verify")
	// para que "Reenviar código" use el token fresco de ese widget sin montar uno adicional.
	if err := s.verifyTurnstile(ctx, in.TurnstileToken, clientIP, TurnstileActionRegister, TurnstileActionRegisterVerify); err != nil {
		return err
	}

	email := users.NormalizeEmail(in.Email)
	exists, err := s.repo.IdentityExists(ctx, ProviderEmailOTP, email)
	if err != nil {
		return err
	}
	if exists {
		return users.ErrEmailExists
	}
	return s.issueOTP(ctx, email, in.FullName, PurposeRegister)
}

func (s *Service) RequestLoginOTP(ctx context.Context, in LoginRequestOTPInput, clientIP string) error {
	// Acepta la acción del Paso 1 ("login") y la del único widget del Paso 2 ("login_verify")
	// para que "Reenviar código" use el token fresco de ese widget sin montar uno adicional.
	if err := s.verifyTurnstile(ctx, in.TurnstileToken, clientIP, TurnstileActionLogin, TurnstileActionLoginVerify); err != nil {
		return err
	}

	email := users.NormalizeEmail(in.Email)
	user, err := s.repo.FindUserByIdentity(ctx, ProviderEmailOTP, email)
	if err != nil {
		return err
	}
	return s.issueOTP(ctx, user.Email, user.FullName, PurposeLogin)
}

// verifyTurnstile se ejecuta antes de cualquier consulta a la base de datos, envío de
// correo, validación del hash OTP o incremento del contador de intentos.
func (s *Service) verifyTurnstile(ctx context.Context, token, clientIP string, actions ...string) error {
	if err := s.turnstile.VerifyAny(ctx, token, actions, clientIP); err != nil {
		s.logger.Warn("turnstile verification failed", "actions", actions, "error", err)
		return err
	}
	return nil
}

func (s *Service) VerifyRegister(ctx context.Context, in RegisterVerifyInput, userAgent, clientIP string) (users.User, string, error) {
	if err := s.verifyTurnstile(ctx, in.TurnstileToken, clientIP, TurnstileActionRegisterVerify); err != nil {
		return users.User{}, "", err
	}
	email := users.NormalizeEmail(in.Email)
	if err := s.verifyOTP(ctx, email, PurposeRegister, in.Code); err != nil {
		return users.User{}, "", err
	}

	user, err := s.repo.CreateOTPUser(ctx, email, in.FullName)
	if err != nil {
		return users.User{}, "", err
	}

	token, err := s.createSession(ctx, user.ID, in.RememberMe, userAgent)
	if err != nil {
		return users.User{}, "", err
	}

	s.logger.Info("user registered", "user_id", user.ID, "email", user.Email)
	return user, token, nil
}

func (s *Service) VerifyLogin(ctx context.Context, in LoginVerifyInput, userAgent, clientIP string) (users.User, string, error) {
	if err := s.verifyTurnstile(ctx, in.TurnstileToken, clientIP, TurnstileActionLoginVerify); err != nil {
		return users.User{}, "", err
	}
	email := users.NormalizeEmail(in.Email)
	if err := s.verifyOTP(ctx, email, PurposeLogin, in.Code); err != nil {
		return users.User{}, "", err
	}

	user, err := s.repo.FindUserByIdentity(ctx, ProviderEmailOTP, email)
	if err != nil {
		if errors.Is(err, users.ErrNotFound) {
			return users.User{}, "", ErrInvalidOTP
		}
		return users.User{}, "", err
	}

	token, err := s.createSession(ctx, user.ID, in.RememberMe, userAgent)
	if err != nil {
		return users.User{}, "", err
	}

	s.logger.Info("user logged in", "user_id", user.ID, "email", user.Email)
	return user, token, nil
}

// LoginWithGoogle resuelve o crea el usuario local a partir de una identidad de Google
// ya verificada y emite una sesión propia de GATEWAY con cookie de sesión (remember_me=false).
func (s *Service) LoginWithGoogle(ctx context.Context, identity GoogleIdentity, userAgent string) (users.User, string, error) {
	if strings.TrimSpace(identity.Subject) == "" || !identity.EmailVerified {
		return users.User{}, "", ErrGoogleInvalidIdentity
	}
	email := users.NormalizeEmail(identity.Email)
	if !users.IsValidEmail(email) {
		return users.User{}, "", ErrGoogleInvalidIdentity
	}

	user, err := s.repo.ResolveGoogleUser(ctx, identity.Subject, email, googleFullName(identity.Name))
	if err != nil {
		return users.User{}, "", err
	}

	token, err := s.createSession(ctx, user.ID, false, userAgent)
	if err != nil {
		return users.User{}, "", err
	}

	s.logger.Info("user logged in with google", "user_id", user.ID)
	return user, token, nil
}

func (s *Service) Me(ctx context.Context, userID string) (users.User, error) {
	user, err := s.users.FindByID(ctx, userID)
	if errors.Is(err, users.ErrNotFound) {
		return users.User{}, ErrInvalidSession
	}
	return user, err
}

// ResolveSession valida el token de la cookie contra la tabla sessions.
func (s *Service) ResolveSession(ctx context.Context, rawToken string) (middleware.Principal, error) {
	if rawToken == "" {
		return middleware.Principal{}, ErrInvalidSession
	}

	session, err := s.repo.FindSessionByHash(ctx, security.HashToken(rawToken))
	if err != nil {
		if !errors.Is(err, ErrSessionNotFound) {
			s.logger.Error("resolve session failed", "error", err)
		}
		return middleware.Principal{}, ErrInvalidSession
	}

	user, err := s.users.FindByID(ctx, session.UserID)
	if err != nil {
		if !errors.Is(err, users.ErrNotFound) {
			s.logger.Error("load session user failed", "error", err)
		}
		return middleware.Principal{}, ErrInvalidSession
	}
	if !user.EmailVerified {
		return middleware.Principal{}, ErrInvalidSession
	}

	return middleware.Principal{
		UserID:    user.ID,
		Email:     user.Email,
		FullName:  user.FullName,
		SessionID: session.ID,
	}, nil
}

func (s *Service) RevokeSession(ctx context.Context, sessionID string) error {
	return s.repo.DeleteSession(ctx, sessionID)
}

func (s *Service) issueOTP(ctx context.Context, email, fullName, purpose string) error {
	latest, err := s.repo.LatestOTP(ctx, email, purpose)
	switch {
	case err == nil:
		if elapsed := time.Since(latest.CreatedAt); elapsed < s.cfg.OTPCooldown {
			return &CooldownError{RetryAfter: s.cfg.OTPCooldown - elapsed}
		}
	case errors.Is(err, ErrOTPNotFound):
	default:
		return err
	}

	code, err := security.GenerateOTP()
	if err != nil {
		return err
	}

	if err := s.repo.InvalidateActiveOTPs(ctx, email, purpose); err != nil {
		return err
	}

	otp, err := s.repo.CreateOTP(ctx, email, security.HashOTP(s.cfg.OTPSecret, code), purpose, time.Now().Add(s.cfg.OTPExpiry))
	if err != nil {
		return err
	}

	msg := mailer.OTPMessage{
		To:        email,
		FullName:  fullName,
		Code:      code,
		Purpose:   purpose,
		ExpiresIn: s.cfg.OTPExpiry,
	}
	if err := s.sender.SendOTP(ctx, msg); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if delErr := s.repo.DeleteOTP(cleanupCtx, otp.ID); delErr != nil {
			s.logger.Error("failed to clean up unsent otp", "error", delErr)
		}
		s.logger.Error("failed to send otp email", "email", email, "purpose", purpose, "error", err)
		return fmt.Errorf("send otp email: %w", err)
	}

	s.logger.Info("otp issued", "email", email, "purpose", purpose)
	return nil
}

func (s *Service) verifyOTP(ctx context.Context, email, purpose, code string) error {
	otp, err := s.repo.LatestOTP(ctx, email, purpose)
	if err != nil {
		if errors.Is(err, ErrOTPNotFound) {
			return ErrInvalidOTP
		}
		return err
	}
	if otp.UsedAt != nil {
		return ErrInvalidOTP
	}
	if time.Now().After(otp.ExpiresAt) {
		return ErrOTPExpired
	}
	if otp.Attempts >= s.cfg.OTPMaxAttempts {
		return ErrTooManyAttempts
	}

	if !security.VerifyOTP(s.cfg.OTPSecret, code, otp.CodeHash) {
		if err := s.repo.IncrementAttempts(ctx, otp.ID); err != nil {
			return err
		}
		s.logger.Warn("invalid otp attempt", "email", email, "purpose", purpose, "attempts", otp.Attempts+1)
		return ErrInvalidOTP
	}

	consumed, err := s.repo.ConsumeOTP(ctx, otp.ID)
	if err != nil {
		return err
	}
	if !consumed {
		return ErrInvalidOTP
	}
	return nil
}

func (s *Service) createSession(ctx context.Context, userID string, rememberMe bool, userAgent string) (string, error) {
	rawToken, tokenHash, err := security.GenerateToken()
	if err != nil {
		return "", err
	}

	expiresAt := time.Now().UTC().Add(s.cfg.SessionDuration(rememberMe))
	if _, err := s.repo.CreateSession(ctx, userID, tokenHash, rememberMe, userAgent, expiresAt); err != nil {
		return "", err
	}
	return rawToken, nil
}
