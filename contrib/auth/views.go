package auth

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/rroblf01/foundry/v2/csrf"
	"github.com/rroblf01/foundry/v2/web"
)

// LoginView authenticates a username and password. On success it redirects to
// the next parameter (or /); on failure it renders the form again.
func LoginView(w http.ResponseWriter, r *web.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if next == "" {
		next = safeNext(r.PostFormValue("next"))
	}
	if next == "" {
		next = "/"
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		username := r.PostFormValue("username")
		password := r.PostFormValue("password")
		if !allowLoginAttempt(r.Request, username) {
			renderLogin(w, r, next, "Too many login attempts. Try again later.")
			return
		}
		user, backend, err := AuthenticateCredentials(r.Context(), Credentials{
			Username: username, Password: password, Request: r.Request,
		})
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if user == nil {
			recordLoginFailure(r.Request, username)
			if err := sendAuthSignal(&UserLoginFailed, nil, map[string]any{
				"request": r.Request, "username": username,
			}); err != nil {
				web.ServerError(w, r, err)
				return
			}
			renderLogin(w, r, next, "Invalid username or password.")
			return
		}
		resetLoginAttempts(r.Request, username)
		if err := LoginWithBackend(w, r, user, backend); err != nil {
			web.ServerError(w, r, err)
			return
		}
		http.Redirect(w, r.Request, next, http.StatusFound)
		return
	}

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	renderLogin(w, r, next, "")
}

// LogoutView clears the session on POST and redirects home.
func LogoutView(w http.ResponseWriter, r *web.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	Logout(w, r)
	http.Redirect(w, r.Request, "/", http.StatusFound)
}

func renderLogin(w http.ResponseWriter, r *web.Request, next, message string) {
	token := csrf.Token(r.Request)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Log in</title>
<style>body{font-family:system-ui,sans-serif;max-width:26rem;margin:4rem auto;padding:0 1rem}
label{display:block;margin:.75rem 0 .25rem}input{width:100%%;padding:.5rem;box-sizing:border-box}
.error{color:#b00020;margin:1rem 0}button{margin-top:1rem;padding:.6rem 1rem}</style></head>
<body><h1>Log in</h1>`)
	if message != "" {
		fmt.Fprintf(w, `<p class="error">%s</p>`, html.EscapeString(message))
	}
	fmt.Fprintf(w, `<form method="post" action="%s">
<input type="hidden" name="csrfmiddlewaretoken" value="%s">
<input type="hidden" name="next" value="%s">
<label for="id_username">Username</label>
<input type="text" id="id_username" name="username" autocomplete="username" required>
<label for="id_password">Password</label>
<input type="password" id="id_password" name="password" autocomplete="current-password" required>
<button type="submit">Log in</button>
</form></body></html>`, html.EscapeString(LoginURL), html.EscapeString(token), html.EscapeString(next))
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return ""
	}
	if _, err := url.Parse(next); err != nil {
		return ""
	}
	return next
}
