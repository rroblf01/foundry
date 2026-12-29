package csrf

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRotateSendsANewCookie(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.AddCookie(&http.Cookie{Name: CookieName, Value: "old"})
	recorder := httptest.NewRecorder()
	Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Rotate(r)
		if Token(r) == "old" {
			t.Error("token was not replaced")
		}
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(recorder, request)
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value == "old" || cookies[0].Value == "" {
		t.Fatalf("cookies = %v", cookies)
	}
}
