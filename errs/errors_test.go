package errs

import (
	"errors"
	"strings"
	"testing"
)

func TestValidationErrorCollectsMessages(t *testing.T) {
	e := NewValidationError("form is broken")
	e.Add("email", "is required")
	e.Add("email", "is invalid")
	e.Add("name", "is too short")

	if got, want := e.Len(), 4; got != want {
		t.Fatalf("Len() = %d, want %d", got, want)
	}
	if !e.HasField("email") {
		t.Error("HasField(email) = false, want true")
	}
	if e.HasField("missing") {
		t.Error("HasField(missing) = true, want false")
	}
	if got, want := len(e.FieldMessages()["email"]), 2; got != want {
		t.Errorf("email messages = %d, want %d", got, want)
	}
	if got, want := len(e.Messages()), 1; got != want {
		t.Errorf("Messages() = %d, want %d", got, want)
	}

	msg := e.Error()
	for _, want := range []string{"form is broken", "email: is required", "email: is invalid", "name: is too short"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Error() = %q, missing %q", msg, want)
		}
	}
}

func TestValidationErrorIsSentinel(t *testing.T) {
	e := NewFieldError("email", "is required")
	if !errors.Is(e, ErrValidationFailed) {
		t.Error("errors.Is(e, ErrValidationFailed) = false, want true")
	}
	if errors.Is(e, ErrDoesNotExist) {
		t.Error("validation error matched an unrelated sentinel")
	}
}

func TestValidationErrorMerge(t *testing.T) {
	e := NewValidationError("first")
	other := NewValidationError("second")
	other.Add("email", "taken")

	e.Merge(other)
	e.Merge(nil)

	if got, want := e.Len(), 3; got != want {
		t.Fatalf("Len() after merge = %d, want %d", got, want)
	}
	if !e.HasField("email") {
		t.Error("merged field error is missing")
	}
}

func TestValidationErrorZeroValue(t *testing.T) {
	var e ValidationError
	if !e.Empty() {
		t.Error("zero value should be empty")
	}
	if got := e.Error(); got != ErrValidationFailed.Error() {
		t.Errorf("Error() = %q, want %q", got, ErrValidationFailed.Error())
	}
}

func TestImproperlyConfiguredWrapsSentinel(t *testing.T) {
	err := ImproperlyConfigured("missing %s", "secret")
	if !errors.Is(err, ErrImproperlyConfigured) {
		t.Error("error does not wrap ErrImproperlyConfigured")
	}
	if !strings.Contains(err.Error(), "missing secret") {
		t.Errorf("error = %q, missing formatted message", err)
	}
}
