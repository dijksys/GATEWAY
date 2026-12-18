package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gateway/internal/modules/users"
)

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const otpColumns = `id::text, email, code_hash, purpose, attempts, expires_at, used_at, created_at`
const sessionColumns = `id::text, user_id::text, token_hash, remember_me, user_agent, expires_at, created_at`

func (r *Repository) LatestOTP(ctx context.Context, email, purpose string) (OTPCode, error) {
	var o OTPCode
	err := r.db.QueryRow(ctx,
		`SELECT `+otpColumns+`
		 FROM otp_codes
		 WHERE email = $1 AND purpose = $2
		 ORDER BY created_at DESC
		 LIMIT 1`,
		email, purpose,
	).Scan(&o.ID, &o.Email, &o.CodeHash, &o.Purpose, &o.Attempts, &o.ExpiresAt, &o.UsedAt, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return OTPCode{}, ErrOTPNotFound
	}
	if err != nil {
		return OTPCode{}, err
	}
	return o, nil
}

func (r *Repository) CreateOTP(ctx context.Context, email, codeHash, purpose string, expiresAt time.Time) (OTPCode, error) {
	o := OTPCode{Email: email, CodeHash: codeHash, Purpose: purpose, ExpiresAt: expiresAt}
	err := r.db.QueryRow(ctx,
		`INSERT INTO otp_codes (email, code_hash, purpose, expires_at)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id::text, created_at`,
		email, codeHash, purpose, expiresAt,
	).Scan(&o.ID, &o.CreatedAt)
	return o, err
}

func (r *Repository) InvalidateActiveOTPs(ctx context.Context, email, purpose string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE otp_codes SET used_at = NOW() WHERE email = $1 AND purpose = $2 AND used_at IS NULL`,
		email, purpose,
	)
	return err
}

func (r *Repository) DeleteOTP(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM otp_codes WHERE id = $1::uuid`, id)
	return err
}

func (r *Repository) IncrementAttempts(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE otp_codes SET attempts = attempts + 1 WHERE id = $1::uuid`, id)
	return err
}

// ConsumeOTP marca el OTP como usado de forma atómica: solo una petición gana.
func (r *Repository) ConsumeOTP(ctx context.Context, id string) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE otp_codes SET used_at = NOW() WHERE id = $1::uuid AND used_at IS NULL`, id,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *Repository) CreateSession(ctx context.Context, userID, tokenHash string, rememberMe bool, userAgent string, expiresAt time.Time) (Session, error) {
	s := Session{UserID: userID, TokenHash: tokenHash, RememberMe: rememberMe, ExpiresAt: expiresAt}
	var ua *string
	if userAgent != "" {
		ua = &userAgent
		s.UserAgent = ua
	}
	err := r.db.QueryRow(ctx,
		`INSERT INTO sessions (user_id, token_hash, remember_me, user_agent, expires_at)
		 VALUES ($1::uuid, $2, $3, $4, $5)
		 RETURNING id::text, created_at`,
		userID, tokenHash, rememberMe, ua, expiresAt,
	).Scan(&s.ID, &s.CreatedAt)
	return s, err
}

func (r *Repository) FindSessionByHash(ctx context.Context, tokenHash string) (Session, error) {
	var s Session
	err := r.db.QueryRow(ctx,
		`SELECT `+sessionColumns+`
		 FROM sessions
		 WHERE token_hash = $1 AND expires_at > NOW()`,
		tokenHash,
	).Scan(&s.ID, &s.UserID, &s.TokenHash, &s.RememberMe, &s.UserAgent, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, err
	}
	return s, nil
}

