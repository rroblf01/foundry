package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

// SessionKey is the session entry holding the authenticated user id.
const SessionKey = "_auth_user_id"

// SessionHashKey stores a hash of the user's password so password changes
// invalidate existing sessions.
const SessionHashKey = "_auth_user_hash"

// LoginURL is where LoginRequired sends anonymous users.
var LoginURL = "/accounts/login/"

// LoginRedirectURL is where LoginView goes without a next parameter, and
// LogoutRedirectURL where LogoutView goes, like Django's settings.
var (
	LoginRedirectURL  = "/"
	LogoutRedirectURL = "/"
)

type userContextKey struct{}

// Login stores the user id in the session using the default backend.
func Login(w http.ResponseWriter, r *web.Request, user *User) error {
	return LoginWithBackend(w, r, user, DefaultBackendName())
}

// LoginWithBackend stores the user and the backend that authenticated them.
func LoginWithBackend(w http.ResponseWriter, r *web.Request, user *User, backend string) error {
	session := sessions.FromContext(r.Request)
	if session == nil {
		return errors.New("auth: session middleware is required for login")
	}
	if strings.TrimSpace(backend) == "" {
		backend = ModelBackendName
	}
	if err := session.CycleKey(); err != nil {
		return err
	}
	// A token from before the login must stop working.
	csrf.Rotate(r.Request)
	session.Set(SessionKey, UserIDString(user.ID))
	session.Set(SessionHashKey, SessionAuthHash(user))
	session.Set(SessionBackendKey, backend)
	if err := writeSessionVersion(r.Context(), session, user.ID); err != nil {
		return err
	}
	return sendAuthSignal(&UserLoggedIn, user, map[string]any{
		"request": r.Request, "backend": backend,
	})
}

// Logout removes the authenticated user from the session.
func Logout(w http.ResponseWriter, r *web.Request) {
	user, _ := CurrentUser(r)
	if session := sessions.FromContext(r.Request); session != nil {
		// Nothing of this user's session is left for whoever uses the browser
		// next, as in Django's logout.
		for key := range session.Values() {
			session.Delete(key)
		}
		_ = session.CycleKey()
	}
	_ = sendAuthSignal(&UserLoggedOut, user, map[string]any{"request": r.Request})
}

func loadUser(r *http.Request) *User {
	session := sessions.FromContext(r)
	if session == nil {
		return nil
	}
	raw, ok := session.Get(SessionKey)
	if !ok {
		return nil
	}
	id, err := strconv.ParseInt(toString(raw), 10, 64)
	if err != nil || id <= 0 {
		return nil
	}
	var user *User
	if backendName, ok := session.Get(SessionBackendKey); ok && toString(backendName) != "" {
		loaded, err := LoadUser(r.Context(), toString(backendName), id)
		if err != nil {
			return nil
		}
		user = loaded
	} else {
		loaded, err := findActiveUser(r.Context(), id)
		if err != nil {
			return nil
		}
		user = loaded
	}
	if user == nil {
		return nil
	}
	hash, ok := session.Get(SessionHashKey)
	if !ok || !equalSessionHash(toString(hash), SessionAuthHash(user)) {
		return nil
	}
	if !checkSessionVersion(r.Context(), session, user.ID) {
		return nil
	}
	return user
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	}
	return ""
}

// Middleware loads the authenticated user and attaches it to the request.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := loadUser(r)
		state, request := web.EnsureState(r)
		state.Set(userContextKey{}, user)
		next.ServeHTTP(w, request)
	})
}

// CurrentUser returns the authenticated user, if any.
func CurrentUser(r *web.Request) (*User, bool) {
	if r == nil || r.Request == nil {
		return nil, false
	}
	if state := web.State(r.Request); state != nil {
		if raw, ok := state.Get(userContextKey{}); ok {
			if user, ok := raw.(*User); ok {
				return user, user != nil
			}
		}
	}
	if user, ok := r.Context().Value(userContextKey{}).(*User); ok {
		return user, user != nil
	}
	user := loadUser(r.Request)
	return user, user != nil
}

// LoginRequired wraps a view so that anonymous users are redirected to the
// login page with a next parameter.
func LoginRequired(next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if _, ok := CurrentUser(r); ok {
			next(w, r)
			return
		}
		redirectToLogin(w, r)
	}
}

func redirectToLogin(w http.ResponseWriter, r *web.Request) {
	target := r.URL.RequestURI()
	http.Redirect(w, r.Request, LoginURL+"?next="+url.QueryEscape(target), http.StatusFound)
}

// PermissionRequired wraps a view so that users without the permission get a
// 403 (and anonymous users are redirected to login).
func PermissionRequired(codename string, next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		user, ok := CurrentUser(r)
		if !ok {
			target := r.URL.RequestURI()
			http.Redirect(w, r.Request, LoginURL+"?next="+url.QueryEscape(target), http.StatusFound)
			return
		}
		allowed, err := user.HasPerm(r.Context(), codename)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if !allowed {
			web.PermissionDenied(w, r)
			return
		}
		next(w, r)
	}
}

// HasPermission is a convenience wrapper around User.HasPerm that treats
// lookup errors as a denial.
func HasPermission(user *User, ctx context.Context, codename string) bool {
	allowed, err := user.HasPerm(ctx, codename)
	return err == nil && allowed
}
