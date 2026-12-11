package web

import (
	"bufio"
	"io"
	"net"
	"net/http"
)

// WrapResponseWriter preserves optional ResponseWriter capabilities of source
// while forwarding to w. It is useful for middleware wrappers that intercept
// writes but must keep Hijacker and Pusher available to handlers.
func WrapResponseWriter(w http.ResponseWriter) http.ResponseWriter {
	return WrapResponseWriterFor(w, w)
}

// WrapResponseWriterFor wraps w and takes the optional capabilities to expose
// from source. It is used when w intercepts writes but source is the real
// underlying writer.
func WrapResponseWriterFor(w, source http.ResponseWriter) http.ResponseWriter {
	if w == nil {
		return nil
	}
	if source == nil {
		return w
	}
	_, hijack := source.(http.Hijacker)
	_, push := source.(http.Pusher)
	switch {
	case hijack && push:
		return &hijackPushWriter{ResponseWriter: w, hijacker: source.(http.Hijacker), pusher: source.(http.Pusher)}
	case hijack:
		return &hijackWriter{ResponseWriter: w, hijacker: source.(http.Hijacker)}
	case push:
		return &pushWriter{ResponseWriter: w, pusher: source.(http.Pusher)}
	default:
		return w
	}
}

type hijackWriter struct {
	http.ResponseWriter
	hijacker http.Hijacker
}

func (w *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.hijacker.Hijack()
}

func (w *hijackWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *hijackWriter) ReadFrom(reader io.Reader) (int64, error) {
	if source, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, reader)
}

func (w *hijackWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type pushWriter struct {
	http.ResponseWriter
	pusher http.Pusher
}

func (w *pushWriter) Push(target string, options *http.PushOptions) error {
	return w.pusher.Push(target, options)
}

func (w *pushWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *pushWriter) ReadFrom(reader io.Reader) (int64, error) {
	if source, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, reader)
}

func (w *pushWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type hijackPushWriter struct {
	http.ResponseWriter
	hijacker http.Hijacker
	pusher   http.Pusher
}

func (w *hijackPushWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.hijacker.Hijack()
}

func (w *hijackPushWriter) Push(target string, options *http.PushOptions) error {
	return w.pusher.Push(target, options)
}

func (w *hijackPushWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *hijackPushWriter) ReadFrom(reader io.Reader) (int64, error) {
	if source, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, reader)
}

func (w *hijackPushWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
