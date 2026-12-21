package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/email"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

const resetSpanishPO = `msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8"

msgid "Reset your password"
msgstr "Restablece tu contraseña"

msgid "Enter the email address associated with your account and we will send you a reset link."
msgstr "Introduce el correo asociado a tu cuenta y te enviaremos un enlace de restablecimiento."

msgid "Email"
msgstr "Correo electrónico"

msgid "Send reset link"
msgstr "Enviar enlace"

msgid "Check your email"
msgstr "Revisa tu correo"

msgid "If an account exists with that email address, a password reset link has been sent."
msgstr "Si existe una cuenta con ese correo, se ha enviado un enlace de restablecimiento."

msgid "Set a new password"
msgstr "Establece una nueva contraseña"

msgid "New password"
msgstr "Nueva contraseña"

msgid "Confirm new password"
msgstr "Confirma la nueva contraseña"

msgid "Set password"
msgstr "Establecer contraseña"

msgid "This password reset link is invalid or has expired."
msgstr "Este enlace de restablecimiento no es válido o ha caducado."

msgid "Request a new link"
msgstr "Solicitar un enlace nuevo"

msgid "Password reset complete"
msgstr "Restablecimiento completado"

msgid "Your password has been set. You can now log in."
msgstr "Tu contraseña se ha establecido. Ya puedes iniciar sesión."

msgid "Log in"
msgstr "Iniciar sesión"

msgid "The two password fields didn’t match."
msgstr "Los dos campos de contraseña no coinciden."

msgid "Password reset on Foundry"
msgstr "Restablecer contraseña en Foundry"

msgid "You are receiving this email because you requested a password reset for your Foundry account."
msgstr "Recibes este correo porque solicitaste restablecer la contraseña de tu cuenta de Foundry."

msgid "Open the following link to choose a new password:"
msgstr "Abre el siguiente enlace para elegir una nueva contraseña:"

msgid "If you did not request this change, you can ignore this email."
msgstr "Si no solicitaste este cambio, puedes ignorar este correo."
`

func spanishResetBundle(t *testing.T) {
	t.Helper()
	previous := i18n.DefaultBundle
	bundle := i18n.NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(resetSpanishPO)); err != nil {
		t.Fatal(err)
	}
	i18n.SetDefaultBundle(bundle)
	t.Cleanup(func() { i18n.SetDefaultBundle(previous) })
}

func localizedResetRequest(target string) *web.Request {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request = request.WithContext(i18n.WithLocale(request.Context(), "es"))
	return &web.Request{Request: request, Params: map[string]string{}}
}

