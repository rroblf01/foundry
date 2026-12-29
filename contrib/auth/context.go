package auth

import (
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func init() { templates.RegisterContextProcessor(ContextProcessor) }

// ContextProcessor publishes the current user to templates as "user", like
// django.contrib.auth.context_processors.auth. It adds nothing unless the
// authentication middleware ran; anonymous requests get an unsaved User whose
// IsAuthenticated is false.
func ContextProcessor(r *http.Request) templates.D {
	state := web.State(r)
	if state == nil {
		return nil
	}
	raw, ok := state.Get(userContextKey{})
	if !ok {
		return nil
	}
	user, _ := raw.(*User)
	if user == nil {
		user = &User{}
	}
	return templates.D{"user": user}
}

// IsAuthenticated reports whether this is a logged-in user.
func (u *User) IsAuthenticated() bool { return u != nil && u.ID != 0 }

// IsAnonymous is the opposite of IsAuthenticated.
func (u *User) IsAnonymous() bool { return !u.IsAuthenticated() }

// String returns the username, as Django's User.__str__ does.
func (u User) String() string { return u.Username }

// GetFullName returns the first and last name separated by a space.
func (u *User) GetFullName() string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// UserPassesTest redirects to the login page unless test accepts the user.
// Anonymous requests are tested with an unsaved User.
func UserPassesTest(test func(*User) bool, next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		user, ok := CurrentUser(r)
		if !ok {
			user = &User{}
		}
		if !test(user) {
			redirectToLogin(w, r)
			return
		}
		next(w, r)
	}
}

// StaffMemberRequired only admits active staff users.
func StaffMemberRequired(next web.Handler) web.Handler {
	return UserPassesTest(func(u *User) bool { return u.IsActive && u.IsStaff }, next)
}
