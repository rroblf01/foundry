package middleware

import "net/http"

// Recoverer converts panics into 500 responses.
type Recoverer struct {
	// Handler renders the error response. It defaults to a plain text 500.
	Handler func(http.ResponseWriter, *http.Request, any)
	// Stack is optional diagnostic output.
	Log func(*http.Request, any)
}

func (m Recoverer) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if m.Log != nil {
					m.Log(r, recovered)
				}
				if m.Handler != nil {
					m.Handler(w, r, recovered)
					return
				}
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
