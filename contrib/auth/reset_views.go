package auth

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/csrf"
	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/web"
)

// PasswordResetView starts a reset: it renders an email form on GET and always
// shows the same confirmation page on POST.
func PasswordResetView(w http.ResponseWriter, r *web.Request) {
	switch r.Method {
	case http.MethodGet:
		renderResetRequest(w, r, "")
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		email := strings.TrimSpace(r.PostFormValue("email"))
		user, token, err := RequestPasswordReset(r.Context(), email)
		if err != nil {
			if errors.Is(err, ErrPasswordResetRateLimited) {
				renderResetDone(w, r)
				return
			}
			web.ServerError(w, r, err)
			return
		}
		if user != nil && PasswordResetNotifier != nil {
			if err := PasswordResetNotifier(r.Context(), user, PasswordResetLink(user, token)); err != nil {
				web.ServerError(w, r, err)
				return
			}
		}
		renderResetDone(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// PasswordResetDoneView renders the generic "check your email" page.
func PasswordResetDoneView(w http.ResponseWriter, r *web.Request) {
	renderResetDone(w, r)
}

// PasswordResetConfirmView renders and processes the new-password form.
func PasswordResetConfirmView(w http.ResponseWriter, r *web.Request) {
	uid := r.Param("uid")
	token := r.Param("token")
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		if uid == "" {
			uid = r.PostFormValue("uid")
		}
		if token == "" {
			token = r.PostFormValue("token")
		}
	}
	if uid == "" {
		uid = r.URL.Query().Get("uid")
	}
	if token == "" {
		token = r.URL.Query().Get("token")
	}

	userID, err := ParsePasswordResetUID(uid)
	if err != nil {
		renderResetInvalid(w, r)
		return
	}
	user, err := findActiveUserByID(r, userID)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if user == nil || !CheckPasswordResetToken(user, token) {
		renderResetInvalid(w, r)
		return
	}

	if r.Method == http.MethodGet {
		renderResetConfirm(w, r, uid, token, "")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	password1 := r.PostFormValue("password1")
	password2 := r.PostFormValue("password2")
	if password1 != password2 {
		renderResetConfirm(w, r, uid, token, "The two password fields didn’t match.")
		return
	}
	if _, err := ResetPasswordByID(r.Context(), userID, token, password1); err != nil {
		if errors.Is(err, ErrInvalidPasswordResetToken) {
			renderResetInvalid(w, r)
			return
		}
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			renderResetConfirm(w, r, uid, token, strings.Join(resetValidationMessages(validation), " "))
			return
		}
		web.ServerError(w, r, err)
		return
	}
	http.Redirect(w, r.Request, PasswordResetCompleteURL, http.StatusFound)
}

// PasswordResetCompleteView renders the success page.
func PasswordResetCompleteView(w http.ResponseWriter, r *web.Request) {
	renderResetPage(w, "Password reset complete", `<p>Your password has been set. You can now log in.</p>
<p><a href="`+html.EscapeString(LoginURL)+`">Log in</a></p>`)
}

func findActiveUserByID(r *web.Request, id int64) (*User, error) {
	user, err := findUserByIDQuery(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if user == nil || !user.IsActive {
		return nil, nil
	}
	return user, nil
}

func resetValidationMessages(validation *errs.ValidationError) []string {
	messages := validation.Messages()
	for _, fieldMessages := range validation.FieldMessages() {
		messages = append(messages, fieldMessages...)
	}
	return messages
}

func renderResetRequest(w http.ResponseWriter, r *web.Request, message string) {
	token := csrf.Token(r.Request)
	body := `<p>Enter the email address associated with your account and we will send you a reset link.</p>`
	if message != "" {
		body = `<p class="error">` + html.EscapeString(message) + `</p>` + body
	}
	body += `<form method="post" action="` + html.EscapeString(PasswordResetURL) + `">
<input type="hidden" name="csrfmiddlewaretoken" value="` + html.EscapeString(token) + `">
<label for="id_email">Email</label>
<input type="email" id="id_email" name="email" autocomplete="email" required>
<button type="submit">Send reset link</button>
</form>`
	renderResetPage(w, "Reset your password", body)
}

func renderResetDone(w http.ResponseWriter, r *web.Request) {
	renderResetPage(w, "Check your email", `<p>If an account exists with that email address, a password reset link has been sent.</p>`)
}

func renderResetConfirm(w http.ResponseWriter, r *web.Request, uid, token, message string) {
	csrfToken := csrf.Token(r.Request)
	action := r.URL.Path
	if action == "" {
		action = PasswordResetConfirmURL
	}
	body := ""
	if message != "" {
		body = `<p class="error">` + html.EscapeString(message) + `</p>`
	}
	body += `<form method="post" action="` + html.EscapeString(action) + `">
<input type="hidden" name="csrfmiddlewaretoken" value="` + html.EscapeString(csrfToken) + `">
<input type="hidden" name="uid" value="` + html.EscapeString(uid) + `">
<input type="hidden" name="token" value="` + html.EscapeString(token) + `">
<label for="id_password1">New password</label>
<input type="password" id="id_password1" name="password1" autocomplete="new-password" required>
<label for="id_password2">Confirm new password</label>
<input type="password" id="id_password2" name="password2" autocomplete="new-password" required>
<button type="submit">Set password</button>
</form>`
	renderResetPage(w, "Set a new password", body)
}

func renderResetInvalid(w http.ResponseWriter, r *web.Request) {
	renderResetPage(w, "Invalid reset link", `<p class="error">This password reset link is invalid or has expired.</p>
<p><a href="`+html.EscapeString(PasswordResetURL)+`">Request a new link</a></p>`)
}

func renderResetPage(w http.ResponseWriter, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;max-width:26rem;margin:4rem auto;padding:0 1rem}
label{display:block;margin:.75rem 0 .25rem}input{width:100%%;padding:.5rem;box-sizing:border-box}
.error{color:#b00020;margin:1rem 0}button{margin-top:1rem;padding:.6rem 1rem}</style></head>
<body><h1>%s</h1>%s</body></html>`, html.EscapeString(title), html.EscapeString(title), body)
}
