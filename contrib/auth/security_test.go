package auth

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestSAMLIgnoresClaimsOutsideTheSignedStatements(t *testing.T) {
	fixture := newSAMLFixture(t)
	response := string(fixture.responseXML(t, samlResponseOptions{
		signAssertion: true, email: "user@example.com",
		attributes: map[string]string{"email": "user@example.com"},
	}))
	// Content inside the signature is not covered by its digest.
	injected := `<ds:Object><saml:AttributeStatement><saml:Attribute Name="email"><saml:AttributeValue>admin@example.com</saml:AttributeValue></saml:Attribute></saml:AttributeStatement></ds:Object></ds:Signature>`
	response = strings.Replace(response, "</ds:Signature>", injected, 1)
	user, err := ParseSAMLResponse(fixture.config, []byte(response), "")
	if err == nil && user.Email != "user@example.com" {
		t.Fatalf("injected email accepted: %q", user.Email)
	}
}

func TestExternalLoginsPersistAndLogoutClearsTheSession(t *testing.T) {
	connection, ctx := setup(t)
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	user, err := CreateUser(ctx, "bob", "bob@example.com", "Sup3r-secret-pw!")
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range []string{"auth.social", "auth.saml"} {
		var authenticated, leftover bool
		handler := sessions.NewManager(store).Middleware(Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			request := &web.Request{Request: r}
			switch r.URL.Path {
			case "/login":
				sessions.FromContext(r).Set("cart", "private")
				if err := LoginWithBackend(w, request, user, backend); err != nil {
					t.Error(err)
				}
			case "/logout":
				_, authenticated = CurrentUser(request)
				Logout(w, request)
				_, leftover = sessions.FromContext(r).Get("cart")
			}
		})))
		login := httptest.NewRecorder()
		handler.ServeHTTP(login, httptest.NewRequest("GET", "/login", nil))
		next := httptest.NewRequest("GET", "/logout", nil)
		for _, cookie := range login.Result().Cookies() {
			next.AddCookie(cookie)
		}
		handler.ServeHTTP(httptest.NewRecorder(), next)
		if !authenticated || leftover {
			t.Errorf("%s: authenticated=%v leftover=%v", backend, authenticated, leftover)
		}
	}
}

func TestEmailLookupTreatsWildcardsLiterally(t *testing.T) {
	_, ctx := setup(t)
	if _, err := CreateUser(ctx, "john", "john.doe@example.com", "Sup3r-secret-pw!"); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"john_doe@example.com", "%@example.com", "%"} {
		if user, err := FindUserByEmail(ctx, address); err != nil || user != nil {
			t.Errorf("%q matched %v (%v)", address, user, err)
		}
	}
	if user, err := FindUserByEmail(ctx, "John.Doe@Example.com"); err != nil || user == nil {
		t.Errorf("case-insensitive match lost: %v %v", user, err)
	}
}

func TestSAMLRedirectPayloadIsBounded(t *testing.T) {
	var compressed bytes.Buffer
	writer, _ := flate.NewWriter(&compressed, flate.BestCompression)
	_, _ = writer.Write(make([]byte, maxSAMLMessage+1))
	_ = writer.Close()
	if _, err := decodeSAMLRedirectPayload(base64.StdEncoding.EncodeToString(compressed.Bytes())); err == nil {
		t.Fatal("oversized payload accepted")
	}
}
