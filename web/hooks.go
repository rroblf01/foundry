package web

import (
	"bytes"
	"net/http"
)

// HookResponse is a buffered response that middleware hooks may inspect and
// modify before it is sent. It implements http.ResponseWriter.
type HookResponse struct {
	// Status is the HTTP status. Zero means 200.
	Status int
	// Body holds the response bytes and can be replaced or appended to.
	Body bytes.Buffer

	header http.Header
}

// NewHookResponse returns an empty buffered response.
func NewHookResponse() *HookResponse {
	return &HookResponse{header: make(http.Header)}
}

// Header implements http.ResponseWriter.
func (r *HookResponse) Header() http.Header {
	if r.header == nil {
		r.header = make(http.Header)
	}
	return r.header
}

// WriteHeader implements http.ResponseWriter.
func (r *HookResponse) WriteHeader(status int) {
	if r.Status == 0 {
		r.Status = status
	}
}

// Write implements http.ResponseWriter.
func (r *HookResponse) Write(data []byte) (int, error) {
	if r.Status == 0 {
		r.Status = http.StatusOK
	}
	return r.Body.Write(data)
}

// FlushTo copies the buffered response to w.
func (r *HookResponse) FlushTo(w http.ResponseWriter) {
	for key, values := range r.Header() {
		w.Header()[key] = append([]string(nil), values...)
	}
	status := r.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if r.Body.Len() > 0 {
		_, _ = w.Write(r.Body.Bytes())
	}
}

// Hooks adapts Django-style middleware hooks to Foundry's Process method.
//
// Request runs before the handler. Returning a non-nil HookResponse
// short-circuits the handler. Response runs for normal, short-circuited and
// handled-exception responses. Exception runs when the handler panics; a
// non-nil return replaces the response, while nil lets the panic continue.
//
// Hooks buffers the response so Response can modify status, headers and body.
// Middleware that must stream or hijack connections should not use it.
type Hooks struct {
	Request   func(*http.Request) *HookResponse
	Response  func(*http.Request, *HookResponse)
	Exception func(*http.Request, any) *HookResponse
}

// Process implements conf.Middleware.
func (h Hooks) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.Request != nil {
			if response := h.Request(r); response != nil {
				if h.Response != nil {
					h.Response(r, response)
				}
				response.FlushTo(w)
				return
			}
		}
		response := NewHookResponse()
		var (
			recovered any
			panicked  bool
		)
		func() {
			defer func() {
				if value := recover(); value != nil {
					recovered = value
					panicked = true
				}
			}()
			next.ServeHTTP(response, r)
		}()
		if panicked {
			if h.Exception == nil {
				panic(recovered)
			}
			replacement := h.Exception(r, recovered)
			if replacement == nil {
				panic(recovered)
			}
			response = replacement
		}
		if h.Response != nil {
			h.Response(r, response)
		}
		response.FlushTo(w)
	})
}
