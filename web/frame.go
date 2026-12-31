package web

import "net/http"

// XFrameOptionsDeny forbids framing the view, like Django's xframe_options_deny.
// It takes precedence over the Security middleware.
func XFrameOptionsDeny(next Handler) Handler { return frameOptions(next, "DENY") }

// XFrameOptionsSameOrigin lets pages of the same site frame the view.
func XFrameOptionsSameOrigin(next Handler) Handler { return frameOptions(next, "SAMEORIGIN") }

// XFrameOptionsExempt removes the X-Frame-Options header so any page may frame
// the view.
func XFrameOptionsExempt(next Handler) Handler { return frameOptions(next, "") }

func frameOptions(next Handler, value string) Handler {
	return func(w http.ResponseWriter, r *Request) {
		if value == "" {
			w.Header().Del("X-Frame-Options")
		} else {
			w.Header().Set("X-Frame-Options", value)
		}
		next(w, r)
	}
}
