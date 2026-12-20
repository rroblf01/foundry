package auth

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type samlFixture struct {
	key         *rsa.PrivateKey
	certificate *x509.Certificate
	certPEM     string
	config      SAMLConfig
}

func newSAMLFixture(t *testing.T) *samlFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: "idp.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return &samlFixture{
		key: key, certificate: certificate, certPEM: certPEM,
		config: SAMLConfig{
			EntityID:          "https://sp.example.com",
			IdPEntityID:       "https://idp.example.com",
			SSOURL:            "https://idp.example.com/sso",
			ACSURL:            "https://sp.example.com/acs/",
			IdPCertificatePEM: certPEM,
		},
	}
}

type samlResponseOptions struct {
	requestID     string
	email         string
	audience      string
	issuer        string
	notBefore     time.Time
	notOnOrAfter  time.Time
	signResponse  bool
	signAssertion bool
	attributes    map[string]string
}

func (f *samlFixture) responseXML(t *testing.T, options samlResponseOptions) []byte {
	t.Helper()
	now := time.Now().UTC()
	if options.email == "" {
		options.email = "alice@example.com"
	}
	if options.audience == "" {
		options.audience = "https://sp.example.com"
	}
	if options.issuer == "" {
		options.issuer = "https://idp.example.com"
	}
	if options.notBefore.IsZero() {
		options.notBefore = now.Add(-time.Minute)
	}
	if options.notOnOrAfter.IsZero() {
		options.notOnOrAfter = now.Add(5 * time.Minute)
	}
	if options.attributes == nil {
		options.attributes = map[string]string{
			"email": "alice@example.com", "username": "alice",
			"firstName": "Alice", "lastName": "Liddell",
		}
	}
	inResponseToAttr := ""
	if options.requestID != "" {
		inResponseToAttr = ` InResponseTo="` + escapeXMLAttr(options.requestID) + `"`
	}
	var attributeXML strings.Builder
	for name, value := range options.attributes {
		attributeXML.WriteString(`<saml:Attribute Name="` + escapeXMLAttr(name) + `"><saml:AttributeValue>` +
			escapeXMLText(value) + `</saml:AttributeValue></saml:Attribute>`)
	}
	assertion := `<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_assert1" Version="2.0" IssueInstant="` +
		now.Format(time.RFC3339) + `"><saml:Issuer>` + escapeXMLText(options.issuer) + `</saml:Issuer>` +
		`<saml:Subject><saml:NameID Format="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress">` +
		escapeXMLText(options.email) + `</saml:NameID><saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">` +
		`<saml:SubjectConfirmationData Recipient="https://sp.example.com/acs/"` + inResponseToAttr +
		` NotOnOrAfter="` + options.notOnOrAfter.Add(time.Hour).Format(time.RFC3339) + `"/></saml:SubjectConfirmation></saml:Subject>` +
		`<saml:Conditions NotBefore="` + options.notBefore.Format(time.RFC3339) + `" NotOnOrAfter="` +
		options.notOnOrAfter.Format(time.RFC3339) + `"><saml:AudienceRestriction><saml:Audience>` +
		escapeXMLText(options.audience) + `</saml:Audience></saml:AudienceRestriction></saml:Conditions>` +
		`<saml:AuthnStatement AuthnInstant="` + now.Format(time.RFC3339) + `" SessionIndex="session-1">` +
		`<saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:Password</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>` +
		`<saml:AttributeStatement>` + attributeXML.String() + `</saml:AttributeStatement></saml:Assertion>`
	if options.signAssertion {
		assertion = f.signSubtree(t, assertion, "#_assert1")
	}
	response := `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_response1" Version="2.0" IssueInstant="` +
		now.Format(time.RFC3339) + `" Destination="https://sp.example.com/acs/"` + inResponseToAttr + `><saml:Issuer>` +
		escapeXMLText(options.issuer) + `</saml:Issuer><samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></samlp:Status>` +
		assertion + `</samlp:Response>`
	if options.signResponse {
		response = f.signSubtree(t, response, "#_response1")
	}
	return []byte(response)
}

