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

func TestMessagesFlow(t *testing.T) {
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
	manager := sessions.NewManager(store)

	mux := http.NewServeMux()
	mux.HandleFunc("/add", func(w http.ResponseWriter, r *http.Request) {
		Add(r, Info, "one")
		Add(r, Success, "two")
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		for _, message := range Get(r) {
			fmt.Fprintf(w, "%s:%s;", message.Level, message.Text)
		}
	})
	handler := manager.Middleware(Middleware(mux))

	add := httptest.NewRequest(http.MethodPost, "/add", nil)
	addRecorder := httptest.NewRecorder()
	handler.ServeHTTP(addRecorder, add)
	if addRecorder.Body.String() != "ok" {
		t.Fatalf("add = %q", addRecorder.Body.String())
	}
	var cookie *http.Cookie
	for _, candidate := range addRecorder.Result().Cookies() {
		if candidate.Name == "sessionid" && candidate.Value != "" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie after adding messages")
	}

	show := httptest.NewRequest(http.MethodGet, "/show", nil)
	show.AddCookie(cookie)
	showRecorder := httptest.NewRecorder()
	handler.ServeHTTP(showRecorder, show)
	if showRecorder.Body.String() != "info:one;success:two;" {
		t.Fatalf("show = %q", showRecorder.Body.String())
	}

	again := httptest.NewRequest(http.MethodGet, "/show", nil)
	again.AddCookie(cookie)
	againRecorder := httptest.NewRecorder()
	handler.ServeHTTP(againRecorder, again)
	if againRecorder.Body.String() != "" {
		t.Errorf("messages were not consumed: %q", againRecorder.Body.String())
	}
}

func TestWithoutMiddleware(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	Add(request, Error, "ignored")
	if got := Get(request); len(got) != 0 {
		t.Errorf("messages = %v", got)
	}
}
