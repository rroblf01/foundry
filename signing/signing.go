// Package signing signs and verifies values with the project's secret key, the
// counterpart of django.core.signing. Signed values are tamper-proof but not
// encrypted: anyone holding one can read its contents.
package signing

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

var (
	// ErrBadSignature reports a value that was altered or signed with another
	// key or salt.
	ErrBadSignature = errors.New("signing: signature does not match")
	// ErrExpired reports a correctly signed value older than the allowed age.
	ErrExpired = errors.New("signing: signature has expired")
)

const separator = ":"

var encoding = base64.RawURLEncoding

// Signer signs strings. Signers with different salts reject each other's
// values, so use one salt per purpose.
type Signer struct {
	// Key is the secret. When empty, Settings.SecretKey is used.
	Key string
	// Salt namespaces the signature.
	Salt string
	// FallbackKeys are old secrets still accepted when verifying, to rotate Key.
	FallbackKeys []string

	now func() time.Time
}

// New returns a signer using Settings.SecretKey.
func New(salt string) *Signer { return &Signer{Salt: salt} }

func (s *Signer) key() (string, error) {
	if s.Key != "" {
		return s.Key, nil
	}
	if settings, ok := conf.Lookup(); ok && settings.SecretKey != "" {
		return settings.SecretKey, nil
	}
	return "", errors.New("signing: no secret key; set Signer.Key or Settings.SecretKey")
}

func (s *Signer) signature(key, value string) string {
	derived := sha256.Sum256([]byte("foundry.signing" + "\x00" + s.Salt + "\x00" + key))
	mac := hmac.New(sha256.New, derived[:])
	mac.Write([]byte(value))
	return encoding.EncodeToString(mac.Sum(nil))
}

// Sign returns value followed by its signature.
func (s *Signer) Sign(value string) (string, error) {
	key, err := s.key()
	if err != nil {
		return "", err
	}
	return value + separator + s.signature(key, value), nil
}

// Unsign verifies a value produced by Sign and returns the original.
func (s *Signer) Unsign(signed string) (string, error) {
	index := strings.LastIndex(signed, separator)
	if index < 0 {
		return "", ErrBadSignature
	}
	value, signature := signed[:index], []byte(signed[index+1:])
	key, err := s.key()
	if err != nil {
		return "", err
	}
	for _, candidate := range append([]string{key}, s.FallbackKeys...) {
		if hmac.Equal(signature, []byte(s.signature(candidate, value))) {
			return value, nil
		}
	}
	return "", ErrBadSignature
}

func (s *Signer) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// SignTimestamp signs value together with the current time.
func (s *Signer) SignTimestamp(value string) (string, error) {
	return s.Sign(value + separator + strconv.FormatInt(s.clock().Unix(), 36))
}

// UnsignTimestamp verifies a value produced by SignTimestamp. A positive maxAge
// rejects older values with ErrExpired.
func (s *Signer) UnsignTimestamp(signed string, maxAge time.Duration) (string, error) {
	stamped, err := s.Unsign(signed)
	if err != nil {
		return "", err
	}
	index := strings.LastIndex(stamped, separator)
	if index < 0 {
		return "", ErrBadSignature
	}
	seconds, err := strconv.ParseInt(stamped[index+1:], 36, 64)
	if err != nil {
		return "", ErrBadSignature
	}
	if maxAge > 0 && s.clock().Sub(time.Unix(seconds, 0)) > maxAge {
		return "", ErrExpired
	}
	return stamped[:index], nil
}

// Dumps serialises value as JSON and signs it with a timestamp. The result is
// safe to put in a URL.
func (s *Signer) Dumps(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("signing: %w", err)
	}
	return s.SignTimestamp(encoding.EncodeToString(data))
}

// Loads verifies a value produced by Dumps and decodes it into target.
func (s *Signer) Loads(signed string, maxAge time.Duration, target any) error {
	payload, err := s.UnsignTimestamp(signed, maxAge)
	if err != nil {
		return err
	}
	data, err := encoding.DecodeString(payload)
	if err != nil {
		return ErrBadSignature
	}
	return json.Unmarshal(data, target)
}

// RandomSecretKey returns a new value suitable for Settings.SecretKey, like
// Django's get_random_secret_key.
func RandomSecretKey() (string, error) {
	var raw [48]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return encoding.EncodeToString(raw[:]), nil
}
