package csrf

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProtect(t *testing.T) {
	var seenToken string
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = Token(r)
		w.Write([]byte("ok"))
	}))

	get := httptest.NewRequest(http.MethodGet, "/", nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, get)
	if getRecorder.Code != http.StatusOK {
		t.Fatalf("GET status = %d", getRecorder.Code)
	}
	cookies := getRecorder.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("GET did not set a CSRF cookie")
	}
	cookie := cookies[0]
	if cookie.Name != CookieName || cookie.Value == "" {
		t.Fatalf("cookie = %+v", cookie)
	}
	if seenToken != cookie.Value {
		t.Errorf("context token = %q, cookie = %q", seenToken, cookie.Value)
	}

	post := func(token string, useHeader bool) *httptest.ResponseRecorder {
		form := url.Values{}
		headers := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
		if useHeader {
			headers.Set(HeaderName, token)
		} else {
			form.Set(FormField, token)
		}
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		request.Header = headers
		request.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if recorder := post(cookie.Value, false); recorder.Code != http.StatusOK {
		t.Errorf("valid form token status = %d", recorder.Code)
	}
	if recorder := post(cookie.Value, true); recorder.Code != http.StatusOK {
		t.Errorf("valid header token status = %d", recorder.Code)
	}
	if recorder := post("wrong", false); recorder.Code != http.StatusForbidden {
		t.Errorf("wrong token status = %d", recorder.Code)
	}
	if recorder := post("", false); recorder.Code != http.StatusForbidden {
		t.Errorf("missing token status = %d", recorder.Code)
	}

	postWithoutCookie := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(FormField+"="+cookie.Value))
	postWithoutCookie.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, postWithoutCookie)
	if recorder.Code != http.StatusForbidden {
		t.Errorf("missing cookie status = %d", recorder.Code)
	}

	head := httptest.NewRequest(http.MethodHead, "/", nil)
	headRecorder := httptest.NewRecorder()
	handler.ServeHTTP(headRecorder, head)
	if headRecorder.Code != http.StatusOK {
		t.Errorf("HEAD status = %d", headRecorder.Code)
	}
}

func TestGenerate(t *testing.T) {
	first, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if first == second || len(first) < 32 {
		t.Errorf("tokens = %q, %q", first, second)
	}
}

func TestSetSecureForcesCookieAttribute(t *testing.T) {
	SetSecure(true)
	defer SetSecure(false)
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	cookies := recorder.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("cookies = %+v", cookies)
	}
}
