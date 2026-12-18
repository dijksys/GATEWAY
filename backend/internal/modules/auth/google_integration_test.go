package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gateway/internal/config"
	"gateway/internal/database"
	"gateway/internal/modules/users"
	"gateway/internal/shared/security"
)

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL no configurado; se omiten las pruebas de integración con PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("conectar a PostgreSQL: %v", err)
	}
	t.Cleanup(pool.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := database.Migrate(ctx, pool, logger); err != nil {
		t.Fatalf("aplicar migraciones: %v", err)
	}
	return pool
}

var googleTestSeq atomic.Uint64

func uniqueGoogleEmail(tag string) string {
	return fmt.Sprintf("google.test.%s.%d.%d@example.com", tag, time.Now().UnixNano(), googleTestSeq.Add(1))
}

func cleanupUserByEmail(t *testing.T, pool *pgxpool.Pool, email string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
}

func TestResolveGoogleUserNewAndLinked(t *testing.T) {
	pool := testDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	t.Run("usuario nuevo crea cuenta e identidad una sola vez", func(t *testing.T) {
		email := uniqueGoogleEmail("nuevo")
		cleanupUserByEmail(t, pool, email)
		subject := "sub-nuevo-" + email

		user, err := repo.ResolveGoogleUser(ctx, subject, email, "Ana Pérez")
		if err != nil {
			t.Fatalf("ResolveGoogleUser() error = %v", err)
		}
		if user.Email != email || user.FullName != "Ana Pérez" || !user.EmailVerified || user.ID == "" {
			t.Errorf("usuario creado inesperado: %+v", user)
		}

		var linkedUserID, provider, providerSubject, emailAtLink string
		if err := pool.QueryRow(ctx,
			`SELECT user_id::text, provider, provider_subject, email_at_link
			 FROM user_identities WHERE provider = 'google' AND provider_subject = $1`, subject,
		).Scan(&linkedUserID, &provider, &providerSubject, &emailAtLink); err != nil {
			t.Fatalf("identidad no creada: %v", err)
		}
		if linkedUserID != user.ID || provider != "google" || providerSubject != subject || emailAtLink != email {
			t.Errorf("identidad inesperada: user=%s provider=%s sub=%s email=%s", linkedUserID, provider, providerSubject, emailAtLink)
		}

		// Un segundo login con el mismo subject no duplica ni sobrescribe datos locales.
		again, err := repo.ResolveGoogleUser(ctx, subject, "cambiado."+email, "Otro Nombre")
		if err != nil {
			t.Fatalf("segundo ResolveGoogleUser() error = %v", err)
		}
		if again.ID != user.ID || again.Email != email || again.FullName != "Ana Pérez" {
			t.Errorf("segundo login alteró al usuario: %+v", again)
		}
		var usersCount, identitiesCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE provider_subject = $1`, subject).Scan(&identitiesCount)
		if usersCount != 1 || identitiesCount != 1 {
			t.Errorf("duplicados: users=%d identities=%d, want 1 y 1", usersCount, identitiesCount)
		}
	})

	t.Run("email verificado existente vincula sin duplicar y conserva nombre local", func(t *testing.T) {
		email := uniqueGoogleEmail("local")
		cleanupUserByEmail(t, pool, email)
		var localID string
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Nombre Local', TRUE) RETURNING id::text`, email,
		).Scan(&localID); err != nil {
			t.Fatalf("insertar usuario local: %v", err)
		}
		subject := "sub-local-" + email

		user, err := repo.ResolveGoogleUser(ctx, subject, email, "Nombre Google")
		if err != nil {
			t.Fatalf("ResolveGoogleUser() error = %v", err)
		}
		if user.ID != localID || user.FullName != "Nombre Local" || user.Email != email || !user.EmailVerified {
			t.Errorf("debió conservar el usuario local: %+v", user)
		}
		var linkedUserID string
		if err := pool.QueryRow(ctx,
			`SELECT user_id::text FROM user_identities WHERE provider = 'google' AND provider_subject = $1`, subject,
		).Scan(&linkedUserID); err != nil {
			t.Fatalf("identidad no vinculada: %v", err)
		}
		if linkedUserID != localID {
			t.Errorf("identidad vinculada a %s, want %s", linkedUserID, localID)
		}
		var usersCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		if usersCount != 1 {
			t.Errorf("usuarios con el email = %d, want 1", usersCount)
		}
	})

	t.Run("usuario local sin verificar no se vincula", func(t *testing.T) {
		email := uniqueGoogleEmail("sinverificar")
		cleanupUserByEmail(t, pool, email)
		if _, err := pool.Exec(ctx,
			`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Pendiente', FALSE)`, email,
		); err != nil {
			t.Fatalf("insertar usuario no verificado: %v", err)
		}
		subject := "sub-sinverificar-" + email

		_, err := repo.ResolveGoogleUser(ctx, subject, email, "Nombre Google")
		if !errors.Is(err, ErrGoogleAccountUnverified) {
			t.Fatalf("ResolveGoogleUser() error = %v, want ErrGoogleAccountUnverified", err)
		}
		var identitiesCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE provider_subject = $1`, subject).Scan(&identitiesCount)
		if identitiesCount != 0 {
			t.Errorf("no debe crearse identidad para usuario sin verificar (count=%d)", identitiesCount)
		}
		var verified bool
		var fullName string
		_ = pool.QueryRow(ctx, `SELECT email_verified, full_name FROM users WHERE email = $1`, email).Scan(&verified, &fullName)
		if verified || fullName != "Pendiente" {
			t.Errorf("el usuario local no debió modificarse: verified=%v fullName=%q", verified, fullName)
		}
	})

	t.Run("nombre vacio usa fallback controlado", func(t *testing.T) {
		email := uniqueGoogleEmail("fallback")
		cleanupUserByEmail(t, pool, email)
		user, err := repo.ResolveGoogleUser(ctx, "sub-fallback-"+email, email, googleFullName("   "))
		if err != nil {
			t.Fatalf("ResolveGoogleUser() error = %v", err)
		}
		if user.FullName != "Usuario de Google" {
			t.Errorf("full_name = %q, want Usuario de Google", user.FullName)
		}
	})
}

func TestResolveGoogleUserConcurrent(t *testing.T) {
	pool := testDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	t.Run("dos callbacks concurrentes misma identidad no duplican", func(t *testing.T) {
		email := uniqueGoogleEmail("concurrente")
		cleanupUserByEmail(t, pool, email)
		subject := "sub-concurrente-" + email

		results := make([]users.User, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], errs[i] = repo.ResolveGoogleUser(ctx, subject, email, "Concurrente")
			}(i)
		}
		wg.Wait()

		for i := 0; i < 2; i++ {
			if errs[i] != nil {
				t.Fatalf("goroutine %d error = %v", i, errs[i])
			}
		}
		if results[0].ID != results[1].ID {
			t.Errorf("IDs distintos: %s vs %s", results[0].ID, results[1].ID)
		}
		var usersCount, identitiesCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE provider_subject = $1`, subject).Scan(&identitiesCount)
		if usersCount != 1 || identitiesCount != 1 {
			t.Errorf("concurrencia duplicó filas: users=%d identities=%d", usersCount, identitiesCount)
		}
	})
}

