package email

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/web"
)

func TestServerErrorsAreMailedToAdmins(t *testing.T) {
	previous := DefaultBackend
	box := &LocmemBackend{}
	DefaultBackend = box
	defer func() { DefaultBackend = previous; conf.Reset() }()
	settings := conf.Settings{
		SecretKey: "0123456789012345678901234567890123", Admins: []string{"ops@example.com"},
		Databases: map[string]conf.Database{"default": {Engine: "sqlite", Name: "x.db"}},
	}
	if err := conf.Configure(settings); err != nil {
		t.Fatal(err)
	}
	router := web.Patterns(web.Path("boom/", func(http.ResponseWriter, *web.Request) { panic("kaboom") }))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest("GET", "/boom/?token=secret", nil))
	web.ServerError(httptest.NewRecorder(), nil, errors.New("db down"))
	deadline := time.Now().Add(2 * time.Second)
	for len(box.Messages()) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	messages := box.Messages()
	if recorder.Code != 500 || len(messages) != 2 {
		t.Fatalf("status %d, %d messages", recorder.Code, len(messages))
	}
	all := messages[0].Subject + messages[0].Text + messages[1].Subject + messages[1].Text
	for _, want := range []string{"ERROR: GET /boom/", "kaboom", "db down"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(all, "secret") {
		t.Error("the query string leaked into the report")
	}
}
