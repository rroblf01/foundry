package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// ErrUnauthorized is returned when a request has no valid credentials.
var ErrUnauthorized = errors.New("api: unauthorized")

// Principal is the authenticated identity attached to a request.
type Principal struct {
	Subject string
	Claims  map[string]any
}

type principalKey struct{}

// ContextWithPrincipal stores a principal in a context.
func ContextWithPrincipal(ctx context.Context, principal *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// PrincipalFromContext returns the authenticated principal, if any.
func PrincipalFromContext(ctx context.Context) *Principal {
	principal, _ := ctx.Value(principalKey{}).(*Principal)
	return principal
}

// Authenticator validates request credentials.
type Authenticator interface {
	Authenticate(*http.Request) (*Principal, error)
}

// JWTAuth issues and verifies HS256 JSON Web Tokens. Foundry avoids external
// dependencies, so the implementation is the minimal RFC 7519 subset needed
// for API bearer tokens.
type JWTAuth struct {
	Secret []byte
	Issuer string
	TTL    time.Duration
}

type jwtHeader struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
}

// Issue returns a signed token for subject with extra claims. Reserved claims
// (sub, iat, exp, iss) cannot be overridden.
func (a *JWTAuth) Issue(subject string, claims map[string]any) (string, error) {
	if len(a.Secret) == 0 {
		return "", errors.New("api: JWT secret is empty")
	}
	if subject == "" {
		return "", errors.New("api: JWT subject is empty")
	}
	now := time.Now().UTC()
	payload := make(map[string]any, len(claims)+4)
	for key, value := range claims {
		payload[key] = value
	}
	payload["sub"] = subject
	payload["iat"] = now.Unix()
	if a.TTL != 0 {
		payload["exp"] = now.Add(a.TTL).Unix()
	}
	if a.Issuer != "" {
		payload["iss"] = a.Issuer
	}
	header, err := json.Marshal(jwtHeader{Algorithm: "HS256", Type: "JWT"})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encodedHeader := base64.RawURLEncoding.EncodeToString(header)
	encodedBody := base64.RawURLEncoding.EncodeToString(body)
	signingInput := encodedHeader + "." + encodedBody
	signature := signJWT(a.Secret, signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// Authenticate reads a Bearer token from the Authorization header.
func (a *JWTAuth) Authenticate(r *http.Request) (*Principal, error) {
	token, ok := bearerToken(r)
	if !ok {
		return nil, ErrUnauthorized
	}
	return a.Verify(token)
}

// Verify validates a token and returns its principal.
func (a *JWTAuth) Verify(token string) (*Principal, error) {
	if len(a.Secret) == 0 {
		return nil, ErrUnauthorized
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrUnauthorized
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Algorithm != "HS256" {
		return nil, ErrUnauthorized
	}
	expected := signJWT(a.Secret, parts[0]+"."+parts[1])
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(expected, signature) != 1 {
		return nil, ErrUnauthorized
	}
	bodyBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var payload map[string]any
	if err := json.Unmarshal(bodyBytes, &payload); err != nil {
		return nil, ErrUnauthorized
	}
	if a.Issuer != "" {
		if issuer, _ := payload["iss"].(string); issuer != a.Issuer {
			return nil, ErrUnauthorized
		}
	}
	if raw, ok := payload["exp"]; ok {
		expires, ok := numericClaim(raw)
		if !ok || time.Now().UTC().After(time.Unix(expires, 0)) {
			return nil, ErrUnauthorized
		}
	}
	subject, _ := payload["sub"].(string)
	if subject == "" {
		return nil, ErrUnauthorized
	}
	delete(payload, "exp")
	return &Principal{Subject: subject, Claims: payload}, nil
}

// StaticTokenAuth maps opaque bearer tokens to subjects.
type StaticTokenAuth struct {
	Tokens map[string]string
}

// Authenticate validates an opaque bearer token.
func (a StaticTokenAuth) Authenticate(r *http.Request) (*Principal, error) {
	token, ok := bearerToken(r)
	if !ok {
		return nil, ErrUnauthorized
	}
	subject, ok := a.Tokens[token]
	if !ok {
		return nil, ErrUnauthorized
	}
	return &Principal{Subject: subject}, nil
}

// RequireAuth wraps a handler and rejects requests without valid credentials.
func RequireAuth(authenticator Authenticator, next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		principal, err := authenticator.Authenticate(r.Request)
		if err != nil {
			writeUnauthorized(w)
			return
		}
		r.Request = r.Request.WithContext(ContextWithPrincipal(r.Context(), principal))
		next(w, r)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) < 7 || !strings.EqualFold(header[:7], "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(header[7:])
	return token, token != ""
}

func signJWT(secret []byte, input string) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(input))
	return mac.Sum(nil)
}

func numericClaim(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "Authentication credentials were not provided or are invalid."})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	if err := encoder.Encode(value); err != nil {
		fmt.Fprint(w, `{"detail":"failed to encode response"}`)
	}
}
