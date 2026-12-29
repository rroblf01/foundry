package messages

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/sessions"
)

func TestUnreadMessagesAccumulate(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/add", func(w http.ResponseWriter, r *http.Request) {
		Add(r, Info, r.URL.Query().Get("text"))
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		Add(r, Info, "now")
		for range 2 {
			for _, message := range Get(r) {
				fmt.Fprintf(w, "%s;", message.Text)
			}
		}
	})
	handler := sessions.NewManager(store).Middleware(Middleware(mux))

	var cookie *http.Cookie
	request := func(path string) string {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		for _, candidate := range w.Result().Cookies() {
			if candidate.Name == "sessionid" && candidate.Value != "" {
				cookie = candidate
			}
		}
		return w.Body.String()
	}
	request("/add?text=first")
	request("/add?text=second")
	if got, want := request("/show"), "first;second;now;first;second;now;"; got != want {
		t.Fatalf("show = %q, want %q", got, want)
	}
	if got, want := request("/show"), "now;now;"; got != want {
		t.Fatalf("messages were not consumed: %q", got)
	}
}
