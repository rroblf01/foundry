package email

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/rroblf01/foundry/v3/internal/cli"
)

func init() {
	cli.Register(cli.Command{
		Name:    "sendtestemail",
		Usage:   "sendtestemail [--admins] [--managers] [address ...]",
		Summary: "Send a test e-mail to check the mail settings.",
		Run:     runSendTestEmail,
	})
}

func runSendTestEmail(ctx context.Context, env *cli.Env, args []string) error {
	subject := "Test email from Foundry on " + time.Now().Format(time.RFC3339)
	const body = "If you are reading this, your e-mail settings work."
	admins := slices.Contains(args, "--admins")
	managers := slices.Contains(args, "--managers")
	to := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--admins" || a == "--managers" })
	if len(to) == 0 && !admins && !managers {
		return fmt.Errorf("give at least one address, --admins or --managers")
	}
	if len(to) > 0 {
		if err := SendMail(ctx, subject, body, "", to...); err != nil {
			return err
		}
	}
	if admins {
		if err := MailAdmins(ctx, subject, body); err != nil {
			return err
		}
	}
	if managers {
		if err := MailManagers(ctx, subject, body); err != nil {
			return err
		}
	}
	fmt.Fprintln(env.Out, "Test e-mail sent.")
	return nil
}
