package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"net/url"
	"strings"
	"time"
)

// TOTP implements RFC 6238 time-based one-time passwords and RFC 4226 HOTP.
type TOTP struct {
	Secret string
	Period int
	Digits int
	// Algorithm is SHA1 (default), SHA256 or SHA512.
	Algorithm string
	// Skew accepts codes from Skew periods before and after the current time.
	Skew int
}

// DefaultTOTP returns a TOTP verifier with 30s periods, 6 digits, SHA1 and a
// one-period skew.
func DefaultTOTP(secret string) *TOTP {
	return &TOTP{Secret: secret, Period: 30, Digits: 6, Algorithm: "SHA1", Skew: 1}
}

// GenerateTOTPSecret returns a random base32 secret (160 bits).
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), nil
}

// Code returns the code for now.
func (t *TOTP) Code(now time.Time) (string, error) {
	if t == nil {
		return "", errors.New("auth: TOTP is nil")
	}
	period := t.Period
	if period <= 0 {
		period = 30
	}
	return t.CodeAt(uint64(now.Unix() / int64(period)))
}

// CodeAt returns the HOTP code for a counter.
func (t *TOTP) CodeAt(counter uint64) (string, error) {
	if t == nil {
		return "", errors.New("auth: TOTP is nil")
	}
	key, err := decodeTOTPSecret(t.Secret)
	if err != nil {
		return "", err
	}
	digits := t.Digits
	if digits <= 0 {
		digits = 6
	}
	if digits > 10 {
		return "", errors.New("auth: TOTP digits must be between 1 and 10")
	}
	hashFunc, err := totpHash(t.Algorithm)
	if err != nil {
		return "", err
	}
	mac := hmac.New(hashFunc, key)
	var message [8]byte
	binary.BigEndian.PutUint64(message[:], counter)
	_, _ = mac.Write(message[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	modulus := uint32(math.Pow10(digits))
	return fmt.Sprintf("%0*d", digits, value%modulus), nil
}

// Verify checks code at now, allowing Skew periods of drift.
func (t *TOTP) Verify(code string, now time.Time) bool {
	if t == nil {
		return false
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return false
	}
	period := t.Period
	if period <= 0 {
		period = 30
	}
	counter := uint64(now.Unix() / int64(period))
	skew := t.Skew
	if skew < 0 {
		skew = 0
	}
	for offset := -skew; offset <= skew; offset++ {
		candidate := counter
		if offset < 0 {
			if uint64(-offset) > counter {
				continue
			}
			candidate = counter - uint64(-offset)
		} else {
			candidate = counter + uint64(offset)
		}
		generated, err := t.CodeAt(candidate)
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(generated), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// URL returns the otpauth provisioning URI for authenticator apps.
func (t *TOTP) URL(issuer, account string) string {
	period := t.Period
	if period <= 0 {
		period = 30
	}
	digits := t.Digits
	if digits <= 0 {
		digits = 6
	}
	algorithm := t.Algorithm
	if algorithm == "" {
		algorithm = "SHA1"
	}
	label := url.PathEscape(issuer + ":" + account)
	values := url.Values{}
	values.Set("secret", strings.ToUpper(strings.TrimSpace(t.Secret)))
	values.Set("issuer", issuer)
	values.Set("algorithm", strings.ToUpper(algorithm))
	values.Set("digits", fmt.Sprint(digits))
	values.Set("period", fmt.Sprint(period))
	return "otpauth://totp/" + label + "?" + values.Encode()
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	clean := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(secret))
	if clean == "" {
		return nil, errors.New("auth: TOTP secret is empty")
	}
	if remainder := len(clean) % 8; remainder != 0 {
		clean += strings.Repeat("=", 8-remainder)
	}
	key, err := base32.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("auth: invalid TOTP secret: %w", err)
	}
	return key, nil
}

func totpHash(name string) (func() hash.Hash, error) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "", "SHA1":
		return sha1.New, nil
	case "SHA256":
		return sha256.New, nil
	case "SHA512":
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("auth: unsupported TOTP algorithm %q", name)
	}
}
