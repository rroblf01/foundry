package templates

import (
	stdcontext "context"
	"net/http"
)

type observerKey struct{}

// WithRenderObserver returns a context that reports the name of every template
// rendered for a request carrying it, including parents and includes. The test
// client uses it for AssertTemplateUsed.
func WithRenderObserver(ctx stdcontext.Context, observe func(name string)) stdcontext.Context {
	return stdcontext.WithValue(ctx, observerKey{}, observe)
}

func renderObserver(req *http.Request) func(string) {
	if req == nil {
		return nil
	}
	observe, _ := req.Context().Value(observerKey{}).(func(string))
	return observe
}

// RenderObserver returns the observer installed by WithRenderObserver, or nil,
// so that another observer can call it as well.
func RenderObserver(ctx stdcontext.Context) func(name string) {
	observe, _ := ctx.Value(observerKey{}).(func(string))
	return observe
}
