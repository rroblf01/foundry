package auth

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/internal/cli"
	"github.com/rroblf01/foundry/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "createsuperuser",
		Usage:   "createsuperuser [--username name] [--email address] [--password secret]",
		Summary: "Create an admin user with superuser permissions.",
		Run:     runCreateSuperuser,
	})
}

func runCreateSuperuser(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("createsuperuser", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	username := flags.String("username", "", "username")
	email := flags.String("email", "", "email address")
	password := flags.String("password", "", "password")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if env.In == nil {
		return fmt.Errorf("createsuperuser: standard input is not available")
	}
	reader := bufio.NewReader(env.In)
	usernameValue := strings.TrimSpace(*username)
	if usernameValue == "" {
		answer, err := prompt(reader, env, "Username: ")
		if err != nil {
			return err
		}
		usernameValue = answer
	}
	emailValue := strings.TrimSpace(*email)
	if emailValue == "" {
		answer, err := prompt(reader, env, "Email: ")
		if err != nil {
			return err
		}
		emailValue = answer
	}
	passwordValue := *password
	if passwordValue == "" {
		answer, err := prompt(reader, env, "Password: ")
		if err != nil {
			return err
		}
		passwordValue = answer
	}
	if usernameValue == "" || passwordValue == "" {
		return fmt.Errorf("createsuperuser: username and password are required")
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if err := Install(ctx, connection); err != nil {
		return err
	}
	user, err := CreateSuperuser(ctx, usernameValue, emailValue, passwordValue)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Out, "Superuser %s created.\n", user.Username)
	return nil
}

func prompt(reader *bufio.Reader, env *cli.Env, label string) (string, error) {
	if env.In == nil || reader == nil {
		return "", fmt.Errorf("createsuperuser: %s requires a value in non-interactive mode", label)
	}
	fmt.Fprint(env.Out, label)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
