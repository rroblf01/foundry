package oauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func signRS256(t *testing.T, key *rsa.PrivateKey, keyID string, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": keyID})
	payload, _ := json.Marshal(claims)
	encodedHeader := base64.RawURLEncoding.EncodeToString(header)
	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(encodedHeader + "." + encodedPayload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return encodedHeader + "." + encodedPayload + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func jwks(t *testing.T, key *rsa.PublicKey, keyID string) string {
	t.Helper()
	n := base64.RawURLEncoding.EncodeToString(key.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())
	document := map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": keyID, "use": "sig", "alg": "RS256", "n": n, "e": e,
	}}}
	body, _ := json.Marshal(document)
	return string(body)
}

func TestOAuthFlowAndIDToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.example"
	const clientID = "client"
	now := time.Now().UTC()
	claims := map[string]any{
		"iss": issuer, "aud": clientID, "sub": "user-1", "email": "ada@example.com",
		"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(), "nonce": "nonce-1",
	}
	idToken := signRS256(t, key, "key-1", claims)
	var tokenForm url.Values
	var userInfoAuth string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			user, pass, _ := r.BasicAuth()
			if user != "client" || pass != "secret" {
				t.Errorf("basic auth = %q %q", user, pass)
			}
			_ = r.ParseForm()
			tokenForm = r.PostForm
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access", "token_type": "Bearer", "id_token": idToken, "expires_in": 3600,
			})
		case "/userinfo":
			userInfoAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{"sub": "user-1", "email": "ada@example.com"})
		case "/jwks":
			_, _ = w.Write([]byte(jwks(t, &key.PublicKey, "key-1")))
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": issuer, "authorization_endpoint": server.URL + "/authorize",
				"token_endpoint": server.URL + "/token", "userinfo_endpoint": server.URL + "/userinfo",
				"jwks_uri": server.URL + "/jwks",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := New(Config{
		ClientID: clientID, ClientSecret: "secret", RedirectURL: "https://app.example/callback",
		AuthURL: server.URL + "/authorize", TokenURL: server.URL + "/token",
		UserInfoURL: server.URL + "/userinfo", JWKSURL: server.URL + "/jwks",
		Issuer: issuer, Scopes: []string{"openid", "email"},
	})
	authURL := provider.AuthCodeURL("state-1", url.Values{"nonce": {"nonce-1"}})
	for _, want := range []string{"response_type=code", "client_id=client", "state=state-1", "scope=openid+email", "nonce=nonce-1"} {
		if !strings.Contains(authURL, want) {
			t.Errorf("auth URL missing %q: %s", want, authURL)
		}
	}
	token, err := provider.Exchange(context.Background(), "code-1", url.Values{"code_verifier": {"verifier"}})
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "access" || token.IDToken != idToken {
		t.Fatalf("token = %+v", token)
	}
	if tokenForm.Get("grant_type") != "authorization_code" || tokenForm.Get("code") != "code-1" || tokenForm.Get("code_verifier") != "verifier" {
		t.Fatalf("form = %+v", tokenForm)
	}
	verified, err := provider.VerifyIDToken(context.Background(), idToken, "nonce-1")
	if err != nil {
		t.Fatal(err)
	}
	if verified.Subject() != "user-1" || verified.Email() != "ada@example.com" {
		t.Fatalf("claims = %+v", verified)
	}
	if _, err := provider.VerifyIDToken(context.Background(), idToken, "wrong"); err == nil {
		t.Fatal("nonce mismatch accepted")
	}
	info, err := provider.FetchUserInfo(context.Background(), "access")
	if err != nil || info["sub"] != "user-1" || userInfoAuth != "Bearer access" {
		t.Fatalf("userinfo = %+v, %v, auth=%q", info, err, userInfoAuth)
	}
	discovered, err := Discover(context.Background(), server.URL, clientID, "secret", "https://app.example/callback")
	if err != nil {
		t.Fatal(err)
	}
	if discovered.Config.TokenURL != server.URL+"/token" || discovered.Config.Issuer != issuer {
		t.Fatalf("discovery = %+v", discovered.Config)
	}
}

func TestIDTokenFailures(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	provider := New(Config{ClientID: "client", Issuer: "issuer", PublicKey: &key.PublicKey})
	now := time.Now().UTC()
	good := signRS256(t, key, "", map[string]any{
		"iss": "issuer", "aud": "client", "sub": "s", "exp": now.Add(time.Hour).Unix(),
	})
	if _, err := provider.VerifyIDToken(context.Background(), good, ""); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"tampered":  signRS256(t, key, "", map[string]any{"iss": "issuer", "aud": "client", "sub": "s", "exp": now.Add(time.Hour).Unix()}) + "x",
		"expired":   signRS256(t, key, "", map[string]any{"iss": "issuer", "aud": "client", "exp": now.Add(-time.Hour).Unix()}),
		"issuer":    signRS256(t, key, "", map[string]any{"iss": "other", "aud": "client", "exp": now.Add(time.Hour).Unix()}),
		"audience":  signRS256(t, key, "", map[string]any{"iss": "issuer", "aud": "other", "exp": now.Add(time.Hour).Unix()}),
		"noexp":     signRS256(t, key, "", map[string]any{"iss": "issuer", "aud": "client"}),
		"malformed": "not-a-token",
	}
	for name, token := range cases {
		if _, err := provider.VerifyIDToken(context.Background(), token, ""); err == nil {
			t.Errorf("%s token accepted", name)
		}
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	wrong := signRS256(t, other, "", map[string]any{"iss": "issuer", "aud": "client", "exp": now.Add(time.Hour).Unix()})
	if _, err := provider.VerifyIDToken(context.Background(), wrong, ""); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestExchangeErrorsAndPKCE(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadRequest)
	}))
	defer server.Close()
	provider := New(Config{ClientID: "client", TokenURL: server.URL})
	if _, err := provider.Exchange(context.Background(), "code"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("error = %v", err)
	}
	if _, err := New(Config{}).Exchange(context.Background(), "code"); err == nil {
		t.Fatal("missing token URL accepted")
	}
	if _, err := New(Config{TokenURL: server.URL}).FetchUserInfo(context.Background(), "x"); err == nil {
		t.Fatal("missing userinfo URL accepted")
	}
	verifier, err := RandomCodeVerifier()
	if err != nil || len(verifier) < 40 {
		t.Fatalf("verifier = %q, %v", verifier, err)
	}
	challenge := CodeChallengeS256(verifier)
	if len(challenge) < 40 || strings.ContainsAny(challenge, "+/=") {
		t.Fatalf("challenge = %q", challenge)
	}
	if _, err := provider.VerifyIDToken(context.Background(), "a.b.c", ""); err == nil {
		t.Fatal("malformed token accepted")
	}
	if _, err := provider.VerifyIDToken(context.Background(), "a.b.c.d", ""); err == nil {
		t.Fatal("four-part token accepted")
	}
	if state, err := RandomState(); err != nil || state == "" {
		t.Fatalf("state = %q, %v", state, err)
	}
}
