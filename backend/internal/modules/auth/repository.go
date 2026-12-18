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

const userColumns = `u.id::text, u.email, u.full_name, u.email_verified, u.created_at, u.updated_at`

func scanUser(row pgx.Row) (users.User, error) {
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

// FindUserByIdentity resuelve una cuenta exclusivamente por (provider, provider_subject).
func (r *Repository) FindUserByIdentity(ctx context.Context, provider, subject string) (users.User, error) {
	user, err := scanUser(r.db.QueryRow(ctx,
		`SELECT `+userColumns+`
		 FROM user_identities i
		 JOIN users u ON u.id = i.user_id
		 WHERE i.provider = $1 AND i.provider_subject = $2`,
		provider, subject,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return users.User{}, users.ErrNotFound
	}
	if err != nil {
		return users.User{}, err
	}
	return user, nil
}

// IdentityExists comprueba si ya existe una identidad del proveedor indicado.
func (r *Repository) IdentityExists(ctx context.Context, provider, subject string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM user_identities WHERE provider = $1 AND provider_subject = $2
		)`, provider, subject,
	).Scan(&exists)
	return exists, err
}

// CreateOTPUser crea atómicamente el usuario y su identidad email_otp.
func (r *Repository) CreateOTPUser(ctx context.Context, email, fullName string) (users.User, error) {
	email = users.NormalizeEmail(email)
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return users.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	user, err := scanUser(tx.QueryRow(ctx,
		`INSERT INTO users (email, full_name, email_verified)
		 VALUES ($1, $2, TRUE)
		 RETURNING id::text, email, full_name, email_verified, created_at, updated_at`,
		email, fullName,
	))
	if err != nil {
		return users.User{}, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
		 VALUES ($1::uuid, $2, $3, $4, $5)`,
		user.ID, ProviderEmailOTP, email, email, LinkOriginOTPSignup,
	); err != nil {
		if isUniqueViolation(err) {
			return users.User{}, users.ErrEmailExists
		}
		return users.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return users.User{}, err
	}
	return user, nil
}

// ResolveGoogleUser resuelve una cuenta exclusivamente por (google, sub).
// Si la identidad no existe, crea una cuenta nueva y su identidad google_signup en
// la misma transacción, aunque ya existan otras cuentas con el mismo email. Nunca
// consulta ni vincula cuentas por correo. Reintenta ante conflictos de unicidad.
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

	// 1. Identidad Google existente: se resuelve por subject, nunca por email.
	var origin string
	err = tx.QueryRow(ctx,
		`SELECT link_origin FROM user_identities WHERE provider = $1 AND provider_subject = $2`,
		ProviderGoogle, subject,
	).Scan(&origin)
	switch {
	case err == nil:
		if origin != LinkOriginGoogleSignup {
			return users.User{}, ErrGoogleInvalidIdentity
		}
		user, err := scanUser(tx.QueryRow(ctx,
			`SELECT `+userColumns+`
			 FROM user_identities i
			 JOIN users u ON u.id = i.user_id
			 WHERE i.provider = $1 AND i.provider_subject = $2`,
			ProviderGoogle, subject,
		))
		if err != nil {
			return users.User{}, err
		}
		return user, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return users.User{}, err
	}

	// 2. No existe identidad para este subject: crear usuario + identidad Google
	// aunque ya exista una o varias cuentas con el mismo correo.
	user, err := scanUser(tx.QueryRow(ctx,
		`INSERT INTO users (email, full_name, email_verified)
		 VALUES ($1, $2, TRUE)
		 RETURNING id::text, email, full_name, email_verified, created_at, updated_at`,
		email, fullName,
	))
	if err != nil {
		return users.User{}, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
		 VALUES ($1::uuid, $2, $3, $4, $5)`,
		user.ID, ProviderGoogle, subject, email, LinkOriginGoogleSignup,
	); err != nil {
		if isUniqueViolation(err) {
			// La transacción se revierte (incluido el usuario temporal) y se reintenta
			// leyendo la identidad ganadora para devolver siempre el mismo users.id.
			return users.User{}, errGoogleLinkConflict
		}
		return users.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return users.User{}, err
	}
	return user, nil
}
