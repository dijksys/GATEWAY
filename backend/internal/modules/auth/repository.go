package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
