package passkeys

import (
	"context"
	"html/template"
	"net/http"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/web"
)

var pages = template.Must(template.New("layout").Parse(`<!DOCTYPE html>
<html lang="{{.Language}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style{{with .Nonce}} nonce="{{.}}"{{end}}>
body{font-family:system-ui,sans-serif;max-width:36rem;margin:3rem auto;padding:0 1rem;line-height:1.5}
input,button{font:inherit;padding:.4rem .6rem;margin:.2rem 0}
table{border-collapse:collapse;width:100%}
td,th{border-top:1px solid #ccc;padding:.4rem .6rem .4rem 0;text-align:left}
[data-passkey-status]{color:#b00020}
</style></head><body><main>
<h1>{{.Title}}</h1>
{{if .Login}}
<p><button type="button" data-passkey="login" data-csrf="{{.Token}}" data-next="{{.Next}}">{{.SignIn}}</button></p>
{{else}}
{{if .Keys}}<table><tr><th>{{.NameLabel}}</th><th>{{.CreatedLabel}}</th><th>{{.UsedLabel}}</th><th></th></tr>
{{range .Keys}}<tr><td>{{.Name}}</td><td>{{.Created}}</td><td>{{.Used}}</td>
<td><form method="post" action="{{.ID}}/delete/"><input type="hidden" name="csrfmiddlewaretoken" value="{{$.Token}}"><button type="submit" aria-label="{{$.Delete}} {{.Name}}">{{$.Delete}}</button></form></td></tr>{{end}}
</table>{{else}}<p>{{.None}}</p>{{end}}
<h2>{{.Add}}</h2>
<p><label for="passkey-name">{{.NameLabel}}</label><br><input id="passkey-name" data-passkey-name maxlength="100"></p>
{{if .NeedsPassword}}<p><label for="passkey-password">{{.PasswordLabel}}</label><br><input id="passkey-password" type="password" autocomplete="current-password" data-passkey-password></p>{{end}}
<p><button type="button" data-passkey="register" data-csrf="{{.Token}}">{{.Add}}</button></p>
{{end}}
<p role="alert" data-passkey-status></p>
</main><script src="{{.Script}}"></script></body></html>`))

type keyRow struct {
	ID            int64
	Name          string
	Created, Used string
}

func render(w http.ResponseWriter, r *web.Request, title string, data map[string]any) {
	ctx := r.Context()
	language := i18n.LocaleFrom(ctx)
	if language == "" {
		language = "en"
	}
	for key, value := range map[string]any{
		"Language": language,
		"Title":    translate(ctx, title),
		"Token":    csrf.Token(r.Request),
		"Nonce":    middleware.CSPNonce(r.Request),
	} {
		data[key] = value
	}
	for key, text := range map[string]string{
		"SignIn": "Sign in with a passkey", "Add": "Add a passkey", "Delete": "Delete",
		"NameLabel": "Name", "CreatedLabel": "Created", "UsedLabel": "Last used",
		"PasswordLabel": "Current password", "None": "You have no passkeys.",
	} {
		data[key] = translate(ctx, text)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = pages.Execute(w, data)
}

func translate(ctx context.Context, text string) string { return i18n.Gettext(ctx, text) }