func (r *Repository) DeleteSession(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM sessions WHERE id = $1::uuid`, id)
	return err
}

var errGoogleLinkConflict = errors.New("google identity link conflict")

const (
	googleLinkOriginSignup         = "google_signup"
	googleLinkOriginExplicit       = "explicit"
	googleLinkOriginLegacyAutoLink = "legacy_auto_link"
	googleLinkOriginNeedsReview    = "needs_review"
)

const googleUserColumns = `u.id::text, u.email, u.full_name, u.email_verified, u.created_at, u.updated_at`

func scanGoogleUser(row pgx.Row) (users.User, error) {
	var u users.User
	if err := row.Scan(&u.ID, &u.Email, &u.FullName, &u.EmailVerified, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return users.User{}, err
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ResolveGoogleUser resuelve la cuenta local para una identidad de Google verificada.
// Orden: identidad (provider, sub) con origen permitido -> rechazo si la identidad es
// heredada/ambigua -> rechazo si existe cualquier usuario local con el email -> solo si
// no existe cuenta local, creación atómica de usuario e identidad google_signup.
// Nunca vincula automáticamente una cuenta local por coincidencia de email.
func (r *Repository) ResolveGoogleUser(ctx context.Context, subject, email, fullName string) (users.User, error) {
	const maxAttempts = 4
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		user, err := r.resolveGoogleUserOnce(ctx, subject, email, fullName)
		if err == nil {
			return user, nil
		}
		if errors.Is(err, errGoogleLinkConflict) {
			lastErr = err
			continue
		}
		return users.User{}, err
	}
	return users.User{}, fmt.Errorf("resolve google user after retries: %w", lastErr)
}

func (r *Repository) resolveGoogleUserOnce(ctx context.Context, subject, email, fullName string) (users.User, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return users.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Identidad de Google válida: se usa siempre el subject como identificador.
	user, err := scanGoogleUser(tx.QueryRow(ctx,
		`SELECT `+googleUserColumns+`
		 FROM user_identities i
		 JOIN users u ON u.id = i.user_id
		 WHERE i.provider = $1 AND i.provider_subject = $2
		   AND i.link_origin IN ($3, $4)`,
		googleProviderName, subject, googleLinkOriginSignup, googleLinkOriginExplicit,
	))
	switch {
	case err == nil:
		return user, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return users.User{}, err
	}

	// 2. El subject existe con un origen no autorizado (legacy o ambiguo): no se
	// convierte silenciosamente en válido ni se autentica al usuario.
	var existingOrigin string
	err = tx.QueryRow(ctx,
		`SELECT link_origin FROM user_identities WHERE provider = $1 AND provider_subject = $2`,
		googleProviderName, subject,
	).Scan(&existingOrigin)
	switch {
	case err == nil:
		return users.User{}, ErrGoogleAccountExists
	case !errors.Is(err, pgx.ErrNoRows):
		return users.User{}, err
	}

	// 3. Cualquier cuenta local con el mismo email (verificada o no) bloquea el acceso
	// con Google: no se vincula automáticamente ni se modifica al usuario.
	_, err = scanGoogleUser(tx.QueryRow(ctx,
		`SELECT `+googleUserColumns+` FROM users u WHERE u.email = $1`, email,
	))
	switch {
	case err == nil:
		return users.User{}, ErrGoogleAccountExists
	case !errors.Is(err, pgx.ErrNoRows):
		return users.User{}, err
	}

	// 4. Sin cuenta local: usuario nuevo + identidad google_signup en la misma transacción.
	user, err = scanGoogleUser(tx.QueryRow(ctx,
		`INSERT INTO users (email, full_name, email_verified)
		 VALUES ($1, $2, TRUE)
		 RETURNING id::text, email, full_name, email_verified, created_at, updated_at`,
		email, fullName,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return users.User{}, errGoogleLinkConflict
		}
		return users.User{}, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
		 VALUES ($1::uuid, $2, $3, $4, $5)`,
		user.ID, googleProviderName, subject, email, googleLinkOriginSignup,
	); err != nil {
		if isUniqueViolation(err) {
			return users.User{}, errGoogleLinkConflict
		}
		return users.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return users.User{}, err
	}
	return user, nil
}
