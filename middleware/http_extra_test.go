package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGZipCompressesAndNegotiates(t *testing.T) {
	handler := GZip{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, strings.Repeat("Foundry admin ", 100))
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Accept-Encoding", "br, gzip;q=0.8")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q", recorder.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(recorder.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary = %q", recorder.Header().Get("Vary"))
	}
	if recorder.Header().Get("Content-Length") != "" {
		t.Fatalf("compressed response kept Content-Length = %q", recorder.Header().Get("Content-Length"))
	}
	reader, err := gzip.NewReader(recorder.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != len(strings.Repeat("Foundry admin ", 100)) {
		t.Fatalf("decompressed length = %d", len(body))
	}

	// Clients that do not accept gzip get the identity response.
	plain := httptest.NewRecorder()
	handler.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, "/", nil))
	if plain.Header().Get("Content-Encoding") != "" || !strings.Contains(plain.Body.String(), "Foundry admin") {
		t.Fatalf("uncompressed response encoding=%q body=%q", plain.Header().Get("Content-Encoding"), plain.Body.String())
	}

	// Pre-encoded responses are not double compressed.
	encoded := GZip{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, strings.Repeat("x", 1000))
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	encoded.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("double compression encoding = %q", rec.Header().Get("Content-Encoding"))
	}
}

func TestGZipSkipsStreamingAndUpgrades(t *testing.T) {
	called := false
	handler := GZip{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
	}))
	request := httptest.NewRequest(http.MethodGet, "/events", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	request.Header.Set("Accept", "text/event-stream")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if !called || recorder.Header().Get("Content-Encoding") != "" || recorder.Body.String() != "data: one\n\n" {
		t.Fatalf("stream response compressed: encoding=%q body=%q", recorder.Header().Get("Content-Encoding"), recorder.Body.String())
	}
}

func TestConditionalETagAndIfModifiedSince(t *testing.T) {
	body := "conditional response body"
	lastModified := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	handler := Conditional{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Last-Modified", lastModified.Format(http.TimeFormat))
		_, _ = io.WriteString(w, body)
	}))
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/", nil))
	etag := first.Header().Get("ETag")
	if etag == "" || first.Code != http.StatusOK || first.Body.String() != body {
		t.Fatalf("first response code=%d etag=%q body=%q", first.Code, etag, first.Body.String())
	}
	if first.Header().Get("Content-Length") == "" {
		t.Fatal("missing Content-Length on conditional response")
	}

	notModified := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("If-None-Match", etag)
	handler.ServeHTTP(notModified, request)
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 || notModified.Header().Get("ETag") != etag {
		t.Fatalf("If-None-Match code=%d body=%q etag=%q", notModified.Code, notModified.Body.String(), notModified.Header().Get("ETag"))
	}

	byDate := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("If-Modified-Since", lastModified.Add(time.Minute).Format(http.TimeFormat))
	handler.ServeHTTP(byDate, request)
	if byDate.Code != http.StatusNotModified {
		t.Fatalf("If-Modified-Since code=%d", byDate.Code)
	}

	mismatch := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("If-None-Match", `"other"`)
	handler.ServeHTTP(mismatch, request)
	if mismatch.Code != http.StatusOK || mismatch.Body.String() != body {
		t.Fatalf("mismatched etag code=%d body=%q", mismatch.Code, mismatch.Body.String())
	}
}

func TestCommonAppendSlashAndPrependWWW(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "admin")
	})
	mux.HandleFunc("/stream/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "stream")
	})
	handler := Common{}.Process(mux)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/admin?x=1", nil))
	if recorder.Code != http.StatusMovedPermanently || recorder.Header().Get("Location") != "/admin/?x=1" {
		t.Fatalf("append slash = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	// Existing routes still work unchanged.
	existing := httptest.NewRecorder()
	handler.ServeHTTP(existing, httptest.NewRequest(http.MethodGet, "/admin/", nil))
	if existing.Code != http.StatusOK || existing.Body.String() != "admin" {
		t.Fatalf("normal route = %d %q", existing.Code, existing.Body.String())
	}
	// Non-404 slashless routes are passed through with their body.
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if missing.Code != http.StatusMovedPermanently || missing.Header().Get("Location") != "/missing/" {
		t.Fatalf("missing slash redirect = %d %q", missing.Code, missing.Header().Get("Location"))
	}

	www := Common{PrependWWW: true}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://example.com/hello", nil)
	www.ServeHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "http://www.example.com/hello" {
		t.Fatalf("prepend www = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCommonLargeSlashlessResponseIsNotTruncated(t *testing.T) {
	payload := strings.Repeat("x", 2<<20)
	handler := Common{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/large", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("large slashless status = %d", recorder.Code)
	}
	if recorder.Body.Len() != len(payload) {
		t.Fatalf("large slashless body length = %d, want %d", recorder.Body.Len(), len(payload))
	}
}

func TestGZipPoolIsConcurrentSafe(t *testing.T) {
	handler := GZip{Level: gzip.BestSpeed}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, strings.Repeat("pooled gzip body ", 200))
	}))
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				handler.ServeHTTP(rec, req)
				reader, err := gzip.NewReader(rec.Body)
				if err != nil {
					errs <- err.Error()
					return
				}
				body, err := io.ReadAll(reader)
				_ = reader.Close()
				if err != nil || len(body) != len(strings.Repeat("pooled gzip body ", 200)) {
					errs <- "invalid compressed response"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
}

func TestGZipPoolSizeIsBounded(t *testing.T) {
	if got := (GZip{}).writerPoolSize(); got != defaultGZipPoolSize {
		t.Fatalf("default pool size = %d, want %d", got, defaultGZipPoolSize)
	}
	if got := (GZip{PoolSize: 3}).writerPoolSize(); got != 3 {
		t.Fatalf("configured pool size = %d, want 3", got)
	}
	if got := (GZip{PoolSize: -1}).writerPoolSize(); got != -1 {
		t.Fatalf("disabled pool size = %d, want -1", got)
	}
	handler := GZip{Level: gzip.BestSpeed, PoolSize: 2}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, strings.Repeat("bounded pool ", 100))
	}))
	var wg sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				handler.ServeHTTP(rec, req)
				reader, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Errorf("gzip reader: %v", err)
					return
				}
				body, err := io.ReadAll(reader)
				_ = reader.Close()
				if err != nil || len(body) != len(strings.Repeat("bounded pool ", 100)) {
					t.Errorf("invalid compressed response len=%d err=%v", len(body), err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
