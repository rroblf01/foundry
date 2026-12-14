package auth

import (
	"errors"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/errs"
	"github.com/rroblf01/foundry/v2/orm"
)

func TestPasswordValidators(t *testing.T) {
	user := &User{Username: "alice", Email: "alice@example.com", FirstName: "Alice"}

	cases := []struct {
		name      string
		password  string
		validator PasswordValidator
		want      string
	}{
		{"short", "Ab1!", MinimumLengthValidator{}, "too short"},
		{"numeric", "12345678", NumericPasswordValidator{}, "entirely numeric"},
		{"common", "password", CommonPasswordValidator{}, "too common"},
		{"common case", "PASSWORD", CommonPasswordValidator{}, "too common"},
		{"similar username", "alice1234", UserAttributeSimilarityValidator{}, "too similar"},
		{"similar email", "alice@example.com", UserAttributeSimilarityValidator{}, "too similar"},
		{"valid", "Str0ng!Passphrase", MinimumLengthValidator{}, ""},
		{"valid numeric text", "pass1234", NumericPasswordValidator{}, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := test.validator.Validate(test.password, user)
			if test.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestValidatePasswordAggregatesMessages(t *testing.T) {
	err := ValidatePasswordWith("12345678", nil,
		MinimumLengthValidator{Length: 12},
		CommonPasswordValidator{},
		NumericPasswordValidator{},
	)
	if err == nil {
		t.Fatal("expected validation error")
	}
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error type = %T", err)
	}
	if validation.Len() < 3 {
		t.Fatalf("messages = %v", validation.Messages())
	}
	if !errors.Is(err, errs.ErrValidationFailed) {
		t.Error("error does not match ErrValidationFailed")
	}
}

func TestSetPasswordValidated(t *testing.T) {
	user := &User{Username: "bob", Email: "bob@example.com"}
	if err := user.SetPasswordValidated("short"); err == nil {
		t.Fatal("weak password accepted")
	}
	if user.Password != "" {
		t.Fatal("password was changed after failed validation")
	}
	if err := user.SetPasswordValidated("G00d!Passphrase"); err != nil {
		t.Fatalf("strong password rejected: %v", err)
	}
	if !user.CheckPassword("G00d!Passphrase") {
		t.Error("stored hash does not match")
	}
}

func TestDefaultPasswordValidators(t *testing.T) {
	validators := DefaultPasswordValidators()
	if len(validators) != 4 {
		t.Fatalf("default validators = %d", len(validators))
	}
	if err := ValidatePassword("Str0ng!Passphrase", &User{Username: "carol"}); err != nil {
		t.Fatalf("default validation rejected a strong password: %v", err)
	}
}

func TestCreateUserValidated(t *testing.T) {
	_, ctx := setup(t)
	if _, err := CreateUserValidated(ctx, "validated", "validated@example.com", "12345678"); !errors.Is(err, errs.ErrValidationFailed) {
		t.Fatalf("weak password error = %v", err)
	}
	if exists, err := orm.Objects[User]().Filter("Username", "validated").Exists(ctx); err != nil || exists {
		t.Fatalf("user created after validation failure: %v, %v", exists, err)
	}
	user, err := CreateUserValidated(ctx, "validated", "validated@example.com", "Str0ng!Passphrase")
	if err != nil {
		t.Fatalf("validated create: %v", err)
	}
	if !user.CheckPassword("Str0ng!Passphrase") {
		t.Error("stored password does not match")
	}
}
