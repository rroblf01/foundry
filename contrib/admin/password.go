package admin

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/web"
)

// passwordChange lets a staff user change their own password inside the admin.
func passwordChange(w http.ResponseWriter, r *web.Request) {
	user, ok := staffUser(w, r)
	if !ok {
		return
	}
	message := ""
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		var err error
		message, err = auth.ChangePassword(r, user, r.PostFormValue("old_password"),
			r.PostFormValue("new_password1"), r.PostFormValue("new_password2"))
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if message == "" {
			http.Redirect(w, r.Request, siteFrom(r.Context()).Prefix()+"password_change/done/", http.StatusFound)
			return
		}
	}
	var builder strings.Builder
	if message != "" {
		fmt.Fprintf(&builder, `<ul class="errors"><li>%s</li></ul>`, html.EscapeString(message))
	}
	builder.WriteString(`<form method="post" class="module">`)
	builder.WriteString(csrfField(r))
	for _, field := range []struct{ name, label, autocomplete string }{
		{"old_password", "Current password", "current-password"},
		{"new_password1", "New password", "new-password"},
		{"new_password2", "Confirm new password", "new-password"},
	} {
		fmt.Fprintf(&builder, `<div class="form-row"><label for="id_%s">%s</label><input type="password" id="id_%s" name="%s" autocomplete="%s" required></div>`,
			field.name, html.EscapeString(siteText(r.Context(), field.label)), field.name, field.name, field.autocomplete)
	}
	fmt.Fprintf(&builder, `<button class="button" type="submit">%s</button></form>`,
		html.EscapeString(siteText(r.Context(), "Change password")))
	page(w, r, user, siteText(r.Context(), "Change password"), builder.String())
}

func passwordChangeDone(w http.ResponseWriter, r *web.Request) {
	user, ok := staffUser(w, r)
	if !ok {
		return
	}
	page(w, r, user, siteText(r.Context(), "Password changed"),
		`<div class="module"><p>`+html.EscapeString(siteText(r.Context(), "Your password has been changed."))+`</p></div>`)
}
