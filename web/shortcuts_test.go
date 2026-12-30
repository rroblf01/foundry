package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestFileResponseAndRouterRedirect(t *testing.T) {
	ok := func(w http.ResponseWriter, r *Request) {}
	call := func(handler Handler) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler(recorder, &Request{Request: httptest.NewRequest("GET", "/", nil)})
		return recorder
	}
	download := call(func(w http.ResponseWriter, r *Request) {
		FileResponse(w, r, "../a b.csv", strings.NewReader("x,y"), true)
	})
	if download.Body.String() != "x,y" || download.Header().Get("Content-Disposition") != `attachment; filename="a b.csv"` {
		t.Errorf("download = %v %q", download.Header(), download.Body.String())
	}
	router := Patterns(Path("/p/<int:id>/", ok, "p"))
	redirect := call(func(w http.ResponseWriter, r *Request) { router.Redirect(w, r, "p", 3) })
	if redirect.Code != 302 || redirect.Header().Get("Location") != "/p/3/" {
		t.Errorf("redirect = %d %q", redirect.Code, redirect.Header().Get("Location"))
	}
}

func TestSignedCookie(t *testing.T) {
	if err := conf.Configure(conf.Settings{
		SecretKey: strings.Repeat("k", 40), Debug: true,
		Databases: map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conf.Reset)
	recorder := httptest.NewRecorder()
	if err := SetSignedCookie(recorder, http.Cookie{Name: "cart", Value: "7"}, "shop"); err != nil {
		t.Fatal(err)
	}
	request := &Request{Request: httptest.NewRequest("GET", "/", nil)}
	request.AddCookie(recorder.Result().Cookies()[0])
	if value, err := request.SignedCookie("cart", "shop", time.Hour); err != nil || value != "7" {
		t.Fatalf("SignedCookie = %q, %v", value, err)
	}
	if _, err := request.SignedCookie("cart", "other", 0); err == nil {
		t.Fatal("accepted another salt")
	}
}