func TestPasswordResetViewsLocalized(t *testing.T) {
	spanishResetBundle(t)
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "localized-reset", "localized@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	token, err := GeneratePasswordResetToken(user)
	if err != nil {
		t.Fatal(err)
	}
	uid := PasswordResetUID(user.ID)

	recorder := httptest.NewRecorder()
	PasswordResetView(recorder, localizedResetRequest(PasswordResetURL))
	body := recorder.Body.String()
	for _, want := range []string{"Restablece tu contraseña", "Correo electrónico", "Enviar enlace", `<html lang="es">`} {
		if !strings.Contains(body, want) {
			t.Errorf("request page missing %q:\n%s", want, body)
		}
	}

	done := httptest.NewRecorder()
	PasswordResetDoneView(done, localizedResetRequest(PasswordResetURL))
	if !strings.Contains(done.Body.String(), "Si existe una cuenta con ese correo") {
		t.Errorf("done page = %s", done.Body.String())
	}

	confirmRequest := localizedResetRequest(PasswordResetConfirmURL)
	confirmRequest.Params = map[string]string{"uid": uid, "token": token}
	confirm := httptest.NewRecorder()
	PasswordResetConfirmView(confirm, confirmRequest)
	for _, want := range []string{"Establece una nueva contraseña", "Nueva contraseña", "Confirma la nueva contraseña", "Establecer contraseña"} {
		if !strings.Contains(confirm.Body.String(), want) {
			t.Errorf("confirm page missing %q:\n%s", want, confirm.Body.String())
		}
	}

	invalidRequest := localizedResetRequest(PasswordResetConfirmURL)
	invalidRequest.Params = map[string]string{"uid": "bad", "token": "bad"}
	invalid := httptest.NewRecorder()
	PasswordResetConfirmView(invalid, invalidRequest)
	if !strings.Contains(invalid.Body.String(), "no es válido o ha caducado") || !strings.Contains(invalid.Body.String(), "Solicitar un enlace nuevo") {
		t.Errorf("invalid page = %s", invalid.Body.String())
	}

	complete := httptest.NewRecorder()
	PasswordResetCompleteView(complete, localizedResetRequest(PasswordResetCompleteURL))
	if !strings.Contains(complete.Body.String(), "Restablecimiento completado") || !strings.Contains(complete.Body.String(), "Iniciar sesión") {
		t.Errorf("complete page = %s", complete.Body.String())
	}

	form := url.Values{"password1": {"NewPass456!"}, "password2": {"OtherPass456!"}}
	mismatchRequest := httptest.NewRequest(http.MethodPost, PasswordResetConfirmURL, strings.NewReader(form.Encode()))
	mismatchRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mismatchRequest = mismatchRequest.WithContext(i18n.WithLocale(mismatchRequest.Context(), "es"))
	mismatch := httptest.NewRecorder()
	PasswordResetConfirmView(mismatch, &web.Request{Request: mismatchRequest, Params: map[string]string{"uid": uid, "token": token}})
	if !strings.Contains(mismatch.Body.String(), "Los dos campos de contraseña no coinciden") {
		t.Errorf("mismatch page = %s", mismatch.Body.String())
	}
}

func TestPasswordResetEmailLocalized(t *testing.T) {
	spanishResetBundle(t)
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "localized-mail", "localized-mail@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	outbox := &email.LocmemBackend{}
	previousBackend := email.DefaultBackend
	email.SetBackend(outbox)
	t.Cleanup(func() { email.SetBackend(previousBackend) })
	localized := i18n.WithLocale(ctx, "es")
	link := "https://example.com/accounts/reset/uid/token/"
	if err := SendPasswordResetEmail(localized, user, link); err != nil {
		t.Fatal(err)
	}
	message := outbox.Messages()[0]
	if message.Subject != "Restablecer contraseña en Foundry" {
		t.Errorf("subject = %q", message.Subject)
	}
	for _, want := range []string{
		"Recibes este correo porque solicitaste restablecer",
		"Abre el siguiente enlace para elegir una nueva contraseña:",
		"Si no solicitaste este cambio",
		link,
	} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("text missing %q:\n%s", want, message.Text)
		}
	}
}

func TestPasswordResetCustomTemplates(t *testing.T) {
	previous := PasswordResetPageTemplates
	t.Cleanup(func() { PasswordResetPageTemplates = previous })
	PasswordResetPageTemplates.Done = `<p>Custom {{ language }}</p>`
	recorder := httptest.NewRecorder()
	PasswordResetDoneView(recorder, localizedResetRequest(PasswordResetURL))
	if !strings.Contains(recorder.Body.String(), "Custom es") {
		t.Fatalf("custom template = %s", recorder.Body.String())
	}
}

func TestPasswordResetPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL auth tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := orm.SetDatabase(pool)
	defer restore()
	if err := Install(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, "DELETE FROM auth_user WHERE username = 'pg-reset-flow'")
	user, err := CreateUser(ctx, "pg-reset-flow", "pg-reset@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	token, err := GeneratePasswordResetToken(user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResetPasswordByID(ctx, user.ID, token, "NewPass456!"); err != nil {
		t.Fatal(err)
	}
	if authenticated, err := Authenticate(ctx, "pg-reset-flow", "NewPass456!"); err != nil || authenticated == nil {
		t.Fatalf("new password = %+v, %v", authenticated, err)
	}
	if authenticated, err := Authenticate(ctx, "pg-reset-flow", "OldPass123!"); err != nil || authenticated != nil {
		t.Fatalf("old password = %+v, %v", authenticated, err)
	}
}
