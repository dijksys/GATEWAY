package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

// GenerateOTP devuelve un código de 6 dígitos generado con CSPRNG.
func GenerateOTP() (string, error) {
	limit := big.NewInt(1_000_000)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", fmt.Errorf("generate otp: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// HashOTP calcula SHA-256 (HMAC con el secreto del servidor como pepper) del
// código. El resultado hex ocupa 64 caracteres, igual que code_hash.
func HashOTP(secret, code string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyOTP(secret, code, codeHash string) bool {
	expected, err := hex.DecodeString(codeHash)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.TrimSpace(code)))
	return hmac.Equal(mac.Sum(nil), expected)
}
