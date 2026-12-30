package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommonDoesNotBufferFlushedResponses(t *testing.T) {
	recorder := httptest.NewRecorder()
	handler := Common{}.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data: 1\n\n"))
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("response is not a Flusher")
		}
		flusher.Flush()
		if recorder.Body.String() != "data: 1\n\n" || !recorder.Flushed {
			t.Fatalf("not flushed: %q", recorder.Body.String())
		}
	}))
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/events", nil))
}
