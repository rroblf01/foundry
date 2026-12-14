package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/crypto"
)

const (
	// Algorithm is the Django-compatible password hasher name.
	Algorithm = "pbkdf2_sha256"

	// DefaultIterations is the work factor used for new hashes.
	DefaultIterations = 260000

	saltLength = 12
	keyLength  = 32
)

// HashPassword hashes password with DefaultAlgorithm. The built-in default is
// Django's pbkdf2_sha256$iterations$salt$hash format.
func HashPassword(password string) (string, error) {
	switch DefaultAlgorithm {
	case "", Algorithm:
		return HashPasswordWith(password, DefaultIterations)
	default:
		return HashPasswordAlgorithm(password, DefaultAlgorithm)
	}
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
	switch {
	case strings.HasPrefix(encoded, "$argon2id$"):
		return checkArgon2(encoded, password)
	case strings.HasPrefix(encoded, ScryptAlgorithm+"$"):
		return checkScrypt(encoded, password)
	case strings.HasPrefix(encoded, "$2a$"), strings.HasPrefix(encoded, "$2b$"), strings.HasPrefix(encoded, "$2y$"):
		return checkBcrypt(encoded, password)
	}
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
	switch {
	case strings.HasPrefix(encoded, "$argon2id$"):
		return checkArgon2Format(encoded)
	case strings.HasPrefix(encoded, ScryptAlgorithm+"$"):
		parts := strings.Split(encoded, "$")
		if len(parts) != 6 {
			return false
		}
		for i := 1; i <= 3; i++ {
			if _, err := strconv.Atoi(parts[i]); err != nil {
				return false
			}
		}
		return true
	case strings.HasPrefix(encoded, "$2a$"), strings.HasPrefix(encoded, "$2b$"), strings.HasPrefix(encoded, "$2y$"):
		return len(encoded) == 60
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != Algorithm {
		return false
	}
	_, err := strconv.Atoi(parts[1])
	return err == nil
}

func checkArgon2Format(encoded string) bool {
	parts := strings.Split(encoded, "$")
	return len(parts) == 6 && parts[1] == Argon2Algorithm && parts[2] == "v=19" &&
		strings.Contains(parts[3], "m=") && strings.Contains(parts[3], "t=") && strings.Contains(parts[3], "p=")
}

func randomBytes(length int) ([]byte, error) {
	out := make([]byte, length)
	if _, err := rand.Read(out); err != nil {
		return nil, err
	}
	return out, nil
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
