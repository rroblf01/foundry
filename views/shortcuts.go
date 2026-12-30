// Package views provides Foundry's view helpers, shortcuts and generic views,
// the counterpart of django.shortcuts and django.views.generic.
package views

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/messages"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// Engine is the template engine used by Render. Set it once during startup.
var Engine *templates.Engine

// Render renders a template with the request in the context.
func Render(w http.ResponseWriter, r *web.Request, name string, data templates.D) {
	if Engine == nil {
		web.ServerError(w, r, errors.New("views: template engine is not configured"))
		return
	}
	context := make(templates.D, len(data)+3)
	for key, value := range data {
		context[key] = value
	}
	context["request"] = r
	context["csrf_token"] = csrf.NewTemplateTokenValue(r.Request, Engine.CSRFToken)
	// Lazy, as in Django: a page that does not show messages keeps them.
	context["messages"] = templates.Lazy{
		Get:  func() any { return messages.Get(r.Request) },
		Peek: func() any { return messages.Peek(r.Request) },
	}
	response := web.ApplyTemplateResponseHooks(r.Request, &web.TemplateResponse{
		Name: name, Context: context, Status: http.StatusOK,
		Headers: make(http.Header),
	})
	if response == nil {
		response = &web.TemplateResponse{
			Name: name, Context: context, Status: http.StatusOK,
			Headers: make(http.Header),
		}
	}
	buffer := renderBufferPool.Get().(*bytes.Buffer)
	buffer.Reset()
	defer releaseRenderBuffer(buffer)
	if err := Engine.RenderRequest(buffer, response.Name, templates.D(response.Context), r.Request); err != nil {
		web.ServerError(w, r, err)
		return
	}
	for key, values := range response.Headers {
		w.Header()[key] = append([]string(nil), values...)
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	status := response.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(buffer.Bytes())
}

var renderBufferPool = sync.Pool{
	New: func() any { return bytes.NewBuffer(make([]byte, 0, 8<<10)) },
}

func releaseRenderBuffer(buffer *bytes.Buffer) {
	if buffer.Cap() <= 64<<10 {
		buffer.Reset()
		renderBufferPool.Put(buffer)
	}
}

// Redirect sends a 302 (or 301 when permanent) redirect.
func Redirect(w http.ResponseWriter, r *web.Request, to string, permanent bool) {
	status := http.StatusFound
	if permanent {
		status = http.StatusMovedPermanently
	}
	http.Redirect(w, r.Request, to, status)
}

// JsonResponse writes JSON.
func JsonResponse(w http.ResponseWriter, data any, status ...int) {
	code := http.StatusOK
	if len(status) > 0 {
		code = status[0]
	}
	payload, err := json.Marshal(data)
	if err != nil {
		web.ServerError(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(payload)
}

// GetObjectOr404 turns a lookup error into a 404. It reports whether the
// caller should continue.
func GetObjectOr404(w http.ResponseWriter, r *web.Request, err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, errs.ErrDoesNotExist) {
		web.NotFound(w, r)
		return false
	}
	web.ServerError(w, r, err)
	return false
}

// GetListOr404 is GetObjectOr404 for a list: it also answers 404 when the
// list is empty. It reports whether the caller should continue.
func GetListOr404[T any](w http.ResponseWriter, r *web.Request, items []T, err error) bool {
	if err == nil && len(items) == 0 {
		web.NotFound(w, r)
		return false
	}
	return GetObjectOr404(w, r, err)
}

// TemplateView renders a template built from a per-request context.
func TemplateView(name string, context func(*web.Request) (templates.D, error)) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		data := templates.D{}
		if context != nil {
			built, err := context(r)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			data = built
		}
		Render(w, r, name, data)
	}
}
