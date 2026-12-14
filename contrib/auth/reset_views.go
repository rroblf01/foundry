package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// PasswordResetView starts a reset: it renders an email form on GET and always
// shows the same confirmation page on POST.
func PasswordResetView(w http.ResponseWriter, r *web.Request) {
	switch r.Method {
	case http.MethodGet:
		renderResetRequest(w, r, "")
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, i18n.Gettext(r.Context(), "Could not read the form."))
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
			web.BadRequest(w, r, i18n.Gettext(r.Context(), "Could not read the form."))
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
		renderResetConfirm(w, r, uid, token, i18n.Gettext(r.Context(), "The two password fields didn’t match."))
		return
	}
	if _, err := ResetPasswordByID(r.Context(), userID, token, password1); err != nil {
		if errors.Is(err, ErrInvalidPasswordResetToken) {
			renderResetInvalid(w, r)
			return
		}
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			renderResetConfirm(w, r, uid, token, strings.Join(resetValidationMessages(r.Context(), validation), " "))
			return
		}
		web.ServerError(w, r, err)
		return
	}
	http.Redirect(w, r.Request, PasswordResetCompleteURL, http.StatusFound)
}

// PasswordResetCompleteView renders the success page.
func PasswordResetCompleteView(w http.ResponseWriter, r *web.Request) {
	renderResetTemplate(w, r, "Password reset complete", PasswordResetPageTemplates.Complete, templates.D{
		"login_url": LoginURL,
	})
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

func resetValidationMessages(ctx context.Context, validation *errs.ValidationError) []string {
	messages := validation.Messages()
	for _, fieldMessages := range validation.FieldMessages() {
		messages = append(messages, fieldMessages...)
	}
	localized := make([]string, 0, len(messages))
	for _, message := range messages {
		localized = append(localized, i18n.Gettext(ctx, message))
	}
	return localized
}

func renderResetRequest(w http.ResponseWriter, r *web.Request, message string) {
	renderResetTemplate(w, r, "Reset your password", PasswordResetPageTemplates.Request, templates.D{
		"action":     PasswordResetURL,
		"csrf_token": csrf.Token(r.Request),
		"message":    message,
	})
}

func renderResetDone(w http.ResponseWriter, r *web.Request) {
	renderResetTemplate(w, r, "Check your email", PasswordResetPageTemplates.Done, nil)
}

func renderResetConfirm(w http.ResponseWriter, r *web.Request, uid, token, message string) {
	action := r.URL.Path
	if action == "" {
		action = PasswordResetConfirmURL
	}
	renderResetTemplate(w, r, "Set a new password", PasswordResetPageTemplates.Confirm, templates.D{
		"action":     action,
		"csrf_token": csrf.Token(r.Request),
		"uid":        uid,
		"token":      token,
		"message":    message,
	})
}

func renderResetInvalid(w http.ResponseWriter, r *web.Request) {
	renderResetTemplate(w, r, "Invalid reset link", PasswordResetPageTemplates.Invalid, templates.D{
		"reset_url": PasswordResetURL,
	})
}
