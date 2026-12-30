package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// ErrInvalidPasswordResetToken reports a malformed, expired or already used
// password reset token.
var ErrInvalidPasswordResetToken = errors.New("auth: invalid or expired password reset token")

// ErrPasswordResetRateLimited reports that an email exceeded its reset request
// budget.
var ErrPasswordResetRateLimited = errors.New("auth: too many password reset requests")

// PasswordResetTimeout is how long a reset token stays valid. It mirrors
// Django's PASSWORD_RESET_TIMEOUT (three days).
var PasswordResetTimeout = 3 * 24 * time.Hour

// PasswordResetRateLimit and PasswordResetRateWindow are fallbacks used when
// settings are not configured. A negative limit disables rate limiting.
var (
	PasswordResetRateLimit  = 5
	PasswordResetRateWindow = time.Hour
)

var (
	resetRateMu       sync.Mutex
	resetRateAttempts = make(map[string][]time.Time)
	resetNow          = time.Now
)

// PasswordResetURL and PasswordResetConfirmURL are the default routes used by
// PasswordResetView and PasswordResetLink. They match URLs mounted under
// accounts/.
var (
	PasswordResetURL         = "/accounts/password_reset/"
	PasswordResetConfirmURL  = "/accounts/reset/"
	PasswordResetCompleteURL = "/accounts/reset/done/"
)

// PasswordResetNotifier delivers a reset link to the user. Email is not part
// of the core yet, so projects set this hook (for example to send mail). When
// nil, PasswordResetView still shows the generic confirmation page.
type PasswordResetNotifierHook func(ctx context.Context, user *User, resetURL string) error

// PasswordResetNotifier is called after a reset link is generated. It defaults
// to SendPasswordResetEmail, which uses the configured email backend.
var PasswordResetNotifier PasswordResetNotifierHook = SendPasswordResetEmail

var passwordResetSecretOverride string

// SetPasswordResetSecret overrides the key used to sign reset tokens. By
// default the configured Settings.SecretKey is used, falling back to a random
// per-process key in tests and embedded use.
func SetPasswordResetSecret(secret string) {
	passwordResetSecretOverride = secret
}

var fallbackResetSecret = func() []byte {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		sum := sha256.Sum256([]byte("foundry-password-reset-fallback"))
		return sum[:]
	}
	return raw[:]
}()

func passwordResetKey() []byte {
	secret := passwordResetSecretOverride
	if secret == "" {
		if settings, ok := conf.Lookup(); ok {
			secret = settings.SecretKey
		}
	}
	if secret == "" {
		return fallbackResetSecret
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// GeneratePasswordResetToken returns a signed token tied to the user's current
// password and last login. Changing either invalidates the token.
func GeneratePasswordResetToken(user *User) (string, error) {
	if user == nil || user.ID == 0 {
		return "", errors.New("auth: password reset requires a saved user")
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	return timestamp + ":" + base64.RawURLEncoding.EncodeToString(signResetToken(user, timestamp)), nil
}

// CheckPasswordResetToken reports whether token is valid for user.
func CheckPasswordResetToken(user *User, token string) bool {
	if user == nil || user.ID == 0 || !user.IsActive {
		return false
	}
	parts := strings.Split(token, ":")
	if len(parts) != 2 {
		return false
	}
	seconds, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	now := time.Now().Unix()
	if seconds > now+60 {
		return false
	}
	if now-seconds > int64(PasswordResetTimeout/time.Second) {
		return false
	}
	provided, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected := signResetToken(user, parts[0])
	return hmac.Equal(provided, expected)
}

func signResetToken(user *User, timestamp string) []byte {
	mac := hmac.New(sha256.New, passwordResetKey())
	lastLogin := ""
	if user.LastLogin != nil {
		lastLogin = strconv.FormatInt(user.LastLogin.UTC().UnixNano(), 10)
	}
	fmt.Fprintf(mac, "%d:%s:%s:%s:%s",
		user.ID, user.Password, lastLogin, user.Email, timestamp)
	return mac.Sum(nil)
}

// PasswordResetUID encodes a user id for reset links, like Django's uidb64.
func PasswordResetUID(userID int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(userID, 10)))
}

// ParsePasswordResetUID decodes a uid produced by PasswordResetUID.
func ParsePasswordResetUID(value string) (int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, ErrInvalidPasswordResetToken
	}
	id, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalidPasswordResetToken
	}
	return id, nil
}

