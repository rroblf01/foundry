package testclient

import (
	"net/http"
	"net/url"
	"strings"
)

// TB is the subset of testing.TB the assertions need.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
}

// AssertContains checks for a 200 response whose body contains text, like
// Django's assertContains.
func (r *Response) AssertContains(t TB, text string) {
	t.Helper()
	if r.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", r.StatusCode)
	}
	if !strings.Contains(r.Text(), text) {
		t.Errorf("response does not contain %q:\n%s", text, r.Text())
	}
}

// AssertNotContains checks for a 200 response whose body lacks text.
func (r *Response) AssertNotContains(t TB, text string) {
	t.Helper()
	if r.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", r.StatusCode)
	}
	if strings.Contains(r.Text(), text) {
		t.Errorf("response unexpectedly contains %q", text)
	}
}

// AssertStatus checks the status code.
func (r *Response) AssertStatus(t TB, status int) {
	t.Helper()
	if r.StatusCode != status {
		t.Errorf("status = %d, want %d", r.StatusCode, status)
	}
}

// AssertRedirects checks that the response redirects to target. A relative
// target is compared with the path and query of the Location header. Use it with
// FollowRedirects disabled.
func (r *Response) AssertRedirects(t TB, target string) {
	t.Helper()
	switch r.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		t.Errorf("status = %d, want a redirect to %q", r.StatusCode, target)
		return
	}
	location, err := r.RedirectURL()
	if err != nil {
		t.Errorf("redirect to %q: %v", target, err)
		return
	}
	got := location.String()
	if wanted, err := url.Parse(target); err == nil && !wanted.IsAbs() {
		got = location.RequestURI()
		if location.Fragment != "" {
			got += "#" + location.EscapedFragment()
		}
	}
	if got != target {
		t.Errorf("redirected to %q, want %q", got, target)
	}
}
