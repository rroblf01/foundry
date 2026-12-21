package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"math/big"
	"strings"
	"testing"
	"time"
)

func newSPKeyFixture(t *testing.T) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: bigInt(99),
		Subject:      pkix.Name{CommonName: "sp.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, certificate
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	return append(append([]byte(nil), data...), bytes.Repeat([]byte{byte(padding)}, padding)...)
}

func encryptSAMLFragment(t *testing.T, plaintext string, certificate *x509.Certificate, rsaOAEP bool) string {
	t.Helper()
	sessionKey := make([]byte, 32)
	if _, err := rand.Read(sessionKey); err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(sessionKey)
	if err != nil {
		t.Fatal(err)
	}
	padded := pkcs7Pad([]byte(plaintext), aes.BlockSize)
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)
	toEncrypt := append(append([]byte(nil), iv...), ciphertext...)
	publicKey := certificate.PublicKey.(*rsa.PublicKey)
	var encryptedKey []byte
	keyAlgorithm := "http://www.w3.org/2001/04/xmlenc#rsa-1_5"
	if rsaOAEP {
		keyAlgorithm = "http://www.w3.org/2009/xmlenc11#rsa-oaep"
		encryptedKey, err = rsa.EncryptOAEP(sha256.New(), rand.Reader, publicKey, sessionKey, nil)
	} else {
		encryptedKey, err = rsa.EncryptPKCS1v15(rand.Reader, publicKey, sessionKey)
	}
	if err != nil {
		t.Fatal(err)
	}
	digestMethod := ""
	if rsaOAEP {
		digestMethod = `<ds:DigestMethod xmlns:ds="http://www.w3.org/2000/09/xmldsig#" Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/>`
	}
	return `<xenc:EncryptedData xmlns:xenc="http://www.w3.org/2001/04/xmlenc#" Type="http://www.w3.org/2001/04/xmlenc#Element">` +
		`<xenc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/>` +
		`<ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><xenc:EncryptedKey>` +
		`<xenc:EncryptionMethod Algorithm="` + keyAlgorithm + `">` + digestMethod + `</xenc:EncryptionMethod>` +
		`<xenc:CipherData><xenc:CipherValue>` + base64.StdEncoding.EncodeToString(encryptedKey) + `</xenc:CipherValue></xenc:CipherData>` +
		`</xenc:EncryptedKey></ds:KeyInfo>` +
		`<xenc:CipherData><xenc:CipherValue>` + base64.StdEncoding.EncodeToString(toEncrypt) + `</xenc:CipherValue></xenc:CipherData>` +
		`</xenc:EncryptedData>`
}

func extractElement(t *testing.T, xmlText, startTag, endTag string) string {
	t.Helper()
	start := strings.Index(xmlText, startTag)
	if start < 0 {
		t.Fatalf("missing %s in %s", startTag, xmlText)
	}
	end := strings.Index(xmlText[start:], endTag)
	if end < 0 {
		t.Fatalf("missing %s in %s", endTag, xmlText)
	}
	return xmlText[start : start+end+len(endTag)]
}

