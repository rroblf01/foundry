package web

import (
	"bufio"
	"io"
	"net"
	"net/http"
)

// WrapResponseWriter preserves optional ResponseWriter capabilities of source
// while forwarding to w. It is useful for middleware wrappers that intercept
// writes but must keep Hijacker, Pusher, Flusher and ReaderFrom available to
// handlers.
func WrapResponseWriter(w http.ResponseWriter) http.ResponseWriter {
	return WrapResponseWriterFor(w, w)
}

// WrapResponseWriterFor wraps w and takes the optional capabilities it lacks
// from source. Capabilities implemented by w itself take precedence.
func WrapResponseWriterFor(w, source http.ResponseWriter) http.ResponseWriter {
	if w == nil {
		return nil
	}
	if source == nil || source == w {
		return w
	}
	var hijacker http.Hijacker
	if h, ok := w.(http.Hijacker); ok {
		hijacker = h
	} else if h, ok := source.(http.Hijacker); ok {
		hijacker = h
	}
	var pusher http.Pusher
	if p, ok := w.(http.Pusher); ok {
		pusher = p
	} else if p, ok := source.(http.Pusher); ok {
		pusher = p
	}
	var flusher http.Flusher
	if f, ok := w.(http.Flusher); ok {
		flusher = f
	} else if f, ok := source.(http.Flusher); ok {
		flusher = f
	}
	var readerFrom io.ReaderFrom
	if r, ok := w.(io.ReaderFrom); ok {
		readerFrom = r
	} else if r, ok := source.(io.ReaderFrom); ok {
		readerFrom = r
	}
	unionMask, missingMask := 0, 0
	_, wHijack := w.(http.Hijacker)
	_, wPush := w.(http.Pusher)
	_, wFlush := w.(http.Flusher)
	_, wReadFrom := w.(io.ReaderFrom)
	if hijacker != nil {
		unionMask |= 1
		if !wHijack {
			missingMask |= 1
		}
	}
	if pusher != nil {
		unionMask |= 2
		if !wPush {
			missingMask |= 2
		}
	}
	if flusher != nil {
		unionMask |= 4
		if !wFlush {
			missingMask |= 4
		}
	}
	if readerFrom != nil {
		unionMask |= 8
		if !wReadFrom {
			missingMask |= 8
		}
	}
	if missingMask == 0 {
		return w
	}
	if hijacker == nil {
		hijacker = noHijacker{}
	}
	if pusher == nil {
		pusher = noPusher{}
	}
	if flusher == nil {
		flusher = noFlusher{}
	}
	if readerFrom == nil {
		readerFrom = noReaderFrom{}
	}
	return buildWrappedWriter(w, hijacker, pusher, flusher, readerFrom, unionMask)
}

type wrappedBase struct{ http.ResponseWriter }

func (b wrappedBase) Unwrap() http.ResponseWriter { return b.ResponseWriter }

type noHijacker struct{}
type noPusher struct{}
type noFlusher struct{}
type noReaderFrom struct{}

func (noHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, http.ErrNotSupported
}
func (noPusher) Push(string, *http.PushOptions) error { return http.ErrNotSupported }
func (noFlusher) Flush()                              {}
func (noReaderFrom) ReadFrom(io.Reader) (int64, error) {
	return 0, http.ErrNotSupported
}

type hijackWriter struct {
	wrappedBase
	http.Hijacker
}
type pushWriter struct {
	wrappedBase
	http.Pusher
}
type flushWriter struct {
	wrappedBase
	http.Flusher
}
type readFromWriter struct {
	wrappedBase
	io.ReaderFrom
}
type hijackPushWriter struct {
	wrappedBase
	http.Hijacker
	http.Pusher
}
type hijackFlushWriter struct {
	wrappedBase
	http.Hijacker
	http.Flusher
}
type hijackReadFromWriter struct {
	wrappedBase
	http.Hijacker
	io.ReaderFrom
}
type pushFlushWriter struct {
	wrappedBase
	http.Pusher
	http.Flusher
}
type pushReadFromWriter struct {
	wrappedBase
	http.Pusher
	io.ReaderFrom
}
type flushReadFromWriter struct {
	wrappedBase
	http.Flusher
	io.ReaderFrom
}
type hijackPushFlushWriter struct {
	wrappedBase
	http.Hijacker
	http.Pusher
	http.Flusher
}
type hijackPushReadFromWriter struct {
	wrappedBase
	http.Hijacker
	http.Pusher
	io.ReaderFrom
}
type hijackFlushReadFromWriter struct {
	wrappedBase
	http.Hijacker
	http.Flusher
	io.ReaderFrom
}
type pushFlushReadFromWriter struct {
	wrappedBase
	http.Pusher
	http.Flusher
	io.ReaderFrom
}
type allCapabilityWriter struct {
	wrappedBase
	http.Hijacker
	http.Pusher
	http.Flusher
	io.ReaderFrom
}

func buildWrappedWriter(w http.ResponseWriter, h http.Hijacker, p http.Pusher, f http.Flusher, rf io.ReaderFrom, mask int) http.ResponseWriter {
	base := wrappedBase{ResponseWriter: w}
	switch mask {
	case 1:
		return hijackWriter{base, h}
	case 2:
		return pushWriter{base, p}
	case 4:
		return flushWriter{base, f}
	case 8:
		return readFromWriter{base, rf}
	case 3:
		return hijackPushWriter{base, h, p}
	case 5:
		return hijackFlushWriter{base, h, f}
	case 9:
		return hijackReadFromWriter{base, h, rf}
	case 6:
		return pushFlushWriter{base, p, f}
	case 10:
		return pushReadFromWriter{base, p, rf}
	case 12:
		return flushReadFromWriter{base, f, rf}
	case 7:
		return hijackPushFlushWriter{base, h, p, f}
	case 11:
		return hijackPushReadFromWriter{base, h, p, rf}
	case 13:
		return hijackFlushReadFromWriter{base, h, f, rf}
	case 14:
		return pushFlushReadFromWriter{base, p, f, rf}
	case 15:
		return allCapabilityWriter{base, h, p, f, rf}
	}
	return w
}
