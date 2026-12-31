package sessions

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFlushStreamsWithoutEventStreamAccept(t *testing.T) {
	release := make(chan struct{})
	handler := NewCookieManager("secret").Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		FromContext(r).Set("k", "v")
		_, _ = io.WriteString(w, "first\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "second\n")
	}))
	server := httptest.NewServer(handler)
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	first := make([]byte, 6)
	if _, err := io.ReadFull(response.Body, first); err != nil || string(first) != "first\n" {
		t.Fatalf("first chunk = %q, %v", first, err)
	}
	close(release)
	rest, err := io.ReadAll(response.Body)
	if err != nil || string(rest) != "second\n" {
		t.Fatalf("rest = %q, %v", rest, err)
	}
	if len(response.Cookies()) != 1 {
		t.Fatalf("cookies = %v", response.Cookies())
	}
}
