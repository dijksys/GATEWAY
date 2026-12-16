package middleware

import (
	"context"
	"net/http"

	"gateway/internal/shared/httpresp"
)

const SessionCookieName = "auth_session"

// Principal es el usuario autenticado que viaja en el contexto de la petición.
type Principal struct {
	UserID    string
	Email     string
	FullName  string
	SessionID string
}

type principalKey struct{}

func WithUser(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func UserFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// AuthGuard valida la cookie de sesión con el resolvedor dado y deja el
// Principal en el contexto. Cualquier fallo de resolución responde 401.
func AuthGuard(resolve func(context.Context, string) (Principal, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(SessionCookieName)
			if err != nil || cookie.Value == "" {
				httpresp.Error(w, http.StatusUnauthorized, "unauthorized", "Inicia sesión para continuar.")
				return
			}

			principal, err := resolve(r.Context(), cookie.Value)
			if err != nil {
				httpresp.Error(w, http.StatusUnauthorized, "unauthorized", "Tu sesión expiró o no es válida.")
				return
			}

			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), principal)))
		})
	}
}