func TestSAMLEncryptedAssertionAndNameID(t *testing.T) {
	fixture := newSAMLFixture(t)
	spKey, spCert := newSPKeyFixture(t)
	config := fixture.config
	config.SPPrivateKey = spKey
	config.SPCertificate = spCert

	// Encrypted assertion signed inside the ciphertext (RSA-OAEP key transport).
	plainResponse := string(fixture.responseXML(t, samlResponseOptions{requestID: "req-1"}))
	assertion := extractElement(t, plainResponse, `<saml:Assertion`, `</saml:Assertion>`)
	signedAssertion := fixture.signSubtree(t, assertion, "#_assert1")
	encryptedAssertion := `<saml:EncryptedAssertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">` +
		encryptSAMLFragment(t, signedAssertion, spCert, true) + `</saml:EncryptedAssertion>`
	response := strings.Replace(plainResponse, assertion, encryptedAssertion, 1)
	user, err := ParseSAMLResponse(config, []byte(response), "req-1")
	if err != nil {
		t.Fatalf("encrypted assertion: %v", err)
	}
	if user.Email != "alice@example.com" || user.Username != "alice" {
		t.Fatalf("encrypted assertion user = %+v", user)
	}
	// Without the SP private key decryption fails.
	noKey := fixture.config
	if _, err := ParseSAMLResponse(noKey, []byte(response), "req-1"); err == nil {
		t.Fatal("encrypted assertion accepted without SP key")
	}

	// Encrypted NameID with RSA PKCS#1 v1.5 key transport.
	plainResponse = string(fixture.responseXML(t, samlResponseOptions{requestID: "req-2"}))
	assertion = extractElement(t, plainResponse, `<saml:Assertion`, `</saml:Assertion>`)
	nameID := extractElement(t, assertion, `<saml:NameID`, `</saml:NameID>`)
	encryptedID := `<saml:EncryptedID>` + encryptSAMLFragment(t, nameID, spCert, false) + `</saml:EncryptedID>`
	assertionWithEncryptedID := strings.Replace(assertion, nameID, encryptedID, 1)
	signedEncryptedID := fixture.signSubtree(t, assertionWithEncryptedID, "#_assert1")
	response = strings.Replace(plainResponse, assertion, signedEncryptedID, 1)
	user, err = ParseSAMLResponse(config, []byte(response), "req-2")
	if err != nil {
		t.Fatalf("encrypted NameID: %v", err)
	}
	if user.NameID != "alice@example.com" || user.Email != "alice@example.com" {
		t.Fatalf("encrypted NameID user = %+v", user)
	}
}