func (f *samlFixture) signSubtree(t *testing.T, elementXML, referenceURI string) string {
	t.Helper()
	node, err := parseSAMLXML([]byte(elementXML))
	if err != nil {
		t.Fatal(err)
	}
	// Insert a placeholder signature so canonicalizing while excluding it gives
	// the same result as the final document.
	placeholder := `<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#"></ds:Signature>`
	withPlaceholder := insertAfterIssuer(elementXML, placeholder)
	parsed, err := parseSAMLXML([]byte(withPlaceholder))
	if err != nil {
		t.Fatal(err)
	}
	signature := parsed.first("Signature")
	canonical, err := canonicalizeXML(parsed, canonicalOptions{exclusive: true, exclude: signature})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(canonical)
	signedInfo := `<ds:SignedInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/>` +
		`<ds:SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"/>` +
		`<ds:Reference URI="` + referenceURI + `"><ds:Transforms>` +
		`<ds:Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"/>` +
		`<ds:Transform Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/></ds:Transforms>` +
		`<ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/>` +
		`<ds:DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</ds:DigestValue></ds:Reference></ds:SignedInfo>`
	signedInfoNode, err := parseSAMLXML([]byte(signedInfo))
	if err != nil {
		t.Fatal(err)
	}
	signedInfoCanonical, err := canonicalizeXML(signedInfoNode, canonicalOptions{exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	hashed := sha256.Sum256(signedInfoCanonical)
	signatureBytes, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, hashed[:])
	if err != nil {
		t.Fatal(err)
	}
	signatureXML := `<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` + signedInfo +
		`<ds:SignatureValue>` + base64.StdEncoding.EncodeToString(signatureBytes) + `</ds:SignatureValue></ds:Signature>`
	_ = node
	return insertAfterIssuer(elementXML, signatureXML)
}

func insertAfterIssuer(elementXML, insertion string) string {
	closing := `</saml:Issuer>`
	index := strings.Index(elementXML, closing)
	if index < 0 {
		return elementXML
	}
	index += len(closing)
	return elementXML[:index] + insertion + elementXML[index:]
}

func TestSAMLCanonicalization(t *testing.T) {
	node, err := parseSAMLXML([]byte(`<b xmlns="urn:default" z="1" a="2"><c/></b>`))
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := canonicalizeXML(node, canonicalOptions{exclusive: false})
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != `<b xmlns="urn:default" a="2" z="1"><c></c></b>` {
		t.Fatalf("canonical = %q", canonical)
	}
	exclusive, err := canonicalizeXML(node, canonicalOptions{exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(exclusive) != `<b xmlns="urn:default" a="2" z="1"><c></c></b>` {
		t.Fatalf("exclusive canonical = %q", exclusive)
	}
	// Explicit prefixed namespaces are rendered only when used in exclusive mode.
	prefixed, err := parseSAMLXML([]byte(`<p:Root xmlns:p="urn:p" xmlns:q="urn:q"><Child/></p:Root>`))
	if err != nil {
		t.Fatal(err)
	}
	exclusive, err = canonicalizeXML(prefixed, canonicalOptions{exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(exclusive) != `<p:Root xmlns:p="urn:p"><Child></Child></p:Root>` {
		t.Fatalf("exclusive unused namespace = %q", exclusive)
	}
}

func TestParseSAMLResponseSignedAssertion(t *testing.T) {
	fixture := newSAMLFixture(t)
	content := fixture.responseXML(t, samlResponseOptions{
		requestID: "request-1", signAssertion: true,
	})
	user, err := ParseSAMLResponse(fixture.config, content, "request-1")
	if err != nil {
		t.Fatal(err)
	}
	if user.NameID != "alice@example.com" || user.Email != "alice@example.com" ||
		user.Username != "alice" || user.FirstName != "Alice" || user.LastName != "Liddell" ||
		user.SessionIndex != "session-1" {
		t.Fatalf("SAML user = %+v", user)
	}
	if values := user.Attributes["email"]; len(values) != 1 || values[0] != "alice@example.com" {
		t.Fatalf("SAML attributes = %+v", user.Attributes)
	}
	// Disabling IdP issuer matching accepts a different issuer only when unset.
	fixture.config.IdPEntityID = ""
	if _, err := ParseSAMLResponse(fixture.config, content, "request-1"); err != nil {
		t.Fatalf("unset IdPEntityID rejected valid response: %v", err)
	}
	fixture.config.IdPEntityID = "https://idp.example.com"

	// Tampered assertion content fails the digest check.
	tampered := bytes.Replace(content, []byte("alice@example.com</saml:NameID>"), []byte("bob@example.com</saml:NameID>"), 1)
	if _, err := ParseSAMLResponse(fixture.config, tampered, "request-1"); err == nil {
		t.Fatal("tampered signed assertion accepted")
	}
	// A different certificate/key fails signature verification.
	other := newSAMLFixture(t)
	if _, err := ParseSAMLResponse(other.config, content, "request-1"); err == nil {
		t.Fatal("assertion accepted with the wrong IdP certificate")
	}
	// Unsigned responses are rejected.
	unsigned := fixture.responseXML(t, samlResponseOptions{requestID: "request-1"})
	if _, err := ParseSAMLResponse(fixture.config, unsigned, "request-1"); err == nil {
		t.Fatal("unsigned SAML response accepted")
	}
	// Validation failures: expiry, audience, issuer, InResponseTo, recipient.
	cases := []struct {
		name    string
		options samlResponseOptions
		request string
	}{
		{"expired", samlResponseOptions{requestID: "request-1", signAssertion: true, notBefore: time.Now().Add(-2 * time.Hour), notOnOrAfter: time.Now().Add(-time.Hour)}, "request-1"},
		{"audience", samlResponseOptions{requestID: "request-1", signAssertion: true, audience: "https://other.example.com"}, "request-1"},
		{"issuer", samlResponseOptions{requestID: "request-1", signAssertion: true, issuer: "https://evil.example.com"}, "request-1"},
		{"in_response_to", samlResponseOptions{requestID: "other-request", signAssertion: true}, "request-1"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			content := fixture.responseXML(t, testCase.options)
			if _, err := ParseSAMLResponse(fixture.config, content, testCase.request); err == nil {
				t.Fatalf("%s response accepted", testCase.name)
			}
		})
	}

	// IdP-initiated responses (empty expected request id) are accepted.
	if _, err := ParseSAMLResponse(fixture.config, fixture.responseXML(t, samlResponseOptions{signAssertion: true}), ""); err != nil {
		t.Fatalf("IdP-initiated response rejected: %v", err)
	}
	// Metadata and AuthnRequest construction.
	metadata, err := SAMLMetadata(fixture.config)
	if err != nil || !strings.Contains(metadata, "https://sp.example.com/acs/") {
		t.Fatalf("metadata = %q, %v", metadata, err)
	}
	requestID, requestXML, redirectURL, err := BuildSAMLAuthnRequest(fixture.config, "relay-1")
	if err != nil {
		t.Fatal(err)
	}
	if requestID == "" || !strings.Contains(requestXML, "AuthnRequest") || !strings.Contains(requestXML, "https://sp.example.com/acs/") {
		t.Fatalf("AuthnRequest = %q/%q", requestID, requestXML)
	}
	parsedURL, err := url.Parse(redirectURL)
	if err != nil || parsedURL.Query().Get("SAMLRequest") == "" || parsedURL.Query().Get("RelayState") != "relay-1" {
		t.Fatalf("redirect URL = %q, %v", redirectURL, err)
	}
	if _, err := (&SAMLConfig{}).normalize(); err == nil {
		t.Fatal("empty SAML config accepted")
	}
	if _, err := SAMLMetadata(SAMLConfig{}); err == nil {
		t.Fatal("metadata with empty entity accepted")
	}
	if _, _, _, err := BuildSAMLAuthnRequest(SAMLConfig{EntityID: "x", SSOURL: "https://idp", ACSURL: "https://sp"}, ""); err == nil {
		t.Fatal("AuthnRequest without certificate accepted")
	}
	if _, err := ParseSAMLResponse(fixture.config, []byte("<not-saml>"), ""); err == nil {
		t.Fatal("malformed XML accepted")
	}
	if _, err := ParseSAMLResponse(fixture.config, []byte("<Response/>"), ""); err == nil {
		t.Fatal("empty Response accepted")
	}
	// Signature algorithm/canonicalization failures.
	bad := bytes.Replace(content, []byte("xml-exc-c14n#"), []byte("unknown-c14n"), 1)
	if _, err := ParseSAMLResponse(fixture.config, bad, "request-1"); err == nil {
		t.Fatal("unknown canonicalization algorithm accepted")
	}
}

func TestParseSAMLResponseSignedResponse(t *testing.T) {
	fixture := newSAMLFixture(t)
	content := fixture.responseXML(t, samlResponseOptions{
		requestID: "request-2", signResponse: true, email: "bob@example.com",
		attributes: map[string]string{"email": "bob@example.com", "uid": "bob"},
	})
	user, err := ParseSAMLResponse(fixture.config, content, "request-2")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "bob@example.com" || user.Username != "bob" || user.NameID != "bob@example.com" {
		t.Fatalf("response-signed user = %+v", user)
	}
	// Tampering the unsigned assertion inside a signed response breaks the
	// Response digest.
	tampered := bytes.Replace(content, []byte(">bob@example.com</saml:NameID>"), []byte(">eve@example.com</saml:NameID>"), 1)
	if _, err := ParseSAMLResponse(fixture.config, tampered, "request-2"); err == nil {
		t.Fatal("tampered response-signed assertion accepted")
	}
	// Multiple assertions are rejected to prevent signature wrapping.
	start := bytes.Index(content, []byte("<saml:Assertion"))
	end := bytes.Index(content, []byte("</saml:Assertion>"))
	if start < 0 || end < 0 {
		t.Fatal("assertion not found in response")
	}
	assertion := content[start : end+len("</saml:Assertion>")]
	duplicated := bytes.Replace(content, []byte("</samlp:Response>"), append(append([]byte{}, assertion...), []byte("</samlp:Response>")...), 1)
	if _, err := ParseSAMLResponse(fixture.config, duplicated, "request-2"); err == nil {
		t.Fatal("response with multiple assertions accepted")
	}
}

func decodeSAMLRequest(t *testing.T, encoded string) string {
	t.Helper()
	compressed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	reader := flate.NewReader(bytes.NewReader(compressed))
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSAMLLoginHandlers(t *testing.T) {
	connection, ctx := setup(t)
	fixture := newSAMLFixture(t)
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	start, callback := SAMLLoginHandlers(SAMLOptions{Config: fixture.config})
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) { start(w, &web.Request{Request: r}) })
	mux.HandleFunc("/acs/", func(w http.ResponseWriter, r *http.Request) { callback(w, &web.Request{Request: r}) })
	handler := manager.Middleware(Middleware(mux))

	startRecorder := httptest.NewRecorder()
	handler.ServeHTTP(startRecorder, httptest.NewRequest(http.MethodGet, "/start?next=/dashboard", nil))
	if startRecorder.Code != http.StatusFound {
		t.Fatalf("start status = %d %s", startRecorder.Code, startRecorder.Body.String())
	}
	location, err := url.Parse(startRecorder.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	requestXML := decodeSAMLRequest(t, location.Query().Get("SAMLRequest"))
	var authn struct {
		ID string `xml:"ID,attr"`
	}
	if err := xml.Unmarshal([]byte(requestXML), &authn); err != nil || authn.ID == "" {
		t.Fatalf("AuthnRequest = %q, %v", requestXML, err)
	}
	relayState := location.Query().Get("RelayState")
	var stateCookie *http.Cookie
	for _, cookie := range startRecorder.Result().Cookies() {
		if cookie.Name == "foundry_saml_state" {
			stateCookie = cookie
		}
	}
	if stateCookie == nil || !stateCookie.HttpOnly {
		t.Fatalf("state cookie = %+v", stateCookie)
	}
	responseXML := fixture.responseXML(t, samlResponseOptions{
		requestID: authn.ID, signAssertion: true, email: "saml@example.com",
		attributes: map[string]string{"email": "saml@example.com", "username": "samluser"},
	})
	form := url.Values{
		"SAMLResponse": {base64.StdEncoding.EncodeToString(responseXML)},
		"RelayState":   {relayState},
	}
	callbackRequest := httptest.NewRequest(http.MethodPost, "/acs/", strings.NewReader(form.Encode()))
	callbackRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	callbackRequest.AddCookie(stateCookie)
	callbackRecorder := httptest.NewRecorder()
	handler.ServeHTTP(callbackRecorder, callbackRequest)
	if callbackRecorder.Code != http.StatusFound || callbackRecorder.Header().Get("Location") != "/dashboard" {
		t.Fatalf("callback = %d location=%q body=%s", callbackRecorder.Code, callbackRecorder.Header().Get("Location"), callbackRecorder.Body.String())
	}
	user, err := findUserByEmailAddress(ctx, "saml@example.com")
	if err != nil || user == nil || user.Username != "samluser" || user.HasUsablePassword() {
		t.Fatalf("SAML user = %+v, %v", user, err)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range callbackRecorder.Result().Cookies() {
		if cookie.Name == "sessionid" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("SAML login did not create a session")
	}
	values, found, err := store.Load(ctx, sessionCookie.Value)
	if err != nil || !found || values[SessionKey] != UserIDString(user.ID) || values[SessionBackendKey] != "auth.saml" {
		t.Fatalf("SAML session = %v, %v", values, err)
	}
	// Reusing the same state cookie and response is rejected (replay).
	replayRequest := httptest.NewRequest(http.MethodPost, "/acs/", strings.NewReader(form.Encode()))
	replayRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	replayRequest.AddCookie(stateCookie)
	replayRecorder := httptest.NewRecorder()
	handler.ServeHTTP(replayRecorder, replayRequest)
	if replayRecorder.Code != http.StatusBadRequest || !strings.Contains(replayRecorder.Body.String(), "already been used") {
		t.Fatalf("replayed SAML response = %d %s", replayRecorder.Code, replayRecorder.Body.String())
	}
	// Missing cookie, wrong RelayState and GET callback are rejected.
	withoutCookie := httptest.NewRecorder()
	handler.ServeHTTP(withoutCookie, callbackRequest.Clone(context.Background()))
	if withoutCookie.Code != http.StatusBadRequest {
		t.Fatalf("callback without state cookie = %d", withoutCookie.Code)
	}
	badRelayRequest := httptest.NewRequest(http.MethodPost, "/acs/", strings.NewReader(url.Values{
		"SAMLResponse": {base64.StdEncoding.EncodeToString(responseXML)}, "RelayState": {"wrong"},
	}.Encode()))
	badRelayRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRelayRequest.AddCookie(stateCookie)
	badRelayRecorder := httptest.NewRecorder()
	handler.ServeHTTP(badRelayRecorder, badRelayRequest)
	if badRelayRecorder.Code != http.StatusBadRequest {
		t.Fatalf("callback with bad RelayState = %d", badRelayRecorder.Code)
	}
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, httptest.NewRequest(http.MethodGet, "/acs/", nil))
	if getRecorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET callback = %d", getRecorder.Code)
	}
}
