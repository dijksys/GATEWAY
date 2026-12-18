package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gateway/internal/modules/users"
	"gateway/internal/shared/mailer"
	"gateway/internal/shared/security"
)

type capturedEmailSender struct {
	mu   sync.Mutex
	msgs []mailer.OTPMessage
}

func (s *capturedEmailSender) SendOTP(_ context.Context, msg mailer.OTPMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, msg)
	return nil
}

func (s *capturedEmailSender) lastCode(email, purpose string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.msgs) - 1; i >= 0; i-- {
		if s.msgs[i].To == email && s.msgs[i].Purpose == purpose {
			return s.msgs[i].Code, true
		}
	}
	return "", false
}

func (s *capturedEmailSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.msgs)
}

func newIdentityTestService(t *testing.T, pool *pgxpool.Pool, sender mailer.EmailSender) (*Repository, *Service, *users.Service) {
	t.Helper()
	cfg := integrationConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	usersSvc := users.NewService(users.NewRepository(pool))
	repo := NewRepository(pool)
	svc := NewService(repo, usersSvc, sender, security.BypassTurnstileVerifier{}, cfg, logger)
	return repo, svc, usersSvc
}

func TestOTPAndGoogleAccountsIndependentSameEmail(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	sender := &capturedEmailSender{}
	_, svc, _ := newIdentityTestService(t, pool, sender)
	cfg := integrationConfig()

	email := uniqueGoogleEmail("compartido")
	cleanupUserByEmail(t, pool, email)

	// 1. Registro OTP: crea Cuenta A + identidad email_otp.
	if err := svc.RequestRegisterOTP(ctx, RegisterRequestOTPInput{
		FullName: "Cuenta OTP", Email: email, TurnstileToken: "token",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("RequestRegisterOTP() error = %v", err)
	}
	registerCode, ok := sender.lastCode(email, PurposeRegister)
	if !ok || len(registerCode) != 6 {
		t.Fatalf("no se capturó código OTP de registro: %q ok=%v", registerCode, ok)
	}
	userA, tokenA, err := svc.VerifyRegister(ctx, RegisterVerifyInput{
		FullName: "Cuenta OTP", Email: email, Code: registerCode, TurnstileToken: "token",
	}, "agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyRegister() error = %v", err)
	}
	if userA.FullName != "Cuenta OTP" || userA.Email != email {
		t.Fatalf("Cuenta A inesperada: %+v", userA)
	}

	// 2. Google con el mismo correo crea Cuenta B distinta; no rechaza ni vincula.
	googleSubject := "sub-compartido-" + email
	provider := &fakeGoogleProvider{identity: GoogleIdentity{
		Subject: googleSubject, Email: email, EmailVerified: true, Name: "Cuenta Google",
	}}
	handler := NewHandler(svc, cfg, provider)
	rec := httptest.NewRecorder()
	handler.GoogleCallback(rec, validGoogleCallbackRequest("state-shared", "nonce-shared", "verifier-shared"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("callback Google status = %d, want 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "http://localhost:3000/continue" {
		t.Fatalf("callback Google Location = %q", got)
	}
	sessionB := findCookie(rec.Result().Cookies(), "auth_session")
	if sessionB == nil || sessionB.Value == "" {
		t.Fatalf("callback Google no emitió auth_session: %v", rec.Result().Cookies())
	}
	tokenB := sessionB.Value
	principalA, err := svc.ResolveSession(ctx, tokenA)
	if err != nil {
		t.Fatalf("ResolveSession(A) error = %v", err)
	}
	principalB, err := svc.ResolveSession(ctx, tokenB)
	if err != nil {
		t.Fatalf("ResolveSession(B) error = %v", err)
	}
	userB, err := svc.Me(ctx, principalB.UserID)
	if err != nil {
		t.Fatalf("Me(B) error = %v", err)
	}
	if principalA.UserID != userA.ID || principalB.UserID == principalA.UserID {
		t.Fatalf("cuentas compartidas: A=%s B=%s", principalA.UserID, principalB.UserID)
	}
	if userB.Email != email || userB.FullName != "Cuenta Google" || !userB.EmailVerified {
		t.Errorf("Cuenta B inesperada: %+v", userB)
	}

	// Dos filas en users con el mismo correo e IDs distintos; dos identidades distintas.
	var userCount, identityCount, distinctIdentityUsers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&userCount); err != nil {
		t.Fatalf("contar users: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*), count(DISTINCT i.user_id)
		 FROM user_identities i JOIN users u ON u.id = i.user_id WHERE u.email = $1`, email,
	).Scan(&identityCount, &distinctIdentityUsers); err != nil {
		t.Fatalf("contar identidades: %v", err)
	}
	if userCount != 2 || identityCount != 2 || distinctIdentityUsers != 2 {
		t.Errorf("estado de cuentas inesperado: users=%d identities=%d distinct=%d", userCount, identityCount, distinctIdentityUsers)
	}
	var otpUserID, otpSubject, otpOrigin, googleUserID, googleSub, googleOrigin string
	if err := pool.QueryRow(ctx,
		`SELECT user_id::text, provider_subject, link_origin FROM user_identities WHERE provider = $1 AND provider_subject = $2`,
		ProviderEmailOTP, email,
	).Scan(&otpUserID, &otpSubject, &otpOrigin); err != nil {
		t.Fatalf("identidad email_otp no encontrada: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT user_id::text, provider_subject, link_origin FROM user_identities WHERE provider = $1 AND provider_subject = $2`,
		ProviderGoogle, googleSubject,
	).Scan(&googleUserID, &googleSub, &googleOrigin); err != nil {
		t.Fatalf("identidad google no encontrada: %v", err)
	}
	if otpUserID != userA.ID || otpSubject != email || otpOrigin != LinkOriginOTPSignup {
		t.Errorf("identidad email_otp inesperada: user=%s subject=%s origin=%s", otpUserID, otpSubject, otpOrigin)
	}
	if googleUserID != userB.ID || googleSub != googleSubject || googleOrigin != LinkOriginGoogleSignup {
		t.Errorf("identidad google inesperada: user=%s subject=%s origin=%s", googleUserID, googleSub, googleOrigin)
	}

	// 3. Logout de A no revoca la sesión de B; OTP posterior vuelve a A.
	if err := svc.RevokeSession(ctx, principalA.SessionID); err != nil {
		t.Fatalf("RevokeSession(A) error = %v", err)
	}
	if _, err := svc.ResolveSession(ctx, tokenA); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("sesión A tras logout error = %v, want ErrInvalidSession", err)
	}
	if principalBAgain, err := svc.ResolveSession(ctx, tokenB); err != nil || principalBAgain.UserID != userB.ID {
		t.Errorf("logout de A revocó sesión B: principal=%+v err=%v", principalBAgain, err)
	}

	if err := svc.RequestLoginOTP(ctx, LoginRequestOTPInput{Email: email, TurnstileToken: "token"}, "127.0.0.1"); err != nil {
		t.Fatalf("RequestLoginOTP(A) error = %v", err)
	}
	loginCode, ok := sender.lastCode(email, PurposeLogin)
	if !ok || len(loginCode) != 6 {
		t.Fatalf("no se capturó código OTP de login: %q ok=%v", loginCode, ok)
	}
	loginA, tokenA2, err := svc.VerifyLogin(ctx, LoginVerifyInput{
		Email: email, Code: loginCode, TurnstileToken: "token",
	}, "agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyLogin(A) error = %v", err)
	}
	if loginA.ID != userA.ID || loginA.FullName != "Cuenta OTP" {
		t.Fatalf("OTP resolvió una cuenta incorrecta: %+v", loginA)
	}
	principalA2, err := svc.ResolveSession(ctx, tokenA2)
	if err != nil || principalA2.UserID != userA.ID {
		t.Fatalf("sesión A2 inesperada: principal=%+v err=%v", principalA2, err)
	}

	// Logout de B no revoca la nueva sesión de A.
	if err := svc.RevokeSession(ctx, principalB.SessionID); err != nil {
		t.Fatalf("RevokeSession(B) error = %v", err)
	}
	if _, err := svc.ResolveSession(ctx, tokenB); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("sesión B tras logout error = %v, want ErrInvalidSession", err)
	}
	if principal, err := svc.ResolveSession(ctx, tokenA2); err != nil || principal.UserID != userA.ID {
		t.Errorf("logout de B revocó sesión A: principal=%+v err=%v", principal, err)
	}

	// 4. Repetir Google con el mismo sub devuelve B sin duplicar ni sobrescribir.
	againB, tokenB2, err := svc.LoginWithGoogle(ctx, GoogleIdentity{
		Subject: googleSubject, Email: email, EmailVerified: true, Name: "Otro Nombre",
	}, "agent")
	if err != nil {
		t.Fatalf("segundo LoginWithGoogle() error = %v", err)
	}
	if againB.ID != userB.ID || againB.FullName != "Cuenta Google" || againB.Email != email {
		t.Errorf("Google alteró o duplicó la cuenta B: %+v", againB)
	}
	if principal, err := svc.ResolveSession(ctx, tokenB2); err != nil || principal.UserID != userB.ID {
		t.Errorf("sesión B2 inesperada: principal=%+v err=%v", principal, err)
	}
	if err := svc.RevokeSession(ctx, sessionIDFromToken(t, svc, tokenB2)); err != nil {
		t.Fatalf("limpiar sesión B2: %v", err)
	}

	// 5. Segundo registro OTP con la misma identidad email_otp se rechaza como conflicto controlado.
	beforeMessages := sender.count()
	err = svc.RequestRegisterOTP(ctx, RegisterRequestOTPInput{
		FullName: "Otro Nombre", Email: email, TurnstileToken: "token",
	}, "127.0.0.1")
	if !errors.Is(err, users.ErrEmailExists) {
		t.Fatalf("segundo RequestRegisterOTP() error = %v, want users.ErrEmailExists", err)
	}
	if sender.count() != beforeMessages {
		t.Errorf("no debe enviarse OTP a una identidad email_otp duplicada")
	}

	// 6. Cuenta solo Google: OTP login no la resuelve; sí permite registrar una cuenta OTP distinta.
	googleOnlyEmail := uniqueGoogleEmail("solo-google")
	cleanupUserByEmail(t, pool, googleOnlyEmail)
	googleOnlySubject := "sub-solo-google-" + googleOnlyEmail
	googleOnlyUser, tokenC, err := svc.LoginWithGoogle(ctx, GoogleIdentity{
		Subject: googleOnlySubject, Email: googleOnlyEmail, EmailVerified: true, Name: "Solo Google",
	}, "agent")
	if err != nil {
		t.Fatalf("LoginWithGoogle(solo google) error = %v", err)
	}
	if err := svc.RevokeSession(ctx, sessionIDFromToken(t, svc, tokenC)); err != nil {
		t.Fatalf("limpiar sesión C: %v", err)
	}
	if err := svc.RequestLoginOTP(ctx, LoginRequestOTPInput{Email: googleOnlyEmail, TurnstileToken: "token"}, "127.0.0.1"); !errors.Is(err, users.ErrNotFound) {
		t.Fatalf("RequestLoginOTP(cuenta solo Google) error = %v, want users.ErrNotFound", err)
	}
	if err := svc.RequestRegisterOTP(ctx, RegisterRequestOTPInput{
		FullName: "Cuenta OTP Nueva", Email: googleOnlyEmail, TurnstileToken: "token",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("RequestRegisterOTP(correo solo Google) error = %v", err)
	}
	codeD, ok := sender.lastCode(googleOnlyEmail, PurposeRegister)
	if !ok || len(codeD) != 6 {
		t.Fatalf("no se capturó OTP de registro D")
	}
	userD, tokenD, err := svc.VerifyRegister(ctx, RegisterVerifyInput{
		FullName: "Cuenta OTP Nueva", Email: googleOnlyEmail, Code: codeD, TurnstileToken: "token",
	}, "agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyRegister(D) error = %v", err)
	}
	if userD.ID == googleOnlyUser.ID || userD.FullName != "Cuenta OTP Nueva" || userD.Email != googleOnlyEmail {
		t.Fatalf("cuenta OTP D inesperada: %+v (Google=%s)", userD, googleOnlyUser.ID)
	}
	if err := svc.RevokeSession(ctx, sessionIDFromToken(t, svc, tokenD)); err != nil {
		t.Fatalf("limpiar sesión D: %v", err)
	}
	if againC, _, err := svc.LoginWithGoogle(ctx, GoogleIdentity{
		Subject: googleOnlySubject, Email: googleOnlyEmail, EmailVerified: true, Name: "Otro",
	}, "agent"); err != nil || againC.ID != googleOnlyUser.ID {
		t.Errorf("Google no volvió a la cuenta C: user=%+v err=%v", againC, err)
	}
	if err := svc.RequestLoginOTP(ctx, LoginRequestOTPInput{Email: googleOnlyEmail, TurnstileToken: "token"}, "127.0.0.1"); err != nil {
		t.Fatalf("RequestLoginOTP(D) error = %v", err)
	}
	codeD2, _ := sender.lastCode(googleOnlyEmail, PurposeLogin)
	loginD, tokenD2, err := svc.VerifyLogin(ctx, LoginVerifyInput{
		Email: googleOnlyEmail, Code: codeD2, TurnstileToken: "token",
	}, "agent", "127.0.0.1")
	if err != nil || loginD.ID != userD.ID || loginD.FullName != "Cuenta OTP Nueva" {
		t.Fatalf("OTP no volvió a la cuenta D: user=%+v err=%v", loginD, err)
	}
	if err := svc.RevokeSession(ctx, sessionIDFromToken(t, svc, tokenD2)); err != nil {
		t.Fatalf("limpiar sesión D2: %v", err)
	}

	var finalUsers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, googleOnlyEmail).Scan(&finalUsers); err != nil {
		t.Fatalf("contar users finales: %v", err)
	}
	if finalUsers != 2 {
		t.Errorf("deben existir exactamente 2 cuentas para %s, hay %d", googleOnlyEmail, finalUsers)
	}
}

