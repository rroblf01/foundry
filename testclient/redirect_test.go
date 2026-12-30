package testclient

import (
	"io"
	"net/http"
	"net/url"
	"testing"
)

func TestRedirectsCarryNewCookiesAndKeepMethod(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/":
			http.SetCookie(w, &http.Cookie{Name: "who", Value: "new", Path: "/"})
			http.Redirect(w, r, "/me/", http.StatusFound)
		case "/temporary/":
			http.Redirect(w, r, "/me/", http.StatusTemporaryRedirect)
		default:
			value := ""
			if cookie, err := r.Cookie("who"); err == nil {
				value = cookie.Value
			}
			body, _ := io.ReadAll(r.Body)
			_, _ = io.WriteString(w, r.Method+" "+value+" "+string(body))
		}
	})
	client := New(handler)
	client.FollowRedirects = true
	client.SetCookie(&http.Cookie{Name: "who", Value: "old", Path: "/"})
	// The login runs first: the second request reuses its cookie.
	for _, step := range [][2]string{{"/login/", "GET new "}, {"/temporary/", "POST new a=1"}} {
		path, want := step[0], step[1]
		response, err := client.Post(path, url.Values{"a": {"1"}})
		if err != nil || response.Text() != want {
			t.Errorf("%s = %q, %v; want %q", path, response.Text(), err, want)
		}
	}
}
