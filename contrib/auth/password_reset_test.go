package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/email"
	"github.com/rroblf01/foundry/v2/errs"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/web"
)

func TestPasswordResetTokens(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "reset", "reset@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}

	token, err := GeneratePasswordResetToken(user)
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPasswordResetToken(user, token) {
		t.Fatal("fresh token rejected")
	}
	if CheckPasswordResetToken(user, token+"x") {
		t.Error("tampered token accepted")
	}
	if CheckPasswordResetToken(user, "garbage") {
		t.Error("malformed token accepted")
	}

	// Unknown and inactive accounts do not reveal themselves.
	if found, _, err := RequestPasswordReset(ctx, "missing@example.com"); err != nil || found != nil {
		t.Fatalf("unknown email = %v, %v", found, err)
	}
	found, forUser, err := RequestPasswordReset(ctx, "RESET@EXAMPLE.COM")
	if err != nil || found == nil || found.ID != user.ID || forUser == "" {
		t.Fatalf("request = %v, %q, %v", found, forUser, err)
	}

	// Expired tokens are rejected.
	previousTimeout := PasswordResetTimeout
	PasswordResetTimeout = -time.Second
	if CheckPasswordResetToken(user, forUser) {
		t.Error("expired token accepted")
	}
	PasswordResetTimeout = previousTimeout

	// Changing the password invalidates the token.
	if _, err := ResetPasswordByID(ctx, user.ID, forUser, "short"); !errors.Is(err, errs.ErrValidationFailed) {
		t.Fatalf("weak reset error = %v", err)
	}
	updated, err := ResetPasswordByID(ctx, user.ID, forUser, "NewPass456!")
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if !updated.CheckPassword("NewPass456!") {
		t.Error("new password was not stored")
	}
	if CheckPasswordResetToken(updated, forUser) {
		t.Error("token stayed valid after the password changed")
	}
	if _, err := ResetPasswordByID(ctx, user.ID, forUser, "Another789!"); !errors.Is(err, ErrInvalidPasswordResetToken) {
		t.Fatalf("reused token error = %v", err)
	}
	if authenticated, err := Authenticate(ctx, "reset", "OldPass123!"); err != nil || authenticated != nil {
		t.Errorf("old password still authenticates: %v, %v", authenticated, err)
	}
	if authenticated, err := Authenticate(ctx, "reset", "NewPass456!"); err != nil || authenticated == nil {
		t.Errorf("new password does not authenticate: %v, %v", authenticated, err)
	}

	// Logging in again invalidates outstanding tokens.
	second, err := GeneratePasswordResetToken(updated)
	if err != nil {
		t.Fatal(err)
	}
	updated.LastLogin = ptrTime(time.Now().Add(time.Minute))
	if err := orm.Save(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if CheckPasswordResetToken(updated, second) {
		t.Error("token survived a last_login change")
	}

	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, _, err := RequestPasswordReset(ctx, "reset@example.com"); err != nil || found != nil {
		t.Fatalf("inactive account reset = %v, %v", found, err)
	}
}

func ptrTime(value time.Time) *time.Time { return &value }

func TestPasswordResetViews(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "viewuser", "view@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}

	var link string
	previousNotifier := PasswordResetNotifier
	PasswordResetNotifier = func(_ context.Context, notified *User, resetURL string) error {
		if notified.ID != user.ID {
			t.Errorf("notified user = %d", notified.ID)
		}
		link = resetURL
		return nil
	}
	t.Cleanup(func() { PasswordResetNotifier = previousNotifier })

	get := httptest.NewRequest(http.MethodGet, PasswordResetURL, nil)
	getRecorder := httptest.NewRecorder()
	PasswordResetView(getRecorder, &web.Request{Request: get})
	if getRecorder.Code != http.StatusOK || !strings.Contains(getRecorder.Body.String(), `name="email"`) {
		t.Fatalf("reset form = %d %q", getRecorder.Code, getRecorder.Body.String())
	}

	form := url.Values{"email": {"VIEW@example.com"}}
	post := httptest.NewRequest(http.MethodPost, PasswordResetURL, strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRecorder := httptest.NewRecorder()
	PasswordResetView(postRecorder, &web.Request{Request: post})
	if postRecorder.Code != http.StatusOK || !strings.Contains(postRecorder.Body.String(), "If an account exists") {
		t.Fatalf("reset post = %d %q", postRecorder.Code, postRecorder.Body.String())
	}
	if link == "" {
		t.Fatal("notifier did not receive a link")
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 3 {
		t.Fatalf("reset link = %q", link)
	}
	uid, token := parts[len(parts)-2], parts[len(parts)-1]
	if uid != PasswordResetUID(user.ID) {
		t.Fatalf("uid = %q", uid)
	}

	params := map[string]string{"uid": uid, "token": token}
	confirm := httptest.NewRequest(http.MethodGet, parsed.Path, nil)
	confirmRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(confirmRecorder, &web.Request{Request: confirm, Params: params})
	if confirmRecorder.Code != http.StatusOK || !strings.Contains(confirmRecorder.Body.String(), `name="password1"`) {
		t.Fatalf("confirm form = %d %q", confirmRecorder.Code, confirmRecorder.Body.String())
	}

	mismatch := url.Values{"password1": {"NewPass456!"}, "password2": {"Different456!"}}
	mismatchRequest := httptest.NewRequest(http.MethodPost, parsed.Path, strings.NewReader(mismatch.Encode()))
	mismatchRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mismatchRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(mismatchRecorder, &web.Request{Request: mismatchRequest, Params: params})
	if mismatchRecorder.Code != http.StatusOK || !strings.Contains(mismatchRecorder.Body.String(), "didn’t match") {
		t.Fatalf("mismatch = %d %q", mismatchRecorder.Code, mismatchRecorder.Body.String())
	}

	weak := url.Values{"password1": {"short"}, "password2": {"short"}}
	weakRequest := httptest.NewRequest(http.MethodPost, parsed.Path, strings.NewReader(weak.Encode()))
	weakRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	weakRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(weakRecorder, &web.Request{Request: weakRequest, Params: params})
	if weakRecorder.Code != http.StatusOK || !strings.Contains(weakRecorder.Body.String(), "too short") {
		t.Fatalf("weak password = %d %q", weakRecorder.Code, weakRecorder.Body.String())
	}

	strong := url.Values{"password1": {"NewPass456!"}, "password2": {"NewPass456!"}}
	strongRequest := httptest.NewRequest(http.MethodPost, parsed.Path, strings.NewReader(strong.Encode()))
	strongRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	strongRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(strongRecorder, &web.Request{Request: strongRequest, Params: params})
	if strongRecorder.Code != http.StatusFound || strongRecorder.Header().Get("Location") != PasswordResetCompleteURL {
		t.Fatalf("strong password = %d %q", strongRecorder.Code, strongRecorder.Header().Get("Location"))
	}
	if authenticated, err := Authenticate(ctx, "viewuser", "NewPass456!"); err != nil || authenticated == nil {
		t.Fatalf("new password does not authenticate: %v, %v", authenticated, err)
	}

	reused := httptest.NewRequest(http.MethodGet, parsed.Path, nil)
	reusedRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(reusedRecorder, &web.Request{Request: reused, Params: params})
	if reusedRecorder.Code != http.StatusOK || !strings.Contains(reusedRecorder.Body.String(), "invalid or has expired") {
		t.Fatalf("reused link = %d %q", reusedRecorder.Code, reusedRecorder.Body.String())
	}

	invalid := httptest.NewRequest(http.MethodGet, "/accounts/reset/bad/bad/", nil)
	invalidRecorder := httptest.NewRecorder()
	PasswordResetConfirmView(invalidRecorder, &web.Request{Request: invalid, Params: map[string]string{"uid": "bad", "token": "bad"}})
	if invalidRecorder.Code != http.StatusOK || !strings.Contains(invalidRecorder.Body.String(), "invalid or has expired") {
		t.Fatalf("invalid link = %d %q", invalidRecorder.Code, invalidRecorder.Body.String())
	}
}

func TestSendPasswordResetEmail(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "mailer", "mailer@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	outbox := &email.LocmemBackend{}
	previousBackend := email.DefaultBackend
	email.SetBackend(outbox)
	t.Cleanup(func() { email.SetBackend(previousBackend) })

	if PasswordResetNotifier == nil {
		t.Fatal("default PasswordResetNotifier is nil")
	}
	link := "https://example.com/accounts/reset/uid/token/"
	if err := SendPasswordResetEmail(ctx, user, link); err != nil {
		t.Fatalf("send: %v", err)
	}
	messages := outbox.Messages()
	if len(messages) != 1 {
		t.Fatalf("outbox = %d", len(messages))
	}
	message := messages[0]
	if len(message.To) != 1 || message.To[0] != "mailer@example.com" {
		t.Errorf("To = %v", message.To)
	}
	if message.Subject != PasswordResetEmailSubject {
		t.Errorf("Subject = %q", message.Subject)
	}
	if !strings.Contains(message.Text, link) {
		t.Errorf("body does not contain the reset link:\n%s", message.Text)
	}
	if message.From == "" {
		t.Error("missing default From")
	}

	// The view uses the notifier by default.
	outbox.Clear()
	form := url.Values{"email": {"mailer@example.com"}}
	request := httptest.NewRequest(http.MethodPost, PasswordResetURL, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	PasswordResetView(recorder, &web.Request{Request: request})
	if recorder.Code != http.StatusOK {
		t.Fatalf("view status = %d", recorder.Code)
	}
	if len(outbox.Messages()) != 1 {
		t.Fatalf("default notifier did not send a message: %d", len(outbox.Messages()))
	}
}