func TestSAMLSingleLogout(t *testing.T) {
	fixture := newSAMLFixture(t)
	config := fixture.config
	config.SLOURL = "https://idp.example.com/slo"
	config.SPSLOURL = "https://idp.example.com/slo"
	config.SPPrivateKey = fixture.key
	config.SPCertificate = fixture.certificate

	buildConfig := config
	buildConfig.EntityID = config.IdPEntityID
	requestID, requestXML, redirectURL, err := BuildSAMLLogoutRequest(buildConfig, "alice@example.com", "session-1", "relay")
	if err != nil {
		t.Fatal(err)
	}
	if requestID == "" || !strings.Contains(requestXML, "LogoutRequest") || !strings.Contains(requestXML, "session-1") ||
		!strings.Contains(redirectURL, "SAMLRequest=") {
		t.Fatalf("logout request = %q / %q / %q", requestID, requestXML, redirectURL)
	}
	parsed, err := ParseSAMLLogoutRequest(config, []byte(requestXML))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.NameID != "alice@example.com" || parsed.SessionIndex != "session-1" || parsed.ID != requestID {
		t.Fatalf("parsed logout request = %+v", parsed)
	}
	tampered := strings.Replace(requestXML, "alice@example.com", "bob@example.com", 1)
	if _, err := ParseSAMLLogoutRequest(config, []byte(tampered)); err == nil {
		t.Fatal("tampered LogoutRequest accepted")
	}

	responseID, responseXML, responseURL, err := BuildSAMLLogoutResponse(buildConfig, requestID, "", "relay")
	if err != nil {
		t.Fatal(err)
	}
	if responseID == "" || !strings.Contains(responseXML, "LogoutResponse") || !strings.Contains(responseURL, "SAMLResponse=") {
		t.Fatalf("logout response = %q / %q", responseID, responseXML)
	}
	if err := ParseSAMLLogoutResponse(config, []byte(responseXML), requestID); err != nil {
		t.Fatal(err)
	}
	if err := ParseSAMLLogoutResponse(config, []byte(responseXML), "other"); err == nil {
		t.Fatal("LogoutResponse InResponseTo mismatch accepted")
	}
	metadata, err := SAMLMetadata(config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(metadata, "SingleLogoutService") || !strings.Contains(metadata, "KeyDescriptor use=\"encryption\"") ||
		!strings.Contains(metadata, base64.StdEncoding.EncodeToString(fixture.certificate.Raw)) {
		t.Fatalf("SP metadata missing SLO/encryption key: %s", metadata)
	}
}

func TestSAMLArtifactBinding(t *testing.T) {
	fixture := newSAMLFixture(t)
	config := fixture.config
	config.ArtifactResolutionURL = "https://idp.example.com/artifact"
	config.SPPrivateKey = fixture.key
	raw := make([]byte, 44)
	binary.BigEndian.PutUint16(raw[:2], 0x0004)
	copy(raw[2:], bytes.Repeat([]byte{7}, 42))
	artifact := base64.StdEncoding.EncodeToString(raw)
	if !ValidSAMLArtifact(artifact) || ValidSAMLArtifact("not-an-artifact") {
		t.Fatal("artifact validation failed")
	}
	resolveID, resolveXML, err := BuildSAMLArtifactResolve(config, artifact)
	if err != nil {
		t.Fatal(err)
	}
	if resolveID == "" || !strings.Contains(resolveXML, "ArtifactResolve") || !strings.Contains(resolveXML, artifact) {
		t.Fatalf("ArtifactResolve = %q / %q", resolveID, resolveXML)
	}
	responseXML := string(fixture.responseXML(t, samlResponseOptions{signAssertion: true}))
	artifactResponse := `<samlp:ArtifactResponse xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_artifactresp" Version="2.0" IssueInstant="` +
		time.Now().UTC().Format(time.RFC3339) + `" InResponseTo="` + escapeXMLAttr(resolveID) + `"><saml:Issuer>https://idp.example.com</saml:Issuer><samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></samlp:Status>` +
		responseXML + `</samlp:ArtifactResponse>`
	user, err := ParseSAMLArtifactResponse(config, []byte(artifactResponse), resolveID)
	if err != nil {
		t.Fatalf("ArtifactResponse: %v", err)
	}
	if user.Email != "alice@example.com" {
		t.Fatalf("artifact user = %+v", user)
	}
	if _, err := ParseSAMLArtifactResponse(config, []byte(artifactResponse), "wrong"); err == nil {
		t.Fatal("ArtifactResponse InResponseTo mismatch accepted")
	}
}

func TestSAMLIdPMetadataParsing(t *testing.T) {
	fixture := newSAMLFixture(t)
	cert := base64.StdEncoding.EncodeToString(fixture.certificate.Raw)
	metadataXML := `<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#" entityID="https://idp.example.com">` +
		`<md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">` +
		`<md:KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>` + cert + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>` +
		`<md:KeyDescriptor use="encryption"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>` + cert + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>` +
		`<md:NameIDFormat>urn:oasis:names:tc:SAML:2.0:nameid-format:persistent</md:NameIDFormat>` +
		`<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.com/sso/redirect"/>` +
		`<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.example.com/sso/post"/>` +
		`<md:SingleLogoutService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.com/slo"/>` +
		`<md:ArtifactResolutionService Binding="urn:oasis:names:tc:SAML:2.0:bindings:SOAP" Location="https://idp.example.com/artifact"/>` +
		`</md:IDPSSODescriptor></md:EntityDescriptor>`
	meta, err := ParseSAMLIdPMetadata([]byte(metadataXML))
	if err != nil {
		t.Fatal(err)
	}
	if meta.EntityID != "https://idp.example.com" || meta.SSOURL != "https://idp.example.com/sso/redirect" ||
		meta.SLOURL != "https://idp.example.com/slo" || meta.ArtifactResolutionURL != "https://idp.example.com/artifact" ||
		len(meta.SigningCertificates) != 1 || len(meta.EncryptionCertificates) != 1 || len(meta.NameIDFormats) != 1 {
		t.Fatalf("metadata = %+v", meta)
	}
	config, err := SAMLConfigFromIdPMetadata(SAMLConfig{EntityID: "https://sp.example.com", ACSURL: "https://sp.example.com/acs/"}, []byte(metadataXML))
	if err != nil {
		t.Fatal(err)
	}
	if config.IdPEntityID != "https://idp.example.com" || config.SSOURL != "https://idp.example.com/sso/redirect" ||
		config.SLOURL != "https://idp.example.com/slo" || config.ArtifactResolutionURL != "https://idp.example.com/artifact" ||
		config.IdPCertificate == nil || config.NameIDFormat != "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent" {
		t.Fatalf("config from metadata = %+v", config)
	}
	if _, err := ParseSAMLIdPMetadata([]byte(`<EntityDescriptor/>`)); err == nil {
		t.Fatal("metadata without IDPSSODescriptor accepted")
	}
	if _, err := ParseSAMLIdPMetadata([]byte(`<EntityDescriptor entityID="x"><IDPSSODescriptor><SingleSignOnService Location="https://idp"/></IDPSSODescriptor></EntityDescriptor>`)); err == nil {
		t.Fatal("metadata without certificate accepted")
	}
}

func bigInt(value int64) *big.Int { return big.NewInt(value) }
