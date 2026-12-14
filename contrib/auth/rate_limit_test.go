package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/orm"
)

func TestPasswordResetRateLimit(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "limited", "limited@example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	ResetPasswordResetLimiter()
	previousLimit, previousWindow, previousNow := PasswordResetRateLimit, PasswordResetRateWindow, resetNow
	PasswordResetRateLimit = 2
	PasswordResetRateWindow = time.Hour
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	resetNow = func() time.Time { return now }
	t.Cleanup(func() {
		PasswordResetRateLimit, PasswordResetRateWindow, resetNow = previousLimit, previousWindow, previousNow
		ResetPasswordResetLimiter()
	})
	for i := 0; i < 2; i++ {
		if found, _, err := RequestPasswordReset(ctx, "LIMITED@example.com"); err != nil || found == nil || found.ID != user.ID {
			t.Fatalf("request %d = %v, %v", i, found, err)
		}
	}
	if _, _, err := RequestPasswordReset(ctx, "limited@example.com"); !errors.Is(err, ErrPasswordResetRateLimited) {
		t.Fatalf("third request error = %v", err)
	}
	if found, _, err := RequestPasswordReset(ctx, "other@example.com"); err != nil || found != nil {
		t.Fatalf("other email = %v, %v", found, err)
	}
	now = now.Add(2 * time.Hour)
	if found, _, err := RequestPasswordReset(ctx, "limited@example.com"); err != nil || found == nil {
		t.Fatalf("after window = %v, %v", found, err)
	}
}

func TestLastLoginSemantics(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "login-time", "", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if user.LastLogin != nil {
		t.Fatalf("new user last login = %v", user.LastLogin)
	}
	if found, err := Authenticate(ctx, "login-time", "wrong"); err != nil || found != nil {
		t.Fatalf("failed auth = %v, %v", found, err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if user.LastLogin != nil {
		t.Fatal("failed login updated LastLogin")
	}
	before := time.Now().UTC().Add(-time.Second)
	if found, err := Authenticate(ctx, "login-time", "Pass1234!"); err != nil || found == nil {
		t.Fatalf("auth = %v, %v", found, err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if user.LastLogin == nil || user.LastLogin.Before(before) || user.LastLogin.Location() != time.UTC {
		t.Fatalf("last login = %v", user.LastLogin)
	}
	previous := *user.LastLogin
	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := Authenticate(ctx, "login-time", "Pass1234!"); err != nil || found != nil {
		t.Fatalf("inactive auth = %v, %v", found, err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if user.LastLogin == nil || !user.LastLogin.Equal(previous) {
		t.Fatalf("inactive login changed LastLogin: %v", user.LastLogin)
	}
}
