package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/sessions"
)

var sessionHashSecret = func() []byte {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		sum := sha256.Sum256([]byte("foundry-auth-session-fallback"))
		return sum[:]
	}
	return raw[:]
}()

// SessionAuthHash returns an opaque hash tied to the user's current password.
// It is stored in the session and compared on every authenticated request, so
// changing the password invalidates existing sessions.
func SessionAuthHash(user *User) string {
	if user == nil {
		return ""
	}
	secret := sessionHashSecret
	if settings, ok := conf.Lookup(); ok && settings.SecretKey != "" {
		sum := sha256.Sum256([]byte(settings.SecretKey))
		secret = sum[:]
	}
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "%d:%s", user.ID, user.Password)
	return hex.EncodeToString(mac.Sum(nil))
}

func equalSessionHash(a, b string) bool {
	return hmac.Equal([]byte(a), []byte(b))
}

// SessionStore is the optional store used to invalidate all of a user's
// server-side sessions after a password reset. Stores that support bulk
// deletion implement userSessionStore.
var SessionStore sessions.Store

type userSessionStore interface {
	DeleteUserSessions(ctx context.Context, userID string) error
}

func invalidateUserSessions(ctx context.Context, userID int64) error {
	if store := SessionVersioning; store != nil {
		if _, err := store.IncrementSessionVersion(ctx, userID); err != nil {
			return err
		}
	}
	if SessionStore == nil {
		return nil
	}
	if store, ok := SessionStore.(userSessionStore); ok {
		return store.DeleteUserSessions(ctx, UserIDString(userID))
	}
	return nil
}
