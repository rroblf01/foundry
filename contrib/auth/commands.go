package auth

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/errs"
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
	cli.Register(cli.Command{
		Name:    "changepassword",
		Usage:   "changepassword [username] [--password secret]",
		Summary: "Change a user's password.",
		Run:     runChangePassword,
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

func runChangePassword(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("changepassword", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	password := flags.String("password", "", "new password")
	if err := flags.Parse(args); err != nil {
		return err
	}
	username := ""
	passwordValue := *password
	for index, arg := range flags.Args() {
		switch {
		case strings.HasPrefix(arg, "--password="):
			passwordValue = strings.TrimPrefix(arg, "--password=")
		case arg == "--password" && index+1 < len(flags.Args()):
			passwordValue = flags.Args()[index+1]
		case !strings.HasPrefix(arg, "-") && username == "":
			username = strings.TrimSpace(arg)
		}
	}
	if env.In == nil {
		return fmt.Errorf("changepassword: standard input is not available")
	}
	reader := bufio.NewReader(env.In)
	if username == "" {
		answer, err := prompt(reader, env, "Username: ")
		if err != nil {
			return err
		}
		username = answer
	}
	if username == "" {
		return fmt.Errorf("changepassword: username is required")
	}
	if passwordValue == "" {
		answer, err := prompt(reader, env, "New password: ")
		if err != nil {
			return err
		}
		passwordValue = answer
	}
	user, err := orm.Objects[User]().Filter("Username", username).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return fmt.Errorf("changepassword: user %q does not exist", username)
		}
		return err
	}
	if err := ValidatePassword(passwordValue, user); err != nil {
		return err
	}
	if err := user.SetPassword(passwordValue); err != nil {
		return err
	}
	if err := orm.Save(ctx, user); err != nil {
		return err
	}
	if err := invalidateUserSessions(ctx, user.ID); err != nil {
		return err
	}
	fmt.Fprintf(env.Out, "Password changed for %s.\n", username)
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
