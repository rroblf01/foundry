package passkeys

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

// Challenges are signed with the secret key instead of being stored, so that
// asking for one, which anonymous visitors may do, writes nothing.

const challengeLife = 5 * time.Minute

var encoding = base64.RawURLEncoding

func sign(purpose string, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, []byte(conf.Get().SecretKey))
	mac.Write([]byte("foundry.passkeys." + purpose + "\x00"))
	for _, part := range parts {
		mac.Write(part)
	}
	return mac.Sum(nil)
}

// newChallenge returns a challenge good for one purpose and user (0 for a
// login): 16 random bytes, the expiry and their signature.
func newChallenge(purpose string, user int64, now time.Time) string {
	body := make([]byte, 24)
	_, _ = rand.Read(body[:16])
	binary.BigEndian.PutUint64(body[16:], uint64(now.Add(challengeLife).Unix()))
	mac := sign(purpose, []byte(strconv.FormatInt(user, 10)+"\x00"), body)
	return encoding.EncodeToString(append(body, mac...))
}

// useChallenge checks a challenge and spends it.
func useChallenge(ctx context.Context, challenge, purpose string, user int64, now time.Time) error {
	raw, err := encoding.DecodeString(challenge)
	if err != nil || len(raw) != 24+sha256.Size {
		return rejected("bad challenge")
	}
	body, mac := raw[:24], raw[24:]
	if !hmac.Equal(mac, sign(purpose, []byte(strconv.FormatInt(user, 10)+"\x00"), body)) {
		return rejected("bad challenge")
	}
	expires := int64(binary.BigEndian.Uint64(body[16:]))
	if now.Unix() > expires {
		return rejected("the challenge expired")
	}
	if _, err := orm.Objects[usedChallenge]().Filter("Expires__lt", now.Unix()).Delete(ctx); err != nil {
		return err
	}
	// The unique index lets only one of two concurrent uses through.
	spent := usedChallenge{Challenge: encoding.EncodeToString(body[:16]), Expires: expires}
	if err := orm.Create(ctx, &spent); err != nil {
		if exists, lookupErr := orm.Objects[usedChallenge]().Filter("Challenge", spent.Challenge).Exists(ctx); lookupErr == nil && exists {
			return rejected("the challenge was already used")
		}
		return err
	}
	return nil
}
