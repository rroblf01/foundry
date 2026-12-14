package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/argon2"
	"github.com/rroblf01/foundry/v3/internal/bcrypt"
	"github.com/rroblf01/foundry/v3/internal/scrypt"
)

const (
	// Argon2Algorithm is the PHC identifier for Argon2id.
	Argon2Algorithm = "argon2id"
	// ScryptAlgorithm is the Django scrypt identifier.
	ScryptAlgorithm = "scrypt"
	// BcryptAlgorithm is the bcrypt identifier.
	BcryptAlgorithm = "bcrypt"

	argon2Time    = 2
	argon2Memory  = 64 * 1024
	argon2Threads = 4

	scryptN = 32768
	scryptR = 8
	scryptP = 1
)

// DefaultAlgorithm is used by HashPassword for new hashes. Set it with
// SetDefaultAlgorithm. Existing hashes are always verified by CheckPassword.
var DefaultAlgorithm = Algorithm

// SetDefaultAlgorithm changes the hasher used by HashPassword.
func SetDefaultAlgorithm(name string) error {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case Algorithm, Argon2Algorithm, ScryptAlgorithm, BcryptAlgorithm:
		DefaultAlgorithm = strings.ToLower(strings.TrimSpace(name))
		return nil
	default:
		return fmt.Errorf("auth: unknown password hasher %q", name)
	}
}

// HashPasswordAlgorithm hashes password with the named algorithm.
func HashPasswordAlgorithm(password, algorithm string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(algorithm)) {
	case "", Algorithm:
		return HashPassword(password)
	case Argon2Algorithm:
		return HashArgon2(password)
	case ScryptAlgorithm:
		return HashScrypt(password)
	case BcryptAlgorithm:
		return HashBcrypt(password)
	default:
		return "", fmt.Errorf("auth: unknown password hasher %q", algorithm)
	}
}

// HashArgon2 hashes with Argon2id using the package defaults.
func HashArgon2(password string) (string, error) {
	return HashArgon2With(password, argon2Time, argon2Memory, argon2Threads)
}

// HashArgon2With hashes with explicit Argon2id parameters.
func HashArgon2With(password string, timeCost, memory, threads uint32) (string, error) {
	if timeCost < 1 || memory < 8 || threads < 1 || threads > 255 {
		return "", errors.New("auth: invalid Argon2 parameters")
	}
	salt, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, timeCost, memory, uint8(threads), 32)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		memory, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// HashScrypt hashes with scrypt using the package defaults.
func HashScrypt(password string) (string, error) {
	return HashScryptWith(password, scryptN, scryptR, scryptP)
}

// HashScryptWith hashes with explicit scrypt parameters.
func HashScryptWith(password string, n, r, p int) (string, error) {
	if n < 2 || r < 1 || p < 1 {
		return "", errors.New("auth: invalid scrypt parameters")
	}
	salt, err := randomBytes(12)
	if err != nil {
		return "", err
	}
	key, err := scrypt.Key([]byte(password), salt, n, r, p, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("scrypt$%d$%d$%d$%s$%s", n, r, p,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// HashBcrypt hashes with bcrypt using the library default cost.
func HashBcrypt(password string) (string, error) {
	return HashBcryptWith(password, bcrypt.DefaultCost)
}

// HashBcryptWith hashes with an explicit bcrypt cost.
func HashBcryptWith(password string, cost int) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func checkArgon2(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	// ["", "argon2id", "v=19", "m=...,t=...,p=...", salt, hash]
	if len(parts) != 6 || parts[1] != Argon2Algorithm || parts[2] != "v=19" {
		return false
	}
	var memory, timeCost, threads uint32
	for _, parameter := range strings.Split(parts[3], ",") {
		key, value, ok := strings.Cut(parameter, "=")
		if !ok {
			return false
		}
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return false
		}
		switch key {
		case "m":
			memory = uint32(parsed)
		case "t":
			timeCost = uint32(parsed)
		case "p":
			threads = uint32(parsed)
		}
	}
	if memory < 8 || timeCost < 1 || threads < 1 || threads > 255 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, timeCost, memory, uint8(threads), uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func checkScrypt(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != ScryptAlgorithm {
		return false
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	r, err := strconv.Atoi(parts[2])
	if err != nil {
		return false
	}
	p, err := strconv.Atoi(parts[3])
	if err != nil || n < 2 || r < 1 || p < 1 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 {
		return false
	}
	actual, err := scrypt.Key([]byte(password), salt, n, r, p, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func checkBcrypt(encoded, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password)) == nil
}

// NeedsRehash reports whether encoded was produced by a hasher other than the
// current DefaultAlgorithm.
func NeedsRehash(encoded string) bool {
	algorithm := encodedAlgorithm(encoded)
	if algorithm == "" {
		return true
	}
	return algorithm != DefaultAlgorithm
}

func encodedAlgorithm(encoded string) string {
	switch {
	case strings.HasPrefix(encoded, "$argon2id$"):
		return Argon2Algorithm
	case strings.HasPrefix(encoded, ScryptAlgorithm+"$"):
		return ScryptAlgorithm
	case strings.HasPrefix(encoded, "$2a$"), strings.HasPrefix(encoded, "$2b$"), strings.HasPrefix(encoded, "$2y$"):
		return BcryptAlgorithm
	default:
		if IsPasswordHash(encoded) {
			return Algorithm
		}
		return ""
	}
}
