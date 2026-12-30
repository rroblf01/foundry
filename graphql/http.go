package graphql

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/web"
)

// HTTPOptions configures Handler.
type HTTPOptions struct {
	// AllowGET enables query/variables parameters on GET requests.
	AllowGET bool
	// MaxBodyBytes limits POST bodies. Zero defaults to 1 MiB.
	MaxBodyBytes int64
}

// Handler returns a Foundry web handler serving this schema over HTTP.
func (s *Schema) Handler() web.Handler {
	return s.HandlerWithOptions(HTTPOptions{AllowGET: true})
}

// HandlerWithOptions returns a web handler with explicit HTTP limits.
func (s *Schema) HandlerWithOptions(options HTTPOptions) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		s.serveHTTPWithOptions(w, r.Request, options)
	}
}

// ServeHTTP implements net/http.Handler.
func (s *Schema) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.serveHTTP(w, r)
}

func (s *Schema) serveHTTP(w http.ResponseWriter, r *http.Request) {
	s.serveHTTPWithOptions(w, r, HTTPOptions{AllowGET: true})
}

func (s *Schema) serveHTTPWithOptions(w http.ResponseWriter, r *http.Request, options HTTPOptions) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	query := ""
	var variables map[string]any
	operationName := ""
	switch r.Method {
	case http.MethodGet:
		if !options.AllowGET {
			w.Header().Set("Allow", "POST")
			writeGraphQLError(w, http.StatusMethodNotAllowed, "GET requests are disabled.")
			return
		}
		query = r.URL.Query().Get("query")
		operationName = r.URL.Query().Get("operationName")
		if raw := r.URL.Query().Get("variables"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &variables); err != nil {
				writeGraphQLError(w, http.StatusBadRequest, "Invalid variables JSON: "+err.Error())
				return
			}
		}
	case http.MethodPost:
		contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
		if semi := strings.IndexByte(contentType, ';'); semi >= 0 {
			contentType = strings.TrimSpace(contentType[:semi])
		}
		limit := options.MaxBodyBytes
		if limit <= 0 {
			limit = 1 << 20
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if err != nil {
			writeGraphQLError(w, http.StatusBadRequest, "Unable to read request body.")
			return
		}
		if int64(len(body)) > limit {
			writeGraphQLError(w, http.StatusRequestEntityTooLarge, "GraphQL request body is too large.")
			return
		}
		switch contentType {
		case "application/graphql", "text/plain":
			query = string(body)
		default:
			var payload struct {
				Query         string          `json:"query"`
				Variables     json.RawMessage `json:"variables"`
				OperationName string          `json:"operationName"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				writeGraphQLError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
				return
			}
			query = payload.Query
			operationName = payload.OperationName
			if len(payload.Variables) > 0 && string(payload.Variables) != "null" {
				if err := json.Unmarshal(payload.Variables, &variables); err != nil {
					// Some clients send variables as a JSON-encoded string.
					var encoded string
					if stringErr := json.Unmarshal(payload.Variables, &encoded); stringErr == nil {
						if err := json.Unmarshal([]byte(encoded), &variables); err != nil {
							writeGraphQLError(w, http.StatusBadRequest, "Invalid variables JSON: "+err.Error())
							return
						}
					} else {
						writeGraphQLError(w, http.StatusBadRequest, "Invalid variables JSON: "+err.Error())
						return
					}
				}
			}
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		writeGraphQLError(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	if strings.TrimSpace(query) == "" {
		writeGraphQLError(w, http.StatusBadRequest, ErrNoQuery.Error())
		return
	}
	// A page on another site can send these content types, or none, without the
	// browser asking first, so they must not change anything either.
	if r.Method == http.MethodPost && !preflighted(r.Header.Get("Content-Type")) && isMutation(query, operationName) {
		writeGraphQLError(w, http.StatusUnsupportedMediaType, "Mutations require Content-Type application/json or application/graphql.")
		return
	}
	if r.Method == http.MethodGet && isMutation(query, operationName) {
		// GET is exempt from CSRF protection and must not change anything.
		w.Header().Set("Allow", "POST")
		writeGraphQLError(w, http.StatusMethodNotAllowed, "Mutations require a POST request.")
		return
	}
	result := s.Execute(r.Context(), query, variables, operationName)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(result)
}

// isMutation reports whether the operation Execute would run is a mutation.
// Documents that do not parse are left for Execute to report.
func isMutation(document, operationName string) bool {
	operations, _, err := parseDocument(document)
	if err != nil {
		return false
	}
	for _, op := range operations {
		if operationName == "" || op.name == operationName {
			return op.kind == "mutation"
		}
	}
	return false
}

func writeGraphQLError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(&Result{Errors: []FieldError{{Message: message}}})
}

// AsWebHandler is a convenience alias returning web.Handler.
func (s *Schema) AsWebHandler() web.Handler { return s.Handler() }

var _ = errors.New

// preflighted reports whether a browser only sends this content type to another
// origin after a CORS preflight.
func preflighted(contentType string) bool {
	media, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	media = strings.TrimSpace(media)
	switch media {
	case "", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data":
		return false
	}
	return true
}
