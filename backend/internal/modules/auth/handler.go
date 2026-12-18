package auth

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"gateway/internal/config"
	"gateway/internal/modules/users"
	"gateway/internal/shared/httpresp"
	"gateway/internal/shared/middleware"
	"gateway/internal/shared/security"
)

type Handler struct {
	svc    *Service
	cfg    config.Config
	google GoogleOAuthProvider
}

func NewHandler(svc *Service, cfg config.Config, google GoogleOAuthProvider) *Handler {
	return &Handler{svc: svc, cfg: cfg, google: google}
}

func (h *Handler) RequestRegisterOTP(w http.ResponseWriter, r *http.Request) {
	var in RegisterRequestOTPInput
	if !httpresp.DecodeJSON(w, r, &in) {
		return
	}
	in.Normalize()
	if err := in.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.svc.RequestRegisterOTP(r.Context(), in, middleware.ClientIP(r)); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeOTPSent(w)
}

func (h *Handler) VerifyRegisterOTP(w http.ResponseWriter, r *http.Request) {
	var in RegisterVerifyInput
	if !httpresp.DecodeJSON(w, r, &in) {
		return
	}
	in.Normalize()
	if err := in.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	user, token, err := h.svc.VerifyRegister(r.Context(), in, r.UserAgent(), middleware.ClientIP(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.setSessionCookie(w, token, in.RememberMe)
	httpresp.OK(w, map[string]any{"user": user})
}

func (h *Handler) RequestLoginOTP(w http.ResponseWriter, r *http.Request) {
	var in LoginRequestOTPInput
	if !httpresp.DecodeJSON(w, r, &in) {
		return
	}
	in.Normalize()
	if err := in.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.svc.RequestLoginOTP(r.Context(), in, middleware.ClientIP(r)); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeOTPSent(w)
}

func (h *Handler) VerifyLoginOTP(w http.ResponseWriter, r *http.Request) {
	var in LoginVerifyInput
	if !httpresp.DecodeJSON(w, r, &in) {
		return
	}
	in.Normalize()
	if err := in.Validate(); err != nil {
		h.writeError(w, r, err)
		return
	}
	user, token, err := h.svc.VerifyLogin(r.Context(), in, r.UserAgent(), middleware.ClientIP(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.setSessionCookie(w, token, in.RememberMe)
	httpresp.OK(w, map[string]any{"user": user})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.UserFrom(r.Context())
	if !ok {
		httpresp.Error(w, http.StatusUnauthorized, "unauthorized", "Inicia sesión para continuar.")
		return
	}
	user, err := h.svc.Me(r.Context(), principal.UserID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpresp.OK(w, map[string]any{"user": user})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.UserFrom(r.Context())
	if !ok {
		httpresp.Error(w, http.StatusUnauthorized, "unauthorized", "Inicia sesión para continuar.")
		return
	}
	if err := h.svc.RevokeSession(r.Context(), principal.SessionID); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.clearSessionCookie(w)
	httpresp.OK(w, map[string]any{"message": "Sesión cerrada correctamente."})
}

func (h *Handler) writeOTPSent(w http.ResponseWriter) {
	httpresp.OK(w, map[string]any{
		"message":      "Te enviamos un código de verificación a tu correo.",
		"expires_in":   int(h.cfg.OTPExpiry.Seconds()),
		"resend_after": int(h.cfg.OTPCooldown.Seconds()),
	})
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		httpresp.Error(w, http.StatusBadRequest, "validation_error", validationErr.Message)
		return
	}

	var cooldownErr *CooldownError
	if errors.As(err, &cooldownErr) {
		seconds := int(math.Ceil(cooldownErr.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		httpresp.ErrorWithMeta(w, http.StatusTooManyRequests, "otp_cooldown",
			fmt.Sprintf("Espera %d segundos antes de solicitar otro código.", seconds),
			map[string]any{"retry_after": seconds})
		return
	}

	switch {
	case errors.Is(err, users.ErrEmailExists):
		httpresp.Error(w, http.StatusConflict, "email_exists", "Ya existe una cuenta registrada con acceso mediante código para este correo. Inicia sesión con tu código de verificación.")
	case errors.Is(err, users.ErrNotFound):
		httpresp.Error(w, http.StatusNotFound, "user_not_found", "No existe una cuenta con acceso mediante código para este correo electrónico.")
	case errors.Is(err, ErrInvalidOTP):
		httpresp.Error(w, http.StatusBadRequest, "invalid_otp", "El código es incorrecto. Verifica e intenta de nuevo.")
	case errors.Is(err, ErrOTPExpired):
		httpresp.Error(w, http.StatusBadRequest, "otp_expired", "El código ha expirado. Solicita uno nuevo.")
	case errors.Is(err, ErrTooManyAttempts):
		httpresp.Error(w, http.StatusTooManyRequests, "too_many_attempts", "Demasiados intentos fallidos. Solicita un nuevo código.")
	case errors.Is(err, ErrInvalidSession):
		httpresp.Error(w, http.StatusUnauthorized, "unauthorized", "Tu sesión expiró o no es válida.")
	case errors.Is(err, security.ErrTurnstileMissingToken), errors.Is(err, security.ErrTurnstileInvalid), errors.Is(err, security.ErrTurnstileActionMismatch):
		httpresp.Error(w, http.StatusBadRequest, "turnstile_invalid", "Verificación de seguridad inválida o expirada. Inténtalo de nuevo.")
	case errors.Is(err, security.ErrTurnstileUnavailable):
		httpresp.Error(w, http.StatusServiceUnavailable, "turnstile_unavailable", "No se pudo completar la verificación de seguridad. Inténtalo de nuevo.")
	default:
		h.svc.logger.Error("unhandled request error", "path", r.URL.Path, "error", err)
		httpresp.Error(w, http.StatusInternalServerError, "internal_error", "Ocurrió un error inesperado. Intenta de nuevo.")
	}
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string, rememberMe bool) {
	cookie := &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
	if rememberMe {
		// Cookie persistente: sobrevive al cierre del navegador durante 30 dias.
		cookie.MaxAge = int(h.cfg.RememberSessionTTL.Seconds())
		cookie.Expires = time.Now().UTC().Add(h.cfg.RememberSessionTTL)
	} else {
		// Cookie de sesion volatil: sin Max-Age ni Expires el navegador la borra al cerrarse.
		cookie.MaxAge = 0
		cookie.Expires = time.Time{}
	}
	http.SetCookie(w, cookie)
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}