func integrationConfig() config.Config {
	return config.Config{
		GoogleOAuthEnabled: true,
		GoogleClientID:     "client-id.apps.googleusercontent.com",
		GoogleClientSecret: "super-secret-value",
		GoogleRedirectURL:  "http://localhost:3000/api/v1/auth/google/callback",
		FrontendOrigin:     "https://gateway.example",
		CookieSecure:       true,
		SessionTTL:         12 * time.Hour,
		RememberSessionTTL: 30 * 24 * time.Hour,
	}
}

func TestGoogleCallbackIntegrationCreatesLocalSession(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	cfg := integrationConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	usersSvc := users.NewService(users.NewRepository(pool))
	authRepo := NewRepository(pool)
	svc := NewService(authRepo, usersSvc, nil, nil, cfg, logger)

	t.Run("callback exitoso crea usuario, sesion local y cookie volatil", func(t *testing.T) {
		email := uniqueGoogleEmail("callback")
		cleanupUserByEmail(t, pool, email)
		subject := "sub-callback-" + email
		provider := &fakeGoogleProvider{identity: GoogleIdentity{
			Subject:       subject,
			Email:         strings.ToUpper(email),
			EmailVerified: true,
			Name:          "  Usuario   Google  ",
		}}
		handler := NewHandler(svc, cfg, provider)

		req := validGoogleCallbackRequest("state-int", "nonce-int", "verifier-int")
		req.URL.RawQuery += "&redirect=" + "https://evil.example"
		rec := httptest.NewRecorder()
		handler.GoogleCallback(rec, req)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (%s)", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "https://gateway.example/continue" {
			t.Errorf("Location = %q, want https://gateway.example/continue (sin open redirect)", got)
		}
		cookies := rec.Result().Cookies()
		sessionCookie := findCookie(cookies, "auth_session")
		if sessionCookie == nil || sessionCookie.Value == "" {
			t.Fatalf("no se emitió auth_session: %v", cookies)
		}
		if !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
			t.Errorf("atributos de auth_session incorrectos: %+v", sessionCookie)
		}
		if sessionCookie.MaxAge != 0 || !sessionCookie.Expires.IsZero() {
			t.Errorf("la sesión de Google debe ser cookie volátil sin Max-Age/Expires: %+v", sessionCookie)
		}
		assertTempCookiesCleared(t, rec)
		if provider.lastCode != "auth-code" || provider.lastVerifier != "verifier-int" || provider.lastNonce != "nonce-int" {
			t.Errorf("proveedor recibió code=%q verifier=%q nonce=%q", provider.lastCode, provider.lastVerifier, provider.lastNonce)
		}

		var userID, userEmail, fullName string
		var emailVerified bool
		if err := pool.QueryRow(ctx,
			`SELECT id::text, email, full_name, email_verified FROM users WHERE email = $1`, email,
		).Scan(&userID, &userEmail, &fullName, &emailVerified); err != nil {
			t.Fatalf("usuario no creado: %v", err)
		}
		if userEmail != email || fullName != "Usuario Google" || !emailVerified {
			t.Errorf("usuario creado inesperado: email=%q fullName=%q verified=%v", userEmail, fullName, emailVerified)
		}

		tokenHash := security.HashToken(sessionCookie.Value)
		if tokenHash == sessionCookie.Value {
			t.Fatal("el token de sesión no debe guardarse en claro")
		}
		var rememberMe bool
		var sessionUserID string
		var ttl time.Duration
		if err := pool.QueryRow(ctx,
			`SELECT user_id::text, remember_me, expires_at - created_at FROM sessions WHERE token_hash = $1`, tokenHash,
		).Scan(&sessionUserID, &rememberMe, &ttl); err != nil {
			t.Fatalf("sesión no creada con hash del token: %v", err)
		}
		if sessionUserID != userID || rememberMe {
			t.Errorf("sesión inesperada: user=%s remember=%v", sessionUserID, rememberMe)
		}
		if ttl < 11*time.Hour+55*time.Minute || ttl > 12*time.Hour+5*time.Minute {
			t.Errorf("TTL de sesión = %v, want ~12h", ttl)
		}

		principal, err := svc.ResolveSession(ctx, sessionCookie.Value)
		if err != nil {
			t.Fatalf("ResolveSession() error = %v", err)
		}
		if principal.UserID != userID || principal.Email != email {
			t.Errorf("principal inesperado: %+v", principal)
		}

		// El logout local revoca la sesión igual que con OTP.
		if err := svc.RevokeSession(ctx, principal.SessionID); err != nil {
			t.Fatalf("RevokeSession() error = %v", err)
		}
		if _, err := svc.ResolveSession(ctx, sessionCookie.Value); !errors.Is(err, ErrInvalidSession) {
			t.Errorf("tras logout ResolveSession() error = %v, want ErrInvalidSession", err)
		}
	})

	t.Run("callback exitoso en local redirige a localhost y emite cookie HTTP", func(t *testing.T) {
		email := uniqueGoogleEmail("callback-local")
		cleanupUserByEmail(t, pool, email)
		subject := "sub-callback-local-" + email
		provider := &fakeGoogleProvider{identity: GoogleIdentity{
			Subject:       subject,
			Email:         email,
			EmailVerified: true,
			Name:          "Usuario Local",
		}}
		localCfg := integrationConfig()
		localCfg.AppEnv = "development"
		localCfg.FrontendOrigin = "http://localhost:3000/"
		localCfg.CookieSecure = false
		if err := localCfg.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		if localCfg.FrontendOrigin != "http://localhost:3000" {
			t.Fatalf("FrontendOrigin normalizado = %q", localCfg.FrontendOrigin)
		}
		handler := NewHandler(svc, localCfg, provider)

		rec := httptest.NewRecorder()
		handler.GoogleCallback(rec, validGoogleCallbackRequest("state-local", "nonce-local", "verifier-local"))

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		location := rec.Header().Get("Location")
		if location != "http://localhost:3000/continue" {
			t.Errorf("Location = %q, want http://localhost:3000/continue", location)
		}
		if strings.Contains(location, "evil.example") {
			t.Errorf("Location no debe apuntar a parámetros externos: %q", location)
		}
		cookies := rec.Result().Cookies()
		sessionCookie := findCookie(cookies, "auth_session")
		if sessionCookie == nil || sessionCookie.Value == "" {
			t.Fatalf("no se emitió auth_session: %v", cookies)
		}
		if sessionCookie.Secure {
			t.Error("auth_session no debe llevar Secure con COOKIE_SECURE=false en HTTP local")
		}
		if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
			t.Errorf("atributos de auth_session incorrectos: %+v", sessionCookie)
		}
		if sessionCookie.MaxAge != 0 || !sessionCookie.Expires.IsZero() {
			t.Errorf("la sesión de Google debe ser cookie volátil: %+v", sessionCookie)
		}
		assertTempCookiesCleared(t, rec)
	})

	t.Run("email local sin verificar se rechaza sin crear sesion", func(t *testing.T) {
		email := uniqueGoogleEmail("callback-sinverificar")
		cleanupUserByEmail(t, pool, email)
		if _, err := pool.Exec(ctx,
			`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Pendiente', FALSE)`, email,
		); err != nil {
			t.Fatalf("insertar usuario no verificado: %v", err)
		}
		subject := "sub-callback-sinverificar-" + email
		provider := &fakeGoogleProvider{identity: GoogleIdentity{Subject: subject, Email: email, EmailVerified: true, Name: "Google"}}
		handler := NewHandler(svc, cfg, provider)

		rec := httptest.NewRecorder()
		handler.GoogleCallback(rec, validGoogleCallbackRequest("state-int2", "nonce-int2", "verifier-int2"))

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "https://gateway.example/login?error=google_oauth_email_unverified" {
			t.Errorf("Location = %q", got)
		}
		if hasSessionCookie(rec) {
			t.Error("no debe emitir auth_session para cuenta local sin verificar")
		}
		assertTempCookiesCleared(t, rec)
		var identitiesCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE provider_subject = $1`, subject).Scan(&identitiesCount)
		if identitiesCount != 0 {
			t.Errorf("no debe vincularse identidad (count=%d)", identitiesCount)
		}
	})
}
