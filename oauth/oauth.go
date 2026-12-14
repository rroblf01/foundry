// Package oauth implements the OAuth2 authorization-code flow and the OIDC
// ID-token verification subset needed by Foundry applications. It uses only
// the standard library.
package oauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// HTTPClient is the subset of http.Client used by providers.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Config describes an OAuth2/OIDC provider.
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	JWKSURL      string
	Issuer       string
	Scopes       []string
	HTTPClient   HTTPClient
	// PublicKey verifies RS256 ID tokens directly instead of fetching JWKS.
	PublicKey *rsa.PublicKey
}

// Token is the token endpoint response.
type Token struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
}

// Claims are the verified ID token claims.
type Claims map[string]any

// Subject returns the sub claim.
func (c Claims) Subject() string { value, _ := c["sub"].(string); return value }

// Email returns the email claim.
func (c Claims) Email() string { value, _ := c["email"].(string); return value }

// Provider performs OAuth2 exchanges and OIDC verification.
type Provider struct {
	Config Config

	mu   sync.Mutex
	keys map[string]*rsa.PublicKey
}

// New returns a provider with the supplied configuration.
func New(config Config) *Provider { return &Provider{Config: config} }

// RandomState returns a URL-safe random state value.
func RandomState() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// AuthCodeURL builds the authorization redirect URL.
func (p *Provider) AuthCodeURL(state string, extra ...url.Values) string {
	values := url.Values{}
	values.Set("response_type", "code")
	values.Set("client_id", p.Config.ClientID)
	values.Set("redirect_uri", p.Config.RedirectURL)
	values.Set("state", state)
	if len(p.Config.Scopes) > 0 {
		values.Set("scope", strings.Join(p.Config.Scopes, " "))
	}
	for _, option := range extra {
		for key, list := range option {
			for _, value := range list {
				values.Set(key, value)
			}
		}
	}
	target := p.Config.AuthURL
	if strings.Contains(target, "?") {
		return target + "&" + values.Encode()
	}
	return target + "?" + values.Encode()
}

