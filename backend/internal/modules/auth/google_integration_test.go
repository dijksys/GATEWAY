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
		_, _ = pool.Exec(ctx, `DELETE FROM otp_codes WHERE email = $1`, email)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
}

func integrationConfig() config.Config {
	return config.Config{
		AppEnv:               "development",
		FrontendOrigin:       "http://localhost:3000",
		CookieSecure:         false,
		GoogleOAuthEnabled:   true,
		GoogleClientID:       "client-id.apps.googleusercontent.com",
		GoogleClientSecret:   "super-secret-value",
		GoogleRedirectURL:    "http://localhost:3000/api/v1/auth/google/callback",
		OTPSecret:            "test-otp-secret",
		OTPExpiry:            10 * time.Minute,
		OTPCooldown:          time.Minute,
		OTPMaxAttempts:       5,
		PersistentSessionTTL: 30 * 24 * time.Hour,
	}
}

func TestResolveGoogleUserPolicy(t *testing.T) {
	pool := testDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	t.Run("usuario nuevo crea cuenta e identidad google_signup una sola vez", func(t *testing.T) {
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

		var linkedUserID, provider, providerSubject, emailAtLink, linkOrigin string
		if err := pool.QueryRow(ctx,
			`SELECT user_id::text, provider, provider_subject, email_at_link, link_origin
			 FROM user_identities WHERE provider = 'google' AND provider_subject = $1`, subject,
		).Scan(&linkedUserID, &provider, &providerSubject, &emailAtLink, &linkOrigin); err != nil {
			t.Fatalf("identidad no creada: %v", err)
		}
		if linkedUserID != user.ID || provider != ProviderGoogle || providerSubject != subject || emailAtLink != email || linkOrigin != LinkOriginGoogleSignup {
			t.Errorf("identidad inesperada: user=%s provider=%s sub=%s email=%s origin=%s", linkedUserID, provider, providerSubject, emailAtLink, linkOrigin)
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

	t.Run("Google con correo de cuenta OTP crea una cuenta distinta sin vincular", func(t *testing.T) {
		email := uniqueGoogleEmail("cruce")
		cleanupUserByEmail(t, pool, email)
		otpUser, err := repo.CreateOTPUser(ctx, email, "Cuenta OTP")
		if err != nil {
			t.Fatalf("CreateOTPUser() error = %v", err)
		}
		subject := "sub-cruce-" + email

		googleUser, err := repo.ResolveGoogleUser(ctx, subject, email, "Cuenta Google")
		if err != nil {
			t.Fatalf("ResolveGoogleUser() error = %v", err)
		}
		if googleUser.ID == otpUser.ID {
			t.Fatalf("Google reutilizó la cuenta OTP: %s", googleUser.ID)
		}
		if googleUser.Email != email || googleUser.FullName != "Cuenta Google" || !googleUser.EmailVerified {
			t.Errorf("cuenta Google inesperada: %+v", googleUser)
		}

		var storedOTPName string
		if err := pool.QueryRow(ctx, `SELECT full_name FROM users WHERE id = $1::uuid`, otpUser.ID).Scan(&storedOTPName); err != nil {
			t.Fatalf("leer cuenta OTP: %v", err)
		}
		if storedOTPName != "Cuenta OTP" {
			t.Errorf("la cuenta OTP cambió de nombre: %q", storedOTPName)
		}

		rows, err := pool.Query(ctx,
			`SELECT i.provider, i.provider_subject, i.user_id::text, i.link_origin
			 FROM user_identities i JOIN users u ON u.id = i.user_id
			 WHERE u.email = $1 ORDER BY i.provider`, email)
		if err != nil {
			t.Fatalf("leer identidades: %v", err)
		}
		defer rows.Close()
		got := map[string]string{}
		providerSubjects := map[string]string{}
		for rows.Next() {
			var provider, providerSubject, userID, linkOrigin string
			if err := rows.Scan(&provider, &providerSubject, &userID, &linkOrigin); err != nil {
				t.Fatalf("scan identidad: %v", err)
			}
			got[provider] = userID + "|" + linkOrigin
			providerSubjects[provider] = providerSubject
		}
		if len(got) != 2 || got[ProviderEmailOTP] != otpUser.ID+"|"+LinkOriginOTPSignup || got[ProviderGoogle] != googleUser.ID+"|"+LinkOriginGoogleSignup {
			t.Errorf("identidades inesperadas: %v subjects=%v", got, providerSubjects)
		}
		if providerSubjects[ProviderEmailOTP] != email || providerSubjects[ProviderGoogle] != subject {
			t.Errorf("provider_subject incorrecto: %v", providerSubjects)
		}
	})

	t.Run("Google crea cuenta nueva aunque exista una fila local sin identidad con el mismo correo", func(t *testing.T) {
		email := uniqueGoogleEmail("local-sin-identidad")
		cleanupUserByEmail(t, pool, email)
		var localID string
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Local Sin Identidad', FALSE) RETURNING id::text`, email,
		).Scan(&localID); err != nil {
			t.Fatalf("insertar usuario local: %v", err)
		}
		subject := "sub-local-sin-identidad-" + email
		user, err := repo.ResolveGoogleUser(ctx, subject, email, "Google Nuevo")
		if err != nil {
			t.Fatalf("ResolveGoogleUser() error = %v", err)
		}
		if user.ID == localID || user.FullName != "Google Nuevo" {
			t.Errorf("debió crear una cuenta Google independiente: %+v local=%s", user, localID)
		}
		var usersCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		if usersCount != 2 {
			t.Errorf("usuarios con el email = %d, want 2", usersCount)
		}
	})

	for _, origin := range []string{LinkOriginLegacyAutoLink, LinkOriginNeedsReview} {
		t.Run("identidad "+origin+" no autentica", func(t *testing.T) {
			email := uniqueGoogleEmail(origin)
			cleanupUserByEmail(t, pool, email)
			var localID string
			if err := pool.QueryRow(ctx,
				`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Cuenta Existente', TRUE) RETURNING id::text`, email,
			).Scan(&localID); err != nil {
				t.Fatalf("insertar usuario local: %v", err)
			}
			subject := "sub-" + origin + "-" + email
			if _, err := pool.Exec(ctx,
				`INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
				 VALUES ($1::uuid, 'google', $2, $3, $4)`,
				localID, subject, email, origin,
			); err != nil {
				t.Fatalf("insertar identidad %s: %v", origin, err)
			}
			_, err := repo.ResolveGoogleUser(ctx, subject, email, "Nombre Google")
			if !errors.Is(err, ErrGoogleInvalidIdentity) {
				t.Fatalf("ResolveGoogleUser() error = %v, want ErrGoogleInvalidIdentity", err)
			}
			var usersCount, identitiesCount int
			_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
			_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE user_id = $1::uuid`, localID).Scan(&identitiesCount)
			if usersCount != 1 || identitiesCount != 1 {
				t.Errorf("no debe crearse otra cuenta ni modificar la identidad: users=%d identities=%d", usersCount, identitiesCount)
			}
		})
	}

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
		var origin string
		_ = pool.QueryRow(ctx, `SELECT link_origin FROM user_identities WHERE provider_subject = $1`, "sub-fallback-"+email).Scan(&origin)
		if origin != LinkOriginGoogleSignup {
			t.Errorf("link_origin = %q, want %q", origin, LinkOriginGoogleSignup)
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
			if results[i].ID != results[0].ID {
				t.Errorf("IDs distintos: %s vs %s", results[i].ID, results[0].ID)
			}
		}
		var usersCount, identitiesCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_identities i JOIN users u ON u.id = i.user_id WHERE u.email = $1`, email).Scan(&identitiesCount)
		if usersCount != 1 || identitiesCount != 1 {
			t.Errorf("concurrencia duplicó filas: users=%d identities=%d", usersCount, identitiesCount)
		}
	})

	t.Run("dos subjects concurrentes con el mismo email crean dos cuentas Google", func(t *testing.T) {
		email := uniqueGoogleEmail("concurrente-email")
		cleanupUserByEmail(t, pool, email)
		subjects := []string{"sub-a-" + email, "sub-b-" + email}

		results := make([]users.User, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], errs[i] = repo.ResolveGoogleUser(ctx, subjects[i], email, "Concurrente")
			}(i)
		}
		wg.Wait()

		for i := 0; i < 2; i++ {
			if errs[i] != nil {
				t.Fatalf("goroutine %d error = %v", i, errs[i])
			}
		}
		if results[0].ID == results[1].ID {
			t.Errorf("dos subjects distintos no deben compartir cuenta: %s", results[0].ID)
		}
		var usersCount, identitiesCount, distinctUsers int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx,
			`SELECT count(*), count(DISTINCT i.user_id)
			 FROM user_identities i JOIN users u ON u.id = i.user_id WHERE u.email = $1`, email,
		).Scan(&identitiesCount, &distinctUsers)
		if usersCount != 2 || identitiesCount != 2 || distinctUsers != 2 {
			t.Errorf("estado concurrente inesperado: users=%d identities=%d distinctUsers=%d", usersCount, identitiesCount, distinctUsers)
		}
	})
}

