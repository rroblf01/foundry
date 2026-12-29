package testclient

import (
	"fmt"
	"net/http"
	"testing"
)

func TestQueryStringInPath(t *testing.T) {
	client := New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s|%s", r.URL.Path, r.URL.RawQuery)
	}))
	response, err := client.Get("/search?q=a+b&page=2#top")
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Text(); got != "/search|q=a+b&page=2" {
		t.Fatalf("got %q", got)
	}
}
