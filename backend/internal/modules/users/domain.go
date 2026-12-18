package users

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound    = errors.New("user not found")
	ErrEmailExists = errors.New("otp identity already exists")
)

var emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

type User struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	FullName      string    `json:"full_name"`
	EmailVerified bool      `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"-"`
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func NormalizeFullName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

func IsValidEmail(email string) bool {
	return len(email) <= 255 && emailPattern.MatchString(email)
}

func IsValidFullName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 2 && n <= 120
}
