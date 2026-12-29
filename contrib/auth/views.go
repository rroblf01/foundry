package auth

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/web"
)

// LoginView authenticates a username and password. On success it redirects to
// the next parameter (or /); on failure it renders the form again.
func LoginView(w http.ResponseWriter, r *web.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if next == "" {
		next = safeNext(r.PostFormValue("next"))
	}
	if next == "" {
		next = LoginRedirectURL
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
	http.Redirect(w, r.Request, LogoutRedirectURL, http.StatusFound)
}

const loginCSS = `:root{--auth-bg:#f3f5f7;--auth-card:#fff;--auth-fg:#1f2937;--auth-muted:#667085;--auth-border:#d9e0e6;--auth-accent:#417690;--auth-accent-dark:#264b5d;--auth-danger:#b42318}
@media (prefers-color-scheme: dark){:root{--auth-bg:#0f1720;--auth-card:#17212b;--auth-fg:#e5edf5;--auth-muted:#9aa9b8;--auth-border:#2b3a47;--auth-accent:#5aa7c7;--auth-accent-dark:#2b6070;--auth-danger:#ff7b86}}
*{box-sizing:border-box}
html,body{min-height:100%}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:1.5rem;background:radial-gradient(circle at 15% 15%,rgba(65,118,144,.14),transparent 28rem),radial-gradient(circle at 85% 90%,rgba(38,75,93,.12),transparent 26rem),var(--auth-bg);color:var(--auth-fg);font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;font-size:15px;line-height:1.5}
.login-card{width:100%;max-width:400px;padding:2rem;border:1px solid var(--auth-border);border-radius:14px;background:var(--auth-card);box-shadow:0 18px 50px rgba(15,23,32,.16)}
.login-head{display:flex;align-items:center;gap:.85rem;margin-bottom:1.35rem}
.login-mark{display:grid;place-items:center;width:2.8rem;height:2.8rem;border-radius:10px;background:linear-gradient(135deg,var(--auth-accent-dark),var(--auth-accent));color:#fff;font-weight:800;font-size:1rem;letter-spacing:-.03em;flex:0 0 auto}
.login-head h1{margin:0;font-size:1.35rem;font-weight:800;letter-spacing:-.03em}
.login-head p{margin:.15rem 0 0;color:var(--auth-muted);font-size:.86rem}
.login-error{margin:0 0 1rem;padding:.7rem .85rem;border:1px solid rgba(180,35,24,.35);border-radius:8px;background:rgba(180,35,24,.08);color:var(--auth-danger);font-size:.86rem;font-weight:600}
.login-field{margin-bottom:1rem}
.login-field label{display:block;margin-bottom:.35rem;font-size:.84rem;font-weight:700;color:var(--auth-fg)}
.login-field input{width:100%;min-height:2.65rem;padding:.6rem .7rem;border:1px solid var(--auth-border);border-radius:8px;background:var(--auth-card);color:var(--auth-fg);font:inherit}
.login-field input:focus{outline:2px solid color-mix(in srgb,var(--auth-accent) 30%,transparent);outline-offset:1px;border-color:var(--auth-accent)}
.login-submit{width:100%;min-height:2.7rem;margin-top:.2rem;border:0;border-radius:8px;background:var(--auth-accent);color:#fff;font:inherit;font-weight:750;cursor:pointer;transition:filter .15s}
.login-submit:hover{filter:brightness(.92)}
.login-submit:focus-visible{outline:2px solid var(--auth-accent);outline-offset:2px}
@media (max-width:480px){body{padding:1rem}.login-card{padding:1.4rem}}`

func renderLogin(w http.ResponseWriter, r *web.Request, next, message string) {
	token := csrf.Token(r.Request)
	language := i18n.LocaleFrom(r.Context())
	if language == "" {
		language = "en"
	}
	title := i18n.Gettext(r.Context(), "Log in")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var builder strings.Builder
	fmt.Fprintf(&builder, `<!DOCTYPE html>
<html lang="%s"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title><style>`, html.EscapeString(language), html.EscapeString(title))
	builder.WriteString(loginCSS)
	builder.WriteString(`</style></head><body>
<main class="login-card">
<div class="login-head"><div class="login-mark" aria-hidden="true">F</div><div><h1>`)
	builder.WriteString(html.EscapeString(title))
	builder.WriteString(`</h1><p>`)
	builder.WriteString(html.EscapeString(i18n.Gettext(r.Context(), "Sign in to continue")))
	builder.WriteString(`</p></div></div>`)
	if message != "" {
		fmt.Fprintf(&builder, `<div class="login-error" role="alert">%s</div>`, html.EscapeString(i18n.Gettext(r.Context(), message)))
	}
	fmt.Fprintf(&builder, `<form method="post" action="%s">
<input type="hidden" name="csrfmiddlewaretoken" value="%s">
<input type="hidden" name="next" value="%s">
<div class="login-field"><label for="id_username">%s</label>
<input type="text" id="id_username" name="username" autocomplete="username" autofocus required></div>
<div class="login-field"><label for="id_password">%s</label>
<input type="password" id="id_password" name="password" autocomplete="current-password" required></div>
<button class="login-submit" type="submit">%s</button>
</form></main></body></html>`, html.EscapeString(LoginURL), html.EscapeString(token), html.EscapeString(next),
		html.EscapeString(i18n.Gettext(r.Context(), "Username")),
		html.EscapeString(i18n.Gettext(r.Context(), "Password")),
		html.EscapeString(title))
	_, _ = w.Write([]byte(builder.String()))
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return ""
	}
	// Reject backslashes and control characters: browsers normalize backslashes
	// to slashes, which would turn "/\evil.example" into an external redirect.
	for _, r := range next {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return ""
		}
	}
	if strings.Contains(strings.ToLower(next), "%5c") {
		return ""
	}
	parsed, err := url.Parse(next)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Scheme != "" {
		return ""
	}
	return next
}
