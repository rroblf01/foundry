package auth

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

// PasswordChangeURL and PasswordChangeDoneURL are the default routes. They
// match paths mounted under accounts/.
var (
	PasswordChangeURL     = "/accounts/password_change/"
	PasswordChangeDoneURL = "/accounts/password_change/done/"
)

// PasswordChangeView lets a logged-in user change their password after
// verifying the current one.
func PasswordChangeView(w http.ResponseWriter, r *web.Request) {
	user, ok := CurrentUser(r)
	if !ok {
		target := r.URL.RequestURI()
		http.Redirect(w, r.Request, LoginURL+"?next="+url.QueryEscape(target), http.StatusFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		renderPasswordChange(w, r, "")
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		message, err := ChangePassword(r, user, r.PostFormValue("old_password"),
			r.PostFormValue("new_password1"), r.PostFormValue("new_password2"))
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if message != "" {
			renderPasswordChange(w, r, message)
			return
		}
		http.Redirect(w, r.Request, PasswordChangeDoneURL, http.StatusFound)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// ChangePassword checks the current password and the two new ones, stores the
// new password and keeps the current session valid. A non-empty message
// explains why the input was rejected. It backs PasswordChangeView and the
// admin's password page.
func ChangePassword(r *web.Request, user *User, current, password, confirmation string) (string, error) {
	if !user.CheckPassword(current) {
		return "Your old password was entered incorrectly. Please enter it again.", nil
	}
	if password != confirmation {
		return i18n.Gettext(r.Context(), "The two password fields didn’t match."), nil
	}
	if err := ValidatePassword(password, user); err != nil {
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			return strings.Join(resetValidationMessages(r.Context(), validation), " "), nil
		}
		return "", err
	}
	if err := user.SetPassword(password); err != nil {
		return "", err
	}
	if err := saveUserRecord(r.Context(), user); err != nil {
		return "", err
	}
	UpdateSessionAuthHash(r, user)
	return "", nil
}

// PasswordChangeDoneView renders the confirmation page.
func PasswordChangeDoneView(w http.ResponseWriter, r *web.Request) {
	if _, ok := CurrentUser(r); !ok {
		target := r.URL.RequestURI()
		http.Redirect(w, r.Request, LoginURL+"?next="+url.QueryEscape(target), http.StatusFound)
		return
	}
	renderPasswordChangePage(w, "Password changed", `<p>Your password has been changed.</p>
<p><a href="/">Continue</a></p>`)
}

// UpdateSessionAuthHash rotates the auth hash of the current session so it
// stays valid after a password change. Other sessions keep the old hash and
// are rejected on their next request.
func UpdateSessionAuthHash(r *web.Request, user *User) bool {
	if r == nil || user == nil {
		return false
	}
	session := sessions.FromContext(r.Request)
	if session == nil {
		return false
	}
	session.Set(SessionHashKey, SessionAuthHash(user))
	return true
}

func renderPasswordChange(w http.ResponseWriter, r *web.Request, message string) {
	token := csrf.Token(r.Request)
	body := ""
	if message != "" {
		body = `<p class="error">` + html.EscapeString(message) + `</p>`
	}
	body += `<form method="post" action="` + html.EscapeString(PasswordChangeURL) + `">
<input type="hidden" name="csrfmiddlewaretoken" value="` + html.EscapeString(token) + `">
<label for="id_old_password">Current password</label>
<input type="password" id="id_old_password" name="old_password" autocomplete="current-password" required>
<label for="id_new_password1">New password</label>
<input type="password" id="id_new_password1" name="new_password1" autocomplete="new-password" required>
<label for="id_new_password2">Confirm new password</label>
<input type="password" id="id_new_password2" name="new_password2" autocomplete="new-password" required>
<button type="submit">Change password</button>
</form>`
	renderPasswordChangePage(w, "Change your password", body)
}

func renderPasswordChangePage(w http.ResponseWriter, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;max-width:26rem;margin:4rem auto;padding:0 1rem}
label{display:block;margin:.75rem 0 .25rem}input{width:100%%;padding:.5rem;box-sizing:border-box}
.error{color:#b00020;margin:1rem 0}button{margin-top:1rem;padding:.6rem 1rem}</style></head>
<body><h1>%s</h1>%s</body></html>`, html.EscapeString(title), html.EscapeString(title), body)
}
