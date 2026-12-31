package notfound

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFallbackReplaysNotFoundAndHijacks(t *testing.T) {
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upgrade" {
			http.Error(w, "missing", http.StatusNotFound)
			return
		}
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = buffer.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
		_ = buffer.Flush()
	})
	server := httptest.NewServer(Fallback(app, func(http.ResponseWriter, *http.Request) bool { return false }))
	defer server.Close()
	for path, want := range map[string]string{"/upgrade": "200 ok", "/x": "404 missing\n"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if got := response.Status[:4] + string(body); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}