// PasswordResetLink builds the URL passed to PasswordResetNotifier.
func PasswordResetLink(user *User, token string) string {
	return fmt.Sprintf("%s%s%s/%s/", siteURL(), PasswordResetConfirmURL,
		url.PathEscape(PasswordResetUID(user.ID)), url.PathEscape(token))
}

// siteURL is Settings.SiteURL without its trailing slash. It comes from
// configuration, never from the request's Host header.
func siteURL() string {
	if settings, ok := conf.Lookup(); ok {
		return strings.TrimRight(settings.SiteURL, "/")
	}
	return ""
}

// FindUserByEmail returns the active user with the given email address,
// compared case-insensitively.
func FindUserByEmail(ctx context.Context, email string) (*User, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, nil
	}
	user, err := findUserByEmailAddress(ctx, email)
	if err != nil {
		return nil, err
	}
	// Addresses are not unique: an inactive account must not hide an active one.
	if user != nil && !user.IsActive && CurrentUserModel() == nil {
		user, err = orm.Objects[User]().Filter("Email__iexact", email).Filter("IsActive", true).First(ctx)
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	if user == nil {
		return nil, nil
	}
	if !user.IsActive {
		return nil, nil
	}
	return user, nil
}

func findUserByIDQuery(ctx context.Context, id int64) (*User, error) {
	return findUserByID(ctx, id)
}

// RequestPasswordReset returns the active user matching email and a fresh
// token. It returns (nil, "", nil) for unknown or inactive accounts so callers
// can show the same response and avoid account enumeration.
func RequestPasswordReset(ctx context.Context, email string) (*User, string, error) {
	email = NormalizeEmail(email)
	if !allowPasswordReset(email) {
		return nil, "", ErrPasswordResetRateLimited
	}
	user, err := FindUserByEmail(ctx, email)
	if err != nil || user == nil {
		return nil, "", err
	}
	token, err := GeneratePasswordResetToken(user)
	if err != nil {
		return nil, "", err
	}
	return user, token, nil
}

func allowPasswordReset(email string) bool {
	limit, window := resetRateConfig()
	if limit < 0 || email == "" {
		return true
	}
	if c := currentRateLimitCache(); c != nil {
		ctx := context.Background()
		cacheKey := "auth:reset:" + cacheGeneration(ctx, c, "reset") + ":" + email
		if _, err := c.Add(ctx, cacheKey, int64(0), window); err == nil {
			if count, err := c.Incr(ctx, cacheKey, 1); err == nil {
				return count <= int64(limit)
			}
		}
	}
	now := resetNow()
	resetRateMu.Lock()
	defer resetRateMu.Unlock()
	attempts := resetRateAttempts[email]
	kept := attempts[:0]
	for _, attempt := range attempts {
		if now.Sub(attempt) < window {
			kept = append(kept, attempt)
		}
	}
	if len(kept) >= limit {
		resetRateAttempts[email] = kept
		return false
	}
	resetRateAttempts[email] = append(kept, now)
	return true
}

func resetRateConfig() (int, time.Duration) {
	if settings, ok := conf.Lookup(); ok {
		return settings.PasswordResetRateLimit, settings.PasswordResetRateWindow
	}
	return PasswordResetRateLimit, PasswordResetRateWindow
}

// ResetPasswordResetLimiter clears the rate limiter. It is intended for tests
// and embedding. With a shared cache configured it bumps a generation counter
// so every instance sees the reset.
func ResetPasswordResetLimiter() {
	resetRateMu.Lock()
	resetRateAttempts = make(map[string][]time.Time)
	resetRateMu.Unlock()
	if c := currentRateLimitCache(); c != nil {
		bumpCacheGeneration(c, "reset")
	}
}

// ResetPasswordByID validates token and the new password, then stores the new
// hash. It returns ErrInvalidPasswordResetToken for unknown users or bad
// tokens and a ValidationError when the password fails the validators.
func ResetPasswordByID(ctx context.Context, userID int64, token, newPassword string) (*User, error) {
	user, err := findUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrInvalidPasswordResetToken
	}
	if !CheckPasswordResetToken(user, token) {
		return nil, ErrInvalidPasswordResetToken
	}
	if err := ValidatePassword(newPassword, user); err != nil {
		return nil, err
	}
	if err := user.SetPassword(newPassword); err != nil {
		return nil, err
	}
	if err := saveUserRecord(ctx, user); err != nil {
		return nil, err
	}
	if err := invalidateUserSessions(ctx, user.ID); err != nil {
		return nil, err
	}
	return user, nil
}
