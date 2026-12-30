package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/email"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// ErrInvalidEmailVerificationToken reports a malformed, expired or mismatched
// email verification link.
var ErrInvalidEmailVerificationToken = errors.New("auth: invalid or expired email verification token")

// EmailVerificationTimeout is how long a verification link stays valid.
var EmailVerificationTimeout = 3 * 24 * time.Hour

// EmailVerificationURL is the default route prefix used by verification links.
var EmailVerificationURL = "/accounts/verify-email/"

var (
	EmailVerificationEmailSubject = "Verify your email address"
	EmailVerificationEmailText    = `Hi {{ username }},

Confirm your email address by opening this link:

{{ url }}

If you did not create an account, you can ignore this email.
`
)

// EmailVerificationNotifier delivers a verification link. It defaults to
// SendEmailVerificationEmail.
var EmailVerificationNotifier func(ctx context.Context, user *User, link string) error = SendEmailVerificationEmail

// SendEmailVerificationEmail sends the verification message through the email
// package.
func SendEmailVerificationEmail(ctx context.Context, user *User, link string) error {
	if user == nil || user.Email == "" {
		return nil
	}
	return email.SendTemplated(ctx, email.TemplatedMessage{
		To:      []string{user.Email},
		Subject: EmailVerificationEmailSubject,
		Text:    EmailVerificationEmailText,
		Context: templates.D{
			"url": link, "username": user.Username, "user": user,
		},
	})
}

// EmailVerificationLink builds the verification URL for user and token.
func EmailVerificationLink(user *User, token string) string {
	return fmt.Sprintf("%s%s%s/%s/", siteURL(), EmailVerificationURL,
		url.PathEscape(PasswordResetUID(user.ID)), url.PathEscape(token))
}

// GenerateEmailVerificationToken signs a token tied to the user's current
// email address. Changing the address invalidates the token.
func GenerateEmailVerificationToken(user *User) (string, error) {
	if user == nil || user.ID == 0 {
		return "", errors.New("auth: email verification requires a saved user")
	}
	if strings.TrimSpace(user.Email) == "" {
		return "", errors.New("auth: user has no email address")
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	emailAddress := NormalizeEmail(user.Email)
	mac := hmac.New(sha256.New, passwordResetKey())
	mac.Write([]byte("email-verify:" + timestamp + ":" + strconv.FormatInt(user.ID, 10) + ":" + emailAddress))
	return timestamp + ":" + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// CheckEmailVerificationToken reports whether token is valid for user.
func CheckEmailVerificationToken(user *User, token string) bool {
	if user == nil || user.ID == 0 || !user.IsActive || strings.TrimSpace(user.Email) == "" {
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
	if seconds > now+60 || now-seconds > int64(EmailVerificationTimeout/time.Second) {
		return false
	}
	provided, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	emailAddress := NormalizeEmail(user.Email)
	mac := hmac.New(sha256.New, passwordResetKey())
	mac.Write([]byte("email-verify:" + parts[0] + ":" + strconv.FormatInt(user.ID, 10) + ":" + emailAddress))
	return hmac.Equal(provided, mac.Sum(nil))
}

// RequestEmailVerification stores an unverified email record and sends a
// signed confirmation link. When baseURL is empty, EmailVerificationURL is
// used.
func RequestEmailVerification(ctx context.Context, user *User) (string, error) {
	if user == nil || user.ID == 0 {
		return "", errors.New("auth: email verification requires a saved user")
	}
	emailAddress := NormalizeEmail(user.Email)
	if emailAddress == "" {
		return "", errors.New("auth: user has no email address")
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return "", err
	}
	dialect := connection.Dialect()
	table := dialect.QuoteIdent("auth_email_address")
	rows, err := connection.Query(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE user_id = %s AND email = %s`, table, dialect.Placeholder(1), dialect.Placeholder(2)),
		user.ID, emailAddress)
	if err != nil {
		return "", err
	}
	count := int64(0)
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			rows.Close()
			return "", err
		}
	}
	rows.Close()
	if count == 0 {
		insert := fmt.Sprintf(`INSERT INTO %s (user_id, email, verified) VALUES (%s, %s, 0)`,
			table, dialect.Placeholder(1), dialect.Placeholder(2))
		if _, err := connection.Exec(ctx, insert, user.ID, emailAddress); err != nil {
			return "", err
		}
	}
	token, err := GenerateEmailVerificationToken(user)
	if err != nil {
		return "", err
	}
	link := EmailVerificationLink(user, token)
	if EmailVerificationNotifier != nil {
		if err := EmailVerificationNotifier(ctx, user, link); err != nil {
			return "", err
		}
	}
	return token, nil
}

// VerifyEmailToken validates a verification token and marks the user's
// current email address as verified.
func VerifyEmailToken(ctx context.Context, userID int64, token string) (*User, error) {
	user, err := findUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user == nil || !CheckEmailVerificationToken(user, token) {
		return nil, ErrInvalidEmailVerificationToken
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return nil, err
	}
	dialect := connection.Dialect()
	emailAddress := NormalizeEmail(user.Email)
	table := dialect.QuoteIdent("auth_email_address")
	_, err = connection.Exec(ctx,
		fmt.Sprintf(`UPDATE %s SET verified = 1 WHERE user_id = %s AND email = %s`,
			table, dialect.Placeholder(1), dialect.Placeholder(2)),
		user.ID, emailAddress)
	if err != nil {
		return nil, err
	}
	return user, nil
}

// EmailVerified reports whether the user's current email address has been
// verified.
func EmailVerified(ctx context.Context, user *User) (bool, error) {
	if user == nil || user.ID == 0 || strings.TrimSpace(user.Email) == "" {
		return false, nil
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return false, err
	}
	dialect := connection.Dialect()
	table := dialect.QuoteIdent("auth_email_address")
	rows, err := connection.Query(ctx,
		fmt.Sprintf(`SELECT verified FROM %s WHERE user_id = %s AND email = %s`,
			table, dialect.Placeholder(1), dialect.Placeholder(2)),
		user.ID, NormalizeEmail(user.Email))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	var verified int64
	if err := rows.Scan(&verified); err != nil {
		return false, err
	}
	return verified != 0, rows.Err()
}

// VerifyEmailView confirms an email link mounted at
// accounts/verify-email/<uid>/<token>/.
func VerifyEmailView(w http.ResponseWriter, r *web.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	uid := r.Param("uid")
	token := r.Param("token")
	userID, err := ParsePasswordResetUID(uid)
	if err != nil {
		http.Error(w, "Invalid verification link.", http.StatusBadRequest)
		return
	}
	user, err := VerifyEmailToken(r.Context(), userID, token)
	if err != nil {
		if errors.Is(err, ErrInvalidEmailVerificationToken) {
			http.Error(w, "Invalid or expired verification link.", http.StatusBadRequest)
			return
		}
		web.ServerError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Email verified</title></head><body><h1>Email verified</h1><p>%s is now verified.</p></body></html>`,
		html.EscapeString(user.Email))
}
