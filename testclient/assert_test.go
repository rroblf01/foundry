package testclient

import (
	"fmt"
	"net/http"
	"testing"
)

type failures []string

func (f *failures) Helper() {}
func (f *failures) Errorf(format string, args ...any) {
	*f = append(*f, fmt.Sprintf(format, args...))
}

func TestAssertions(t *testing.T) {
	client := New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new?x=1", http.StatusFound)
			return
		}
		fmt.Fprint(w, "hello world")
	}))
	page, err := client.Get("/")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := client.Get("/old")
	if err != nil {
		t.Fatal(err)
	}
	page.AssertContains(t, "hello")
	page.AssertNotContains(t, "bye")
	page.AssertStatus(t, http.StatusOK)
	moved.AssertRedirects(t, "/new?x=1")
	moved.AssertRedirects(t, "http://testserver/new?x=1")

	var failed failures
	page.AssertContains(&failed, "bye")
	page.AssertNotContains(&failed, "hello")
	page.AssertRedirects(&failed, "/new")
	moved.AssertRedirects(&failed, "/other")
	if len(failed) != 4 {
		t.Fatalf("failures = %q", failed)
	}
}
