package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestIDAndAccessLog(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var seenID string
	handler := RequestID{}.Process(AccessLog{Logger: logger}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenID = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	})))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/hello", nil)
	request.Header.Set("X-Request-ID", "abc123")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated || recorder.Header().Get("X-Request-ID") != "abc123" {
		t.Fatalf("response = %d, id = %q", recorder.Code, recorder.Header().Get("X-Request-ID"))
	}
	if seenID != "abc123" {
		t.Fatalf("context id = %q", seenID)
	}
	logged := buffer.String()
	for _, want := range []string{"http request", "path=/hello", "status=201", "request_id=abc123"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log missing %q: %s", want, logged)
		}
	}
}

func TestRequestIDGeneratesWhenMissing(t *testing.T) {
	handler := RequestID{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RequestIDFromContext(r.Context()) == "" {
			t.Error("missing generated request id")
		}
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if id := recorder.Header().Get("X-Request-ID"); len(id) != 32 {
		t.Fatalf("generated id = %q", id)
	}
}