func TestOTPFlowsStillWork(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	cfg := integrationConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	usersSvc := users.NewService(users.NewRepository(pool))
	repo := NewRepository(pool)
	svc := NewService(repo, usersSvc, nil, security.BypassTurnstileVerifier{}, cfg, logger)

	email := uniqueGoogleEmail("otp-flow")
	cleanupUserByEmail(t, pool, email)

	if _, err := repo.CreateOTP(ctx, email, security.HashOTP(cfg.OTPSecret, "123456"), PurposeRegister, time.Now().Add(cfg.OTPExpiry)); err != nil {
		t.Fatalf("crear OTP de registro: %v", err)
	}
	user, token, err := svc.VerifyRegister(ctx, RegisterVerifyInput{
		FullName:       "Usuario OTP",
		Email:          email,
		Code:           "123456",
		TurnstileToken: "token",
	}, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyRegister() error = %v", err)
	}
	if user.Email != email || !user.EmailVerified || token == "" {
		t.Fatalf("registro OTP inesperado: user=%+v tokenVacío=%v", user, token == "")
	}
	assertPersistentSessionRow(t, pool, token)
	var provider, subject, origin string
	if err := pool.QueryRow(ctx,
		`SELECT provider, provider_subject, link_origin FROM user_identities WHERE user_id = $1::uuid`, user.ID,
	).Scan(&provider, &subject, &origin); err != nil {
		t.Fatalf("leer identidad OTP: %v", err)
	}
	if provider != ProviderEmailOTP || subject != email || origin != LinkOriginOTPSignup {
		t.Errorf("identidad OTP inesperada: provider=%q subject=%q origin=%q", provider, subject, origin)
	}
	principal, err := svc.ResolveSession(ctx, token)
	if err != nil {
		t.Fatalf("ResolveSession() tras registro error = %v", err)
	}
	if err := svc.RevokeSession(ctx, principal.SessionID); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}
	if _, err := svc.ResolveSession(ctx, token); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("ResolveSession() tras logout error = %v, want ErrInvalidSession", err)
	}

	if _, err := repo.CreateOTP(ctx, email, security.HashOTP(cfg.OTPSecret, "654321"), PurposeLogin, time.Now().Add(cfg.OTPExpiry)); err != nil {
		t.Fatalf("crear OTP de login: %v", err)
	}
	loginUser, loginToken, err := svc.VerifyLogin(ctx, LoginVerifyInput{
		Email:          email,
		Code:           "654321",
		TurnstileToken: "token",
	}, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyLogin() error = %v", err)
	}
	if loginUser.ID != user.ID || loginToken == "" {
		t.Fatalf("login OTP inesperado: user=%+v tokenVacío=%v", loginUser, loginToken == "")
	}
	assertPersistentSessionRow(t, pool, loginToken)
}

