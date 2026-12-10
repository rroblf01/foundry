package web

import (
	"fmt"
	"html"
	"net/http"
	"runtime/debug"
)

// NotFound writes a 404 response.
func NotFound(w http.ResponseWriter, r *Request) {
	writeErrorPage(w, r, http.StatusNotFound, "Not Found",
		"The requested resource was not found.", "", false)
}

// BadRequest writes a 400 response.
func BadRequest(w http.ResponseWriter, r *Request, message string) {
	writeErrorPage(w, r, http.StatusBadRequest, "Bad Request", message, "", false)
}

// PermissionDenied writes a 403 response.
func PermissionDenied(w http.ResponseWriter, r *Request) {
	writeErrorPage(w, r, http.StatusForbidden, "Forbidden",
		"You do not have permission to access this resource.", "", false)
}

// ServerError writes a generic 500 response.
func ServerError(w http.ResponseWriter, r *Request, _ error) {
	writeErrorPage(w, r, http.StatusInternalServerError, "Server Error",
		"An internal error occurred.", "", false)
}

func serverError(w *responseRecorder, r *Request, err error, withStack bool) {
	detail := ""
	if withStack {
		if err != nil {
			detail = err.Error()
		}
		detail += "\n\n" + string(debug.Stack())
	}
	writeErrorPage(w, r, http.StatusInternalServerError, "Server Error",
		"An internal error occurred.", detail, withStack)
}

func debugPanic(w *responseRecorder, r *Request, recovered any) {
	writeErrorPage(w, r, http.StatusInternalServerError, "Server Error",
		fmt.Sprintf("Panic: %v", recovered), string(debug.Stack()), true)
}

func writeErrorPage(w http.ResponseWriter, r *Request, status int, title, message, detail string, debug bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>%d %s</title>
<style>body{font-family:system-ui,sans-serif;max-width:52rem;margin:4rem auto;padding:0 1rem;color:#222}
h1{font-size:2rem;margin:0 0 .5rem}pre{background:#f6f8fa;padding:1rem;overflow:auto;border-radius:6px}</style>
</head><body>
<h1>%s</h1>
<p>%s</p>`, status, html.EscapeString(title), html.EscapeString(title), html.EscapeString(message))
	if r != nil && r.URL != nil {
		fmt.Fprintf(w, `<p><code>%s %s</code></p>`, html.EscapeString(r.Method), html.EscapeString(r.URL.Path))
	}
	if detail != "" {
		if debug {
			fmt.Fprintf(w, "<pre>%s</pre>", html.EscapeString(detail))
		} else {
			fmt.Fprintf(w, "<p>%s</p>", html.EscapeString(detail))
		}
	}
	fmt.Fprintln(w, "</body></html>")
}

// Chain wraps a handler with middleware, outermost first.
func Chain(handler http.Handler, middleware ...Middleware) http.Handler {
	for i := len(middleware) - 1; i >= 0; i-- {
		handler = middleware[i](handler)
	}
	return handler
}
