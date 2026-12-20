package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestEmailVerificationFlow(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "verify", "Verify@Example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	previousNotifier := EmailVerificationNotifier
	var delivered string
	EmailVerificationNotifier = func(_ context.Context, notified *User, link string) error {
		if notified.ID != user.ID {
			t.Fatalf("notified user = %+v", notified)
		}
		delivered = link
		return nil
	}
	t.Cleanup(func() { EmailVerificationNotifier = previousNotifier })

	verified, err := EmailVerified(ctx, user)
	if err != nil || verified {
		t.Fatalf("unverified user = %v, %v", verified, err)
	}
	token, err := RequestEmailVerification(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if delivered == "" || !strings.Contains(delivered, token) || !strings.HasPrefix(delivered, EmailVerificationURL) {
		t.Fatalf("delivered link = %q", delivered)
	}
	if !CheckEmailVerificationToken(user, token) {
		t.Fatal("fresh verification token rejected")
	}
	// A changed email invalidates the token.
	original := user.Email
	user.Email = "changed@example.com"
	if CheckEmailVerificationToken(user, token) {
		t.Fatal("token accepted after email change")
	}
	user.Email = original
	if _, err := VerifyEmailToken(ctx, user.ID, "bad"); !errors.Is(err, ErrInvalidEmailVerificationToken) {
		t.Fatalf("bad token error = %v", err)
	}
	if _, err := VerifyEmailToken(ctx, 99999, token); !errors.Is(err, ErrInvalidEmailVerificationToken) {
		t.Fatalf("missing user error = %v", err)
	}
	if _, err := VerifyEmailToken(ctx, user.ID, token); err != nil {
		t.Fatal(err)
	}
	verified, err = EmailVerified(ctx, user)
	if err != nil || !verified {
		t.Fatalf("verified = %v, %v", verified, err)
	}

	// Expired tokens are rejected.
	previousTimeout := EmailVerificationTimeout
	EmailVerificationTimeout = -time.Second
	t.Cleanup(func() { EmailVerificationTimeout = previousTimeout })
	if CheckEmailVerificationToken(user, token) {
		t.Fatal("expired token accepted")
	}
	if _, err := GenerateEmailVerificationToken(nil); err == nil {
		t.Fatal("nil user token generated")
	}
	if _, err := GenerateEmailVerificationToken(&User{ID: 1}); err == nil {
		t.Fatal("token generated without email")
	}
	if CheckEmailVerificationToken(nil, token) || CheckEmailVerificationToken(user, "not-a-token") {
		t.Fatal("malformed verification input accepted")
	}

	// The mounted view confirms a fresh token.
	EmailVerificationTimeout = previousTimeout
	fresh, err := RequestEmailVerification(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/accounts/verify-email/", nil)
	recorder := httptest.NewRecorder()
	VerifyEmailView(recorder, &web.Request{Request: request, Params: map[string]string{
		"uid": PasswordResetUID(user.ID), "token": fresh,
	}})
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "now verified") {
		t.Fatalf("verify view = %d %s", recorder.Code, recorder.Body.String())
	}
	methodRecorder := httptest.NewRecorder()
	VerifyEmailView(methodRecorder, &web.Request{Request: httptest.NewRequest(http.MethodPost, "/", nil)})
	if methodRecorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST verify view = %d", methodRecorder.Code)
	}
	badRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	badRecorder := httptest.NewRecorder()
	VerifyEmailView(badRecorder, &web.Request{Request: badRequest, Params: map[string]string{"uid": "bad", "token": fresh}})
	if badRecorder.Code != http.StatusBadRequest {
		t.Fatalf("bad uid verify view = %d", badRecorder.Code)
	}
	invalidRecorder := httptest.NewRecorder()
	VerifyEmailView(invalidRecorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil), Params: map[string]string{
		"uid": PasswordResetUID(user.ID), "token": "bad",
	}})
	if invalidRecorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid token verify view = %d", invalidRecorder.Code)
	}
}
