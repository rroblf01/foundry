package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v2/internal/crypto"
)

const (
	// Algorithm is the Django-compatible password hasher name.
	Algorithm = "pbkdf2_sha256"

	// DefaultIterations is the work factor used for new hashes.
	DefaultIterations = 260000

	saltLength = 12
	keyLength  = 32
)

// HashPassword hashes password in Django's pbkdf2_sha256$iterations$salt$hash
// format.
func HashPassword(password string) (string, error) {
	return HashPasswordWith(password, DefaultIterations)
}

// HashPasswordWith is HashPassword with an explicit iteration count.
func HashPasswordWith(password string, iterations int) (string, error) {
	if iterations < 1 {
		return "", fmt.Errorf("auth: iterations must be positive")
	}
	salt, err := randomSalt()
	if err != nil {
		return "", err
	}
	key := crypto.PBKDF2Key([]byte(password), []byte(salt), iterations, keyLength, sha256.New)
	return fmt.Sprintf("%s$%d$%s$%s", Algorithm, iterations,
		salt, base64.StdEncoding.EncodeToString(key)), nil
}

// CheckPassword reports whether password matches the encoded hash. It is safe
// to call with malformed hashes, which simply fail.
func CheckPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != Algorithm {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	salt := parts[2]
	expected, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false
	}
	actual := crypto.PBKDF2Key([]byte(password), []byte(salt), iterations, len(expected), sha256.New)
	return crypto.Equal(actual, expected)
}

// IsPasswordHash reports whether the string looks like a Django password hash.
func IsPasswordHash(encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != Algorithm {
		return false
	}
	_, err := strconv.Atoi(parts[1])
	return err == nil
}

func randomSalt() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var raw [saltLength]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, saltLength)
	for i, value := range raw {
		out[i] = alphabet[int(value)%len(alphabet)]
	}
	return string(out), nil
}
