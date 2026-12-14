package auth

import (
	"bytes"
	"net/http"

	"github.com/rroblf01/foundry/v2/i18n"
	"github.com/rroblf01/foundry/v2/templates"
	"github.com/rroblf01/foundry/v2/web"
)

// PasswordResetTemplates holds the HTML templates used by the password reset
// views. Projects may replace individual entries to customise the flow.
type PasswordResetTemplates struct {
	Layout   string
	Request  string
	Done     string
	Confirm  string
	Invalid  string
	Complete string
}

// DefaultPasswordResetTemplates are the built-in, i18n-aware reset pages.
var DefaultPasswordResetTemplates = PasswordResetTemplates{
	Layout: `<!DOCTYPE html>
<html lang="{{ language }}"><head><meta charset="utf-8"><title>{{ title }}</title>
<style>body{font-family:system-ui,sans-serif;max-width:26rem;margin:4rem auto;padding:0 1rem}
label{display:block;margin:.75rem 0 .25rem}input{width:100%;padding:.5rem;box-sizing:border-box}
.error{color:#b00020;margin:1rem 0}button{margin-top:1rem;padding:.6rem 1rem}</style></head>
<body><h1>{{ title }}</h1>{{ body|safe }}</body></html>`,
	Request: `<p>{% trans "Enter the email address associated with your account and we will send you a reset link." %}</p>
{% if message %}<p class="error">{{ message }}</p>{% endif %}
<form method="post" action="{{ action }}">
<input type="hidden" name="csrfmiddlewaretoken" value="{{ csrf_token }}">
<label for="id_email">{% trans "Email" %}</label>
<input type="email" id="id_email" name="email" autocomplete="email" required>
<button type="submit">{% trans "Send reset link" %}</button>
</form>`,
	Done: `<p>{% trans "If an account exists with that email address, a password reset link has been sent." %}</p>`,
	Confirm: `{% if message %}<p class="error">{{ message }}</p>{% endif %}
<form method="post" action="{{ action }}">
<input type="hidden" name="csrfmiddlewaretoken" value="{{ csrf_token }}">
<input type="hidden" name="uid" value="{{ uid }}">
<input type="hidden" name="token" value="{{ token }}">
<label for="id_password1">{% trans "New password" %}</label>
<input type="password" id="id_password1" name="password1" autocomplete="new-password" required>
<label for="id_password2">{% trans "Confirm new password" %}</label>
<input type="password" id="id_password2" name="password2" autocomplete="new-password" required>
<button type="submit">{% trans "Set password" %}</button>
</form>`,
	Invalid: `<p class="error">{% trans "This password reset link is invalid or has expired." %}</p>
<p><a href="{{ reset_url }}">{% trans "Request a new link" %}</a></p>`,
	Complete: `<p>{% trans "Your password has been set. You can now log in." %}</p>
<p><a href="{{ login_url }}">{% trans "Log in" %}</a></p>`,
}

// PasswordResetPageTemplates are the active reset templates.
var PasswordResetPageTemplates = DefaultPasswordResetTemplates

func renderResetTemplate(w http.ResponseWriter, r *web.Request, title, source string, data templates.D) {
	engine := templates.New()
	engine.Translate = func(msgid string) string {
		return i18n.Gettext(r.Context(), msgid)
	}
	if data == nil {
		data = templates.D{}
	}
	data["language"] = i18n.LocaleFrom(r.Context())
	data["title"] = i18n.Gettext(r.Context(), title)
	var body bytes.Buffer
	if err := engine.RenderString(&body, "password-reset-body", source, data); err != nil {
		web.ServerError(w, r, err)
		return
	}
	data["body"] = body.String()
	var page bytes.Buffer
	if err := engine.RenderString(&page, "password-reset-layout", PasswordResetPageTemplates.Layout, data); err != nil {
		web.ServerError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page.Bytes())
}