func sessionIDFromToken(t *testing.T, svc *Service, token string) string {
	t.Helper()
	p, err := svc.ResolveSession(context.Background(), token)
	if err != nil {
		t.Fatalf("ResolveSession() error = %v", err)
	}
	return p.SessionID
}

func assertPersistentSessionCookie(t *testing.T, cookie *http.Cookie) {
	t.Helper()
	if cookie == nil || cookie.Value == "" {
		t.Fatalf("no se emitió auth_session")
	}
	if cookie.MaxAge != 2592000 {
		t.Errorf("MaxAge de auth_session = %d, want 2592000", cookie.MaxAge)
	}
	wantExpires := time.Now().UTC().Add(persistentSessionTTL)
	if cookie.Expires.Before(wantExpires.Add(-10*time.Second)) || cookie.Expires.After(wantExpires.Add(10*time.Second)) {
		t.Errorf("Expires de auth_session = %v, want ~%v", cookie.Expires, wantExpires)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("atributos de auth_session incorrectos: %+v", cookie)
	}
}

func assertPersistentSessionRow(t *testing.T, pool *pgxpool.Pool, rawToken string) {
	t.Helper()
	var rememberMe bool
	var ttl time.Duration
	if err := pool.QueryRow(context.Background(),
		`SELECT remember_me, expires_at - created_at FROM sessions WHERE token_hash = $1`,
		security.HashToken(rawToken),
	).Scan(&rememberMe, &ttl); err != nil {
		t.Fatalf("leer sesión persistente: %v", err)
	}
	if !rememberMe {
		t.Error("sessions.remember_me debe ser true")
	}
	if ttl < persistentSessionTTL-5*time.Minute || ttl > persistentSessionTTL+5*time.Minute {
		t.Errorf("TTL de sesión = %v, want ~%v", ttl, persistentSessionTTL)
	}
}

