package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestGZipPreservesNonSuccessStatus(t *testing.T) {
	for _, status := range []int{http.StatusCreated, http.StatusNotFound, http.StatusInternalServerError} {
		handler := GZip{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(strings.Repeat("gzip status body ", 100)))
		}))
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Accept-Encoding", "gzip")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Fatalf("status = %d, want %d", recorder.Code, status)
		}
		if recorder.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("status %d Content-Encoding = %q", status, recorder.Header().Get("Content-Encoding"))
		}
	}
}

func TestCacheMiddlewareSkipsAuthenticatedRequests(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var counter int
	handler := CacheMiddleware{Backend: backend, Timeout: time.Minute}.Process(cachedHandler(&counter, http.StatusOK))
	for _, header := range []string{"Cookie", "Authorization"} {
		counter = 0
		for i := 0; i < 2; i++ {
			request := httptest.NewRequest(http.MethodGet, "http://example.com/private", nil)
			if header == "Cookie" {
				request.Header.Set("Cookie", "sessionid=secret")
			} else {
				request.Header.Set("Authorization", "Bearer secret")
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
		}
		if counter != 2 {
			t.Fatalf("%s request was cached: handler calls = %d", header, counter)
		}
	}
}
