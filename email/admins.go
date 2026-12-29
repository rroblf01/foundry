package email

import (
	"context"
	"slices"

	"github.com/rroblf01/foundry/v3/conf"
)

// MailAdmins sends a message to Settings.Admins, like Django's mail_admins. It
// does nothing when no address is configured.
func MailAdmins(ctx context.Context, subject, text string) error {
	settings, ok := conf.Lookup()
	if !ok {
		return nil
	}
	return mailStaff(ctx, settings, settings.Admins, subject, text)
}

// MailManagers is MailAdmins for Settings.Managers.
func MailManagers(ctx context.Context, subject, text string) error {
	settings, ok := conf.Lookup()
	if !ok {
		return nil
	}
	return mailStaff(ctx, settings, settings.Managers, subject, text)
}

func mailStaff(ctx context.Context, settings *conf.Settings, to []string, subject, text string) error {
	if len(to) == 0 {
		return nil
	}
	prefix := settings.EmailSubjectPrefix
	if prefix == "" {
		prefix = "[Foundry] "
	}
	return Send(ctx, &Message{
		From: settings.ServerEmail, To: slices.Clone(to), Subject: prefix + subject, Text: text,
	})
}