func TestGoogleCallbackIntegrationCreatesLocalSession(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	cfg := integrationConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	usersSvc := users.NewService(users.NewRepository(pool))
	authRepo := NewRepository(pool)
	svc := NewService(authRepo, usersSvc, nil, nil, cfg, logger)

	t.Run("callback exitoso crea usuario, sesion local y cookie persistente", func(t *testing.T) {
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
		before := time.Now().UTC()
		handler.GoogleCallback(rec, req)

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (%s)", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "http://localhost:3000/continue" {
			t.Errorf("Location = %q, want http://localhost:3000/continue (sin open redirect)", got)
		}
		cookies := rec.Result().Cookies()
		sessionCookie := findCookie(cookies, "auth_session")
		if sessionCookie == nil || sessionCookie.Value == "" {
			t.Fatalf("no se emitió auth_session: %v", cookies)
		}
		if !sessionCookie.HttpOnly || sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" || sessionCookie.Domain != "" {
			t.Errorf("atributos de auth_session incorrectos: %+v", sessionCookie)
		}
		if sessionCookie.MaxAge != 2592000 {
			t.Errorf("MaxAge de auth_session = %d, want 2592000", sessionCookie.MaxAge)
		}
		wantExpires := before.Add(persistentSessionTTL)
		if sessionCookie.Expires.Before(wantExpires.Add(-5*time.Second)) || sessionCookie.Expires.After(wantExpires.Add(5*time.Second)) {
			t.Errorf("Expires de auth_session = %v, want ~%v", sessionCookie.Expires, wantExpires)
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
		var providerName, providerSubject, origin string
		if err := pool.QueryRow(ctx,
			`SELECT provider, provider_subject, link_origin FROM user_identities WHERE user_id = $1::uuid`, userID,
		).Scan(&providerName, &providerSubject, &origin); err != nil {
			t.Fatalf("identidad Google no creada: %v", err)
		}
		if providerName != ProviderGoogle || providerSubject != subject || origin != LinkOriginGoogleSignup {
			t.Errorf("identidad inesperada: provider=%q subject=%q origin=%q", providerName, providerSubject, origin)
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
		if sessionUserID != userID || !rememberMe {
			t.Errorf("sesión inesperada: user=%s remember=%v", sessionUserID, rememberMe)
		}
		if ttl < persistentSessionTTL-5*time.Minute || ttl > persistentSessionTTL+5*time.Minute {
			t.Errorf("TTL de sesión = %v, want ~%v", ttl, persistentSessionTTL)
		}

		principal, err := svc.ResolveSession(ctx, sessionCookie.Value)
		if err != nil {
			t.Fatalf("ResolveSession() error = %v", err)
		}
		if principal.UserID != userID || principal.Email != email {
			t.Errorf("principal inesperado: %+v", principal)
		}

		if err := svc.RevokeSession(ctx, principal.SessionID); err != nil {
			t.Fatalf("RevokeSession() error = %v", err)
		}
		if _, err := svc.ResolveSession(ctx, sessionCookie.Value); !errors.Is(err, ErrInvalidSession) {
			t.Errorf("tras logout ResolveSession() error = %v, want ErrInvalidSession", err)
		}
	})

	t.Run("identidad legacy heredada se rechaza y no autentica", func(t *testing.T) {
		email := uniqueGoogleEmail("callback-legacy")
		cleanupUserByEmail(t, pool, email)
		var localID string
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (email, full_name, email_verified) VALUES ($1, 'Cuenta Existente', TRUE) RETURNING id::text`, email,
		).Scan(&localID); err != nil {
			t.Fatalf("insertar usuario local: %v", err)
		}
		subject := "sub-callback-legacy-" + email
		if _, err := pool.Exec(ctx,
			`INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
			 VALUES ($1::uuid, 'google', $2, $3, $4)`,
			localID, subject, email, LinkOriginLegacyAutoLink,
		); err != nil {
			t.Fatalf("insertar identidad legacy: %v", err)
		}
		provider := &fakeGoogleProvider{identity: GoogleIdentity{Subject: subject, Email: email, EmailVerified: true, Name: "Google"}}
		handler := NewHandler(svc, cfg, provider)
		rec := httptest.NewRecorder()
		handler.GoogleCallback(rec, validGoogleCallbackRequest("state-legacy", "nonce-legacy", "verifier-legacy"))

		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "http://localhost:3000/login?error=google_oauth_failed" {
			t.Errorf("Location = %q, want google_oauth_failed", got)
		}
		if hasSessionCookie(rec) {
			t.Error("una identidad legacy no debe emitir auth_session")
		}
		assertTempCookiesCleared(t, rec)
		var sessionsCount, usersCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE user_id = $1::uuid`, localID).Scan(&sessionsCount)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		if sessionsCount != 0 || usersCount != 1 {
			t.Errorf("una identidad legacy no debe crear sesión ni cuenta: sessions=%d users=%d", sessionsCount, usersCount)
		}
		var identityCount int
		var origin string
		_ = pool.QueryRow(ctx, `SELECT count(*), min(link_origin) FROM user_identities WHERE user_id = $1::uuid`, localID).Scan(&identityCount, &origin)
		if identityCount != 1 || origin != LinkOriginLegacyAutoLink {
			t.Errorf("la identidad legacy no debe alterarse: count=%d origin=%q", identityCount, origin)
		}
	})
}
