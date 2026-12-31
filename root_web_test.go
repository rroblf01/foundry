package foundry_test

import (
	"errors"
	"testing"

	"github.com/rroblf01/foundry/v3"
)

func TestRootValidatorAndSigningAliases(t *testing.T) {
	if err := foundry.ValidateEmail("nope"); err == nil {
		t.Fatal("email accepted")
	}
	var failure *foundry.ValidatorError
	if err := foundry.MinValueValidator(2)(1); !errors.As(err, &failure) || failure.Code != "min_value" {
		t.Fatalf("min value = %v", err)
	}
	signer := foundry.NewSigner("test")
	signer.Key = "k"
	signed, err := signer.Sign("v")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signer.Unsign(signed + "x"); !errors.Is(err, foundry.ErrBadSignature) {
		t.Fatalf("unsign = %v", err)
	}
}