func postJSON(t *testing.T, handler http.HandlerFunc, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestOTPHandlerFlowAndDuplicateConflict(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	sender := &capturedEmailSender{}
	repo, svc, _ := newIdentityTestService(t, pool, sender)
	cfg := integrationConfig()
	handler := NewHandler(svc, cfg, nil)

	email := uniqueGoogleEmail("handler-otp")
	cleanupUserByEmail(t, pool, email)
	googleUser, err := repo.ResolveGoogleUser(ctx, "sub-handler-"+email, email, "Solo Google")
	if err != nil {
		t.Fatalf("crear cuenta Google: %v", err)
	}

	// Login OTP sobre una cuenta solo Google: 404 controlado, sin emitir OTP.
	rec := postJSON(t, handler.RequestLoginOTP, "/api/v1/auth/login/request-otp", map[string]any{
		"email": email, "turnstile_token": "token",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("RequestLoginOTP(solo Google) status = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decodificar error: %v", err)
	}
	if errBody.Error.Code != "user_not_found" || !bytes.Contains([]byte(errBody.Error.Message), []byte("acceso mediante código")) {
		t.Errorf("error de login OTP inesperado: %+v", errBody.Error)
	}
	if sender.count() != 0 {
		t.Errorf("no debe enviarse OTP a una cuenta solo Google")
	}

	// Registro OTP con el mismo correo: permitido y crea una cuenta distinta.
	rec = postJSON(t, handler.RequestRegisterOTP, "/api/v1/auth/register/request-otp", map[string]any{
		"full_name": "Cuenta OTP Handler", "email": email, "turnstile_token": "token",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("RequestRegisterOTP status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	code, ok := sender.lastCode(email, PurposeRegister)
	if !ok {
		t.Fatalf("no se capturó OTP de registro")
	}
	rec = postJSON(t, handler.VerifyRegisterOTP, "/api/v1/auth/register/verify-otp", map[string]any{
		"full_name": "Cuenta OTP Handler", "email": email, "code": code, "remember_me": false, "turnstile_token": "token",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("VerifyRegisterOTP status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var okBody struct {
		Data struct {
			User users.User `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &okBody); err != nil {
		t.Fatalf("decodificar respuesta: %v", err)
	}
	otpUser := okBody.Data.User
	if otpUser.ID == googleUser.ID || otpUser.Email != email || otpUser.FullName != "Cuenta OTP Handler" {
		t.Errorf("usuario OTP del handler inesperado: %+v", otpUser)
	}
	sessionCookie := findCookie(rec.Result().Cookies(), "auth_session")
	assertPersistentSessionCookie(t, sessionCookie)
	assertPersistentSessionRow(t, pool, sessionCookie.Value)
	if p, err := svc.ResolveSession(ctx, sessionCookie.Value); err != nil || p.UserID != otpUser.ID {
		t.Errorf("sesión de registro no apunta al usuario OTP: principal=%+v err=%v", p, err)
	}

	// Segundo registro OTP con la misma identidad: 409 con mensaje de cuenta de código.
	before := sender.count()
	rec = postJSON(t, handler.RequestRegisterOTP, "/api/v1/auth/register/request-otp", map[string]any{
		"full_name": "Repetido", "email": email, "turnstile_token": "token",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("segundo registro OTP status = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	errBody = struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decodificar error duplicado: %v", err)
	}
	if errBody.Error.Code != "email_exists" || !bytes.Contains([]byte(errBody.Error.Message), []byte("acceso mediante código")) {
		t.Errorf("error de duplicado OTP inesperado: %+v", errBody.Error)
	}
	if sender.count() != before {
		t.Errorf("no debe enviarse OTP en registro duplicado")
	}

	// Login OTP posterior: vuelve exclusivamente al usuario OTP.
	rec = postJSON(t, handler.RequestLoginOTP, "/api/v1/auth/login/request-otp", map[string]any{
		"email": email, "turnstile_token": "token",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("RequestLoginOTP status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	loginCode, ok := sender.lastCode(email, PurposeLogin)
	if !ok {
		t.Fatalf("no se capturó OTP de login")
	}
	rec = postJSON(t, handler.VerifyLoginOTP, "/api/v1/auth/login/verify-otp", map[string]any{
		"email": email, "code": loginCode, "remember_me": false, "turnstile_token": "token",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("VerifyLoginOTP status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	okBody = struct {
		Data struct {
			User users.User `json:"user"`
		} `json:"data"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &okBody); err != nil {
		t.Fatalf("decodificar login: %v", err)
	}
	if okBody.Data.User.ID != otpUser.ID {
		t.Errorf("login OTP devolvió usuario %s, want %s", okBody.Data.User.ID, otpUser.ID)
	}
	loginCookie := findCookie(rec.Result().Cookies(), "auth_session")
	assertPersistentSessionCookie(t, loginCookie)
	assertPersistentSessionRow(t, pool, loginCookie.Value)
}

func TestExpiredSessionRejected(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	sender := &capturedEmailSender{}
	repo, svc, _ := newIdentityTestService(t, pool, sender)
	email := uniqueGoogleEmail("session-expired")
	cleanupUserByEmail(t, pool, email)
	user, err := repo.CreateOTPUser(ctx, email, "Sesión Expirada")
	if err != nil {
		t.Fatalf("CreateOTPUser() error = %v", err)
	}
	rawToken := "token-expirado-" + email
	if _, err := repo.CreateSession(ctx, user.ID, security.HashToken(rawToken), "agent", time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatalf("CreateSession() expirada error = %v", err)
	}
	if _, err := svc.ResolveSession(ctx, rawToken); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("ResolveSession() con expires_at vencido error = %v, want ErrInvalidSession", err)
	}
}

func TestIdentitySchemaConstraints(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()

	var emailUniqueConstraints, emailUniqueIndexes, emailIndex, providerSubjectUnique, userIdUnique, oldProviderUserUnique int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conrelid = 'users'::regclass AND contype = 'u'`,
	).Scan(&emailUniqueConstraints); err != nil {
		t.Fatalf("consultar constraints de users: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_index i
		 JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		 WHERE i.indrelid = 'users'::regclass AND i.indisunique AND a.attname = 'email'`,
	).Scan(&emailUniqueIndexes); err != nil {
		t.Fatalf("consultar índices únicos de users.email: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes WHERE tablename = 'users' AND indexname = 'idx_users_email'`,
	).Scan(&emailIndex); err != nil {
		t.Fatalf("consultar idx_users_email: %v", err)
	}
	_ = pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conrelid = 'user_identities'::regclass AND conname = 'user_identities_provider_subject_key' AND contype = 'u'`,
	).Scan(&providerSubjectUnique)
	_ = pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conrelid = 'user_identities'::regclass AND conname = 'user_identities_user_id_key' AND contype = 'u'`,
	).Scan(&userIdUnique)
	_ = pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conrelid = 'user_identities'::regclass AND conname = 'user_identities_provider_user_key'`,
	).Scan(&oldProviderUserUnique)

	if emailUniqueConstraints != 0 || emailUniqueIndexes != 0 {
		t.Errorf("users.email no debe tener restricción/índice único: constraints=%d indexes=%d", emailUniqueConstraints, emailUniqueIndexes)
	}
	if emailIndex != 1 {
		t.Errorf("idx_users_email debe existir una vez, existe %d", emailIndex)
	}
	if providerSubjectUnique != 1 || userIdUnique != 1 || oldProviderUserUnique != 0 {
		t.Errorf("constraints de user_identities inesperadas: provider_subject=%d user_id=%d old_provider_user=%d",
			providerSubjectUnique, userIdUnique, oldProviderUserUnique)
	}
}

func TestOTPIdentityConcurrencyAndCrossProviderRace(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	repo := NewRepository(pool)

	t.Run("dos registros OTP concurrentes solo crean una identidad", func(t *testing.T) {
		email := uniqueGoogleEmail("otp-concurrente")
		cleanupUserByEmail(t, pool, email)

		errs := make([]error, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, errs[i] = repo.CreateOTPUser(ctx, email, "Cuenta OTP")
			}(i)
		}
		close(start)
		wg.Wait()

		successes, conflicts := 0, 0
		for i := 0; i < 2; i++ {
			switch {
			case errs[i] == nil:
				successes++
			case errors.Is(errs[i], users.ErrEmailExists):
				conflicts++
			default:
				t.Fatalf("goroutine %d error inesperado = %v", i, errs[i])
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("resultado concurrente = %d éxitos y %d conflictos, want 1 y 1", successes, conflicts)
		}
		var usersCount, identitiesCount, orphans int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx,
			`SELECT count(*) FROM user_identities WHERE provider = $1 AND provider_subject = $2`,
			ProviderEmailOTP, email,
		).Scan(&identitiesCount)
		_ = pool.QueryRow(ctx,
			`SELECT count(*) FROM users u WHERE u.email = $1 AND NOT EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id)`, email,
		).Scan(&orphans)
		if usersCount != 1 || identitiesCount != 1 || orphans != 0 {
			t.Errorf("estado OTP concurrente inesperado: users=%d identities=%d orphans=%d", usersCount, identitiesCount, orphans)
		}
	})

	t.Run("registro OTP y Google concurrentes con el mismo correo crean dos cuentas", func(t *testing.T) {
		email := uniqueGoogleEmail("cruce-concurrente")
		cleanupUserByEmail(t, pool, email)
		subject := "sub-cruce-concurrente-" + email

		var otpUser, googleUser users.User
		var otpErr, googleErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			otpUser, otpErr = repo.CreateOTPUser(ctx, email, "Cuenta OTP")
		}()
		go func() {
			defer wg.Done()
			<-start
			googleUser, googleErr = repo.ResolveGoogleUser(ctx, subject, email, "Cuenta Google")
		}()
		close(start)
		wg.Wait()
		if otpErr != nil || googleErr != nil {
			t.Fatalf("errores concurrentes: otp=%v google=%v", otpErr, googleErr)
		}
		if otpUser.ID == googleUser.ID {
			t.Fatalf("ambos métodos compartieron cuenta: %s", otpUser.ID)
		}
		var usersCount, identitiesCount, distinctIdentityUsers int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&usersCount)
		_ = pool.QueryRow(ctx,
			`SELECT count(*), count(DISTINCT i.user_id)
			 FROM user_identities i JOIN users u ON u.id = i.user_id WHERE u.email = $1`, email,
		).Scan(&identitiesCount, &distinctIdentityUsers)
		if usersCount != 2 || identitiesCount != 2 || distinctIdentityUsers != 2 {
			t.Errorf("estado concurrente inesperado: users=%d identities=%d distinct=%d", usersCount, identitiesCount, distinctIdentityUsers)
		}
	})
}
