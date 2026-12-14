package auth

import (
	"context"

	"github.com/rroblf01/foundry/v2/email"
	"github.com/rroblf01/foundry/v2/i18n"
	"github.com/rroblf01/foundry/v2/templates"
)

// PasswordResetEmailSubject and PasswordResetEmailText are the default reset
// message. Projects can assign custom templates or replace
// PasswordResetNotifier entirely.
var (
	PasswordResetEmailSubject = "Password reset on Foundry"
	PasswordResetEmailText    = `{% trans "You are receiving this email because you requested a password reset for your Foundry account." %}

{% trans "Open the following link to choose a new password:" %}

{{ url }}

{% trans "If you did not request this change, you can ignore this email." %}
`
)

// SendPasswordResetEmail delivers a reset link through the email package. It
// is the default PasswordResetNotifier.
func SendPasswordResetEmail(ctx context.Context, user *User, resetURL string) error {
	if user == nil || user.Email == "" {
		return nil
	}
	return email.SendTemplated(ctx, email.TemplatedMessage{
		To:      []string{user.Email},
		Subject: i18n.Gettext(ctx, PasswordResetEmailSubject),
		Text:    PasswordResetEmailText,
		Context: templates.D{
			"url":      resetURL,
			"username": user.Username,
			"user":     user,
		},
	})
}
