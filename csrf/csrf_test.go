package csrf

import (
	"bytes"
	"mime/multipart"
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
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = Token(r)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	cookies := recorder.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("cookies = %+v", cookies)
	}
}

func TestProtectAcceptsMultipartFormToken(t *testing.T) {
	var seenToken string
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = Token(r)
		_, _ = w.Write([]byte("ok"))
	}))

	get := httptest.NewRequest(http.MethodGet, "/", nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, get)
	cookie := getRecorder.Result().Cookies()[0]

	post := func(token string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if token != "" {
			if err := writer.WriteField(FormField, token); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.WriteField("title", "upload"); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/", &body)
		request.Header.Set("Content-Type", writer.FormDataContentType())
		request.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	if recorder := post(cookie.Value); recorder.Code != http.StatusOK {
		t.Fatalf("valid multipart token status = %d", recorder.Code)
	}
	if seenToken != cookie.Value {
		t.Errorf("context token = %q, cookie = %q", seenToken, cookie.Value)
	}
	if recorder := post(""); recorder.Code != http.StatusForbidden {
		t.Errorf("missing multipart token status = %d", recorder.Code)
	}
	if recorder := post("wrong"); recorder.Code != http.StatusForbidden {
		t.Errorf("wrong multipart token status = %d", recorder.Code)
	}
}

func TestProtectWithExempt(t *testing.T) {
	handler := ProtectWithExempt(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}), func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/api/")
	})
	api := httptest.NewRequest(http.MethodPost, "/api/token/", nil)
	apiRecorder := httptest.NewRecorder()
	handler.ServeHTTP(apiRecorder, api)
	if apiRecorder.Code != http.StatusOK {
		t.Fatalf("exempt POST status = %d", apiRecorder.Code)
	}
	web := httptest.NewRequest(http.MethodPost, "/admin/", nil)
	webRecorder := httptest.NewRecorder()
	handler.ServeHTTP(webRecorder, web)
	if webRecorder.Code != http.StatusForbidden {
		t.Fatalf("non-exempt POST status = %d", webRecorder.Code)
	}
}

func TestProtectJSONRequiresHeaderToken(t *testing.T) {
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = Token(r)
		_, _ = w.Write([]byte("ok"))
	}))
	get := httptest.NewRequest(http.MethodGet, "/", nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, get)
	cookie := getRecorder.Result().Cookies()[0]

	post := func(token string, sendCookie bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/items/", strings.NewReader(`{"title":"x"}`))
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set(HeaderName, token)
		}
		if sendCookie {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if recorder := post(cookie.Value, true); recorder.Code != http.StatusOK {
		t.Fatalf("JSON header token status = %d", recorder.Code)
	}
	if recorder := post("", true); recorder.Code != http.StatusForbidden {
		t.Fatalf("JSON missing header status = %d", recorder.Code)
	}
	if recorder := post("wrong-token", true); recorder.Code != http.StatusForbidden {
		t.Fatalf("JSON wrong header status = %d", recorder.Code)
	}
	if recorder := post(cookie.Value, false); recorder.Code != http.StatusForbidden {
		t.Fatalf("JSON missing cookie status = %d", recorder.Code)
	}
}

func TestProtectDoesNotAcceptQueryToken(t *testing.T) {
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = Token(r)
		_, _ = w.Write([]byte("ok"))
	}))
	get := httptest.NewRequest(http.MethodGet, "/", nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, get)
	cookie := getRecorder.Result().Cookies()[0]

	request := httptest.NewRequest(http.MethodPost, "/?csrfmiddlewaretoken="+cookie.Value, nil)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("query-string CSRF token status = %d, want 403", recorder.Code)
	}
}

func TestProtectOversizedAndMalformedBodies(t *testing.T) {
	handler := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = Token(r)
		_, _ = w.Write([]byte("ok"))
	}))
	get := httptest.NewRequest(http.MethodGet, "/", nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, get)
	cookie := getRecorder.Result().Cookies()[0]

	// A multipart form larger than the body limit must be reported as 413,
	// not as a CSRF verification failure.
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField(FormField, cookie.Value); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("attachment", "large.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("x"), 4096)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	request.Body = http.MaxBytesReader(recorder, request.Body, 512)
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized multipart status = %d, want 413", recorder.Code)
	}

	malformed := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("not-a-multipart-body"))
	malformed.Header.Set("Content-Type", "multipart/form-data; boundary=missing")
	malformed.AddCookie(cookie)
	malformedRecorder := httptest.NewRecorder()
	handler.ServeHTTP(malformedRecorder, malformed)
	if malformedRecorder.Code != http.StatusBadRequest {
		t.Fatalf("malformed multipart status = %d, want 400", malformedRecorder.Code)
	}

	formBody := strings.NewReader(FormField + "=" + strings.Repeat("x", 2048))
	largeForm := httptest.NewRequest(http.MethodPost, "/", formBody)
	largeForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	largeForm.AddCookie(cookie)
	largeRecorder := httptest.NewRecorder()
	largeForm.Body = http.MaxBytesReader(largeRecorder, largeForm.Body, 128)
	handler.ServeHTTP(largeRecorder, largeForm)
	if largeRecorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized urlencoded status = %d, want 413", largeRecorder.Code)
	}
}

func TestProtectLazyCookieOnlyWhenTokenUsed(t *testing.T) {
	public := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("public"))
	}))
	recorder := httptest.NewRecorder()
	public.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if len(recorder.Result().Cookies()) != 0 {
		t.Fatalf("public GET set cookies: %v", recorder.Result().Cookies())
	}
	if recorder.Header().Get("Vary") != "" {
		t.Fatalf("public GET set Vary: %q", recorder.Header().Get("Vary"))
	}

	formPage := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := Token(r)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<input type="hidden" name="csrfmiddlewaretoken" value="` + token + `">`))
	}))
	recorder = httptest.NewRecorder()
	formPage.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/form", nil))
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != CookieName || cookies[0].Value == "" {
		t.Fatalf("form GET cookies = %+v", cookies)
	}
	if !strings.Contains(recorder.Body.String(), cookies[0].Value) {
		t.Fatal("form token did not match cookie")
	}

	streaming := Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = Token(r)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: one\n\n"))
		w.(http.Flusher).Flush()
	}))
	recorder = httptest.NewRecorder()
	streaming.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/events", nil))
	if len(recorder.Result().Cookies()) != 1 {
		t.Fatalf("streaming lazy token did not set cookie before flush: %v", recorder.Header())
	}
}
