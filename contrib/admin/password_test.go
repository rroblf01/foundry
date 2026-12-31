package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAdminPasswordChange(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	form := do(handler, http.MethodGet, "/admin/password_change/", cookie, nil)
	if form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `name="new_password2"`) || !strings.Contains(form.Body.String(), ">View site</a>") {
		t.Fatalf("form = %d", form.Code)
	}
	bad := do(handler, http.MethodPost, "/admin/password_change/", cookie, url.Values{
		"old_password": {"wrong"}, "new_password1": {"a long new secret"}, "new_password2": {"a long new secret"},
	})
	if !strings.Contains(bad.Body.String(), "old password was entered incorrectly") {
		t.Fatalf("wrong password = %d", bad.Code)
	}
	ok := do(handler, http.MethodPost, "/admin/password_change/", cookie, url.Values{
		"old_password": {"pw"}, "new_password1": {"a long new secret"}, "new_password2": {"a long new secret"},
	})
	if ok.Code != http.StatusFound || ok.Header().Get("Location") != "/admin/password_change/done/" {
		t.Fatalf("change = %d %s", ok.Code, ok.Body)
	}
	// The session that changed the password stays logged in.
	if done := do(handler, http.MethodGet, "/admin/password_change/done/", cookie, nil); done.Code != http.StatusOK {
		t.Fatalf("done = %d", done.Code)
	}
	if anonymous := do(handler, http.MethodGet, "/admin/password_change/", nil, nil); anonymous.Code != http.StatusFound {
		t.Fatalf("anonymous = %d", anonymous.Code)
	}
}
