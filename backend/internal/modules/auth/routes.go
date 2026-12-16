package auth

import (
	"net/http"

	"gateway/internal/shared/middleware"
)

func RegisterRoutes(mux *http.ServeMux, h *Handler, svc *Service, limiter *middleware.RateLimiter) {
	guard := middleware.AuthGuard(svc.ResolveSession)

	limited := func(fn http.HandlerFunc) http.Handler {
		return limiter.Middleware(fn)
	}

	mux.Handle("POST /api/v1/auth/register/request-otp", limited(h.RequestRegisterOTP))
	mux.Handle("POST /api/v1/auth/register/verify-otp", limited(h.VerifyRegisterOTP))
	mux.Handle("POST /api/v1/auth/login/request-otp", limited(h.RequestLoginOTP))
	mux.Handle("POST /api/v1/auth/login/verify-otp", limited(h.VerifyLoginOTP))

	mux.Handle("GET /api/v1/auth/me", guard(http.HandlerFunc(h.Me)))
	mux.Handle("POST /api/v1/auth/logout", guard(http.HandlerFunc(h.Logout)))
}
