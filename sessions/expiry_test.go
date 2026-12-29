package sessions

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSetExpiry(t *testing.T) {
	manager := NewCookieManager("secret")
	for _, test := range []struct {
		age  time.Duration
		want int
	}{{time.Hour, 3600}, {0, 0}, {-1, int((30 * 24 * time.Hour).Seconds())}} {
		recorder := httptest.NewRecorder()
		manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session := FromContext(r)
			session.Set("a", 1)
			session.SetExpiry(test.age)
		})).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
		cookies := recorder.Result().Cookies()
		if len(cookies) != 1 || cookies[0].MaxAge != test.want {
			t.Errorf("SetExpiry(%v): cookies = %v", test.age, cookies)
		}
	}
}