// Exchange trades an authorization code for tokens.
func (p *Provider) Exchange(ctx context.Context, code string, extra ...url.Values) (*Token, error) {
	if p.Config.TokenURL == "" {
		return nil, errors.New("oauth: TokenURL is required")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	if p.Config.RedirectURL != "" {
		form.Set("redirect_uri", p.Config.RedirectURL)
	}
	for _, option := range extra {
		for key, list := range option {
			for _, value := range list {
				form.Set(key, value)
			}
		}
	}
	if p.Config.ClientSecret == "" {
		form.Set("client_id", p.Config.ClientID)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Config.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	if p.Config.ClientSecret != "" {
		request.SetBasicAuth(url.QueryEscape(p.Config.ClientID), url.QueryEscape(p.Config.ClientSecret))
	}
	response, err := p.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("oauth: token endpoint returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	var token Token
	if err := json.Unmarshal(body, &token); err != nil {
		return nil, fmt.Errorf("oauth: decode token response: %w", err)
	}
	if token.AccessToken == "" {
		return nil, errors.New("oauth: token response has no access_token")
	}
	return &token, nil
}

// FetchUserInfo calls the configured UserInfo endpoint with the access token.
func (p *Provider) FetchUserInfo(ctx context.Context, accessToken string) (map[string]any, error) {
	if p.Config.UserInfoURL == "" {
		return nil, errors.New("oauth: UserInfoURL is required")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Config.UserInfoURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("Accept", "application/json")
	response, err := p.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("oauth: userinfo returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		return nil, fmt.Errorf("oauth: decode userinfo: %w", err)
	}
	return claims, nil
}

// VerifyIDToken validates an RS256 OIDC ID token signature and registered
// claims. expectedNonce may be empty to skip nonce checking.
func (p *Provider) VerifyIDToken(ctx context.Context, rawToken, expectedNonce string) (Claims, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("oauth: malformed ID token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("oauth: malformed ID token header")
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, errors.New("oauth: malformed ID token header")
	}
	if header.Algorithm != "RS256" {
		return nil, fmt.Errorf("oauth: unsupported ID token algorithm %q", header.Algorithm)
	}
	publicKey, err := p.key(ctx, header.KeyID)
	if err != nil {
		return nil, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("oauth: malformed ID token signature")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature); err != nil {
		return nil, errors.New("oauth: invalid ID token signature")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("oauth: malformed ID token payload")
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("oauth: malformed ID token payload")
	}
	issuer, _ := claims["iss"].(string)
	if p.Config.Issuer != "" && issuer != p.Config.Issuer {
		return nil, fmt.Errorf("oauth: unexpected issuer %q", issuer)
	}
	if !audienceMatches(claims["aud"], p.Config.ClientID) {
		return nil, errors.New("oauth: ID token audience does not include client_id")
	}
	if expires, ok := claims["exp"]; ok {
		unix, ok := numericClaim(expires)
		if !ok || time.Now().UTC().Unix() >= unix {
			return nil, errors.New("oauth: ID token is expired")
		}
	} else {
		return nil, errors.New("oauth: ID token has no exp claim")
	}
	if expectedNonce != "" {
		nonce, _ := claims["nonce"].(string)
		if subtle.ConstantTimeCompare([]byte(nonce), []byte(expectedNonce)) != 1 {
			return nil, errors.New("oauth: ID token nonce mismatch")
		}
	}
	return claims, nil
}

// DiscoveryDocument is the subset of the OIDC discovery document in use.
type DiscoveryDocument struct {
	Issuer      string `json:"issuer"`
	AuthURL     string `json:"authorization_endpoint"`
	TokenURL    string `json:"token_endpoint"`
	UserInfoURL string `json:"userinfo_endpoint"`
	JWKSURL     string `json:"jwks_uri"`
}

// Discover loads issuer/.well-known/openid-configuration and returns a
// provider configured for that issuer.
func Discover(ctx context.Context, issuer, clientID, clientSecret, redirectURL string, scopes ...string) (*Provider, error) {
	issuer = strings.TrimSuffix(issuer, "/")
	if issuer == "" {
		return nil, errors.New("oauth: issuer is required")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oauth: discovery returned %s", response.Status)
	}
	var document DiscoveryDocument
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("oauth: decode discovery: %w", err)
	}
	if document.AuthURL == "" || document.TokenURL == "" {
		return nil, errors.New("oauth: discovery document is missing endpoints")
	}
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	return New(Config{
		ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL,
		AuthURL: document.AuthURL, TokenURL: document.TokenURL, UserInfoURL: document.UserInfoURL,
		JWKSURL: document.JWKSURL, Issuer: document.Issuer, Scopes: scopes,
	}), nil
}

func (p *Provider) key(ctx context.Context, keyID string) (*rsa.PublicKey, error) {
	if p.Config.PublicKey != nil {
		return p.Config.PublicKey, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if key := p.keys[keyID]; key != nil {
		return key, nil
	}
	if p.Config.JWKSURL == "" {
		return nil, errors.New("oauth: no PublicKey or JWKSURL configured")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Config.JWKSURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := p.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oauth: JWKS returned %s", response.Status)
	}
	var document struct {
		Keys []struct {
			Kind  string `json:"kty"`
			KeyID string `json:"kid"`
			Use   string `json:"use"`
			Alg   string `json:"alg"`
			N     string `json:"n"`
			E     string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("oauth: decode JWKS: %w", err)
	}
	if p.keys == nil {
		p.keys = make(map[string]*rsa.PublicKey)
	}
	for _, item := range document.Keys {
		if item.Kind != "RSA" {
			continue
		}
		key, err := rsaKey(item.N, item.E)
		if err != nil {
			return nil, err
		}
		p.keys[item.KeyID] = key
	}
	if publicKey := p.keys[keyID]; publicKey != nil {
		return publicKey, nil
	}
	return nil, fmt.Errorf("oauth: JWKS has no key %q", keyID)
}

func rsaKey(encodedN, encodedE string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(encodedN)
	if err != nil {
		return nil, fmt.Errorf("oauth: invalid JWKS modulus: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(encodedE)
	if err != nil {
		return nil, fmt.Errorf("oauth: invalid JWKS exponent: %w", err)
	}
	n := new(big.Int).SetBytes(nBytes)
	e := 0
	for _, value := range eBytes {
		e = (e << 8) | int(value)
	}
	if n.Sign() == 0 || e < 3 {
		return nil, errors.New("oauth: invalid JWKS RSA key")
	}
	return &rsa.PublicKey{N: n, E: e}, nil
}

func (p *Provider) client() HTTPClient {
	if p.Config.HTTPClient != nil {
		return p.Config.HTTPClient
	}
	return http.DefaultClient
}

func audienceMatches(raw any, clientID string) bool {
	if clientID == "" {
		return true
	}
	switch value := raw.(type) {
	case string:
		return value == clientID
	case []any:
		for _, item := range value {
			if text, ok := item.(string); ok && text == clientID {
				return true
			}
		}
	}
	return false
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

// RandomCodeVerifier returns a PKCE code verifier.
func RandomCodeVerifier() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// CodeChallengeS256 returns the S256 PKCE challenge for a verifier.
func CodeChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
