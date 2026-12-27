package web

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type capabilityWriter struct {
	http.ResponseWriter
	hijacked bool
	pushed   string
	readFrom bool
}

func (w *capabilityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("hijack test")
}

func (w *capabilityWriter) Push(target string, _ *http.PushOptions) error {
	w.pushed = target
	return nil
}

func (w *capabilityWriter) ReadFrom(reader io.Reader) (int64, error) {
	w.readFrom = true
	return io.Copy(w.ResponseWriter, reader)
}

func TestRouterPreservesOptionalWriterInterfaces(t *testing.T) {
	writer := &capabilityWriter{ResponseWriter: httptest.NewRecorder()}
	router := Patterns(Path("/", func(w http.ResponseWriter, r *Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("Hijacker missing")
		}
		pusher, ok := w.(http.Pusher)
		if !ok {
			t.Error("Pusher missing")
		}
		readerFrom, ok := w.(io.ReaderFrom)
		if !ok {
			t.Error("ReaderFrom missing")
		}
		if hijacker != nil {
			if _, _, err := hijacker.Hijack(); err == nil {
				t.Error("Hijack did not forward")
			}
		}
		if pusher != nil {
			if err := pusher.Push("/style.css", nil); err != nil {
				t.Error(err)
			}
		}
		if readerFrom != nil {
			if _, err := readerFrom.ReadFrom(strings.NewReader("streamed")); err != nil {
				t.Error(err)
			}
		}
	}))
	router.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
	if !writer.hijacked || writer.pushed != "/style.css" || !writer.readFrom {
		t.Fatalf("capabilities = hijack:%v push:%q readFrom:%v", writer.hijacked, writer.pushed, writer.readFrom)
	}
	if recorder, ok := writer.ResponseWriter.(*httptest.ResponseRecorder); ok && recorder.Body.String() != "streamed" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestWrapResponseWriterDoesNotInventCapabilities(t *testing.T) {
	recorder := httptest.NewRecorder()
	wrapped := WrapResponseWriter(recorder)
	if _, ok := wrapped.(http.Hijacker); ok {
		t.Error("Hijacker invented")
	}
	if _, ok := wrapped.(http.Pusher); ok {
		t.Error("Pusher invented")
	}
}

type hijackCaptureWriter struct {
	http.ResponseWriter
	hijacked bool
}

func (w *hijackCaptureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("wrapped hijack")
}

func TestWrapResponseWriterForPrefersWrappedCapabilities(t *testing.T) {
	source := &capabilityWriter{ResponseWriter: httptest.NewRecorder()}
	wrapped := &hijackCaptureWriter{ResponseWriter: httptest.NewRecorder()}

	hijacker, ok := WrapResponseWriterFor(wrapped, source).(http.Hijacker)
	if !ok {
		t.Fatal("Hijacker missing")
	}
	if _, _, err := hijacker.Hijack(); err == nil || !strings.Contains(err.Error(), "wrapped hijack") {
		t.Fatalf("Hijack error = %v, want wrapped hijack", err)
	}
	if !wrapped.hijacked {
		t.Fatal("wrapped writer did not intercept Hijack")
	}
	if source.hijacked {
		t.Fatal("source writer was hijacked directly")
	}
}

type plainWriter struct{ http.ResponseWriter }

type flushReadWriter struct {
	http.ResponseWriter
	flushed  bool
	readFrom bool
}

func (w *flushReadWriter) Flush() { w.flushed = true }
func (w *flushReadWriter) ReadFrom(reader io.Reader) (int64, error) {
	w.readFrom = true
	return io.Copy(w.ResponseWriter, reader)
}

func TestWrapResponseWriterForPreservesFlusherAndReaderFrom(t *testing.T) {
	source := &flushReadWriter{ResponseWriter: httptest.NewRecorder()}
	wrapped := WrapResponseWriterFor(&plainWriter{ResponseWriter: httptest.NewRecorder()}, source)
	if _, ok := wrapped.(http.Hijacker); ok {
		t.Fatal("Hijacker was invented")
	}
	if _, ok := wrapped.(http.Pusher); ok {
		t.Fatal("Pusher was invented")
	}
	flusher, ok := wrapped.(http.Flusher)
	if !ok {
		t.Fatal("Flusher was not preserved")
	}
	flusher.Flush()
	if !source.flushed {
		t.Fatal("Flush did not reach source")
	}
	readerFrom, ok := wrapped.(io.ReaderFrom)
	if !ok {
		t.Fatal("ReaderFrom was not preserved")
	}
	if _, err := readerFrom.ReadFrom(strings.NewReader("streamed")); err != nil {
		t.Fatal(err)
	}
	if !source.readFrom {
		t.Fatal("ReadFrom did not reach source")
	}
}
