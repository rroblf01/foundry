package auth

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/oauth"
	"github.com/rroblf01/foundry/v3/web"
)

// SAMLConfig configures the SAML 2.0 service-provider subset. It supports
// SP-initiated SSO using the HTTP-Redirect AuthnRequest binding and the
// HTTP-POST Response binding, with RSA XMLDSig verification of signed
// Responses or Assertions.
type SAMLConfig struct {
	// EntityID is the service provider entity id (also used as default ACSURL
	// when ACSURL is empty is NOT assumed; set ACSURL explicitly).
	EntityID string
	// IdPEntityID, when set, must match the Response/Assertion Issuer.
	IdPEntityID string
	// SSOURL is the IdP single sign-on endpoint.
	SSOURL string
	// ACSURL is the Assertion Consumer Service URL (the callback endpoint).
	ACSURL string
	// IdPCertificate verifies signed SAML responses/assertions.
	IdPCertificate *x509.Certificate
	// IdPCertificatePEM is an alternative to IdPCertificate.
	IdPCertificatePEM string
	// NameIDFormat defaults to urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress.
	NameIDFormat string
	// Attribute names used to map assertion attributes. Defaults: email,
	// username/uid, givenName/firstName, sn/lastName.
	EmailAttribute     string
	UsernameAttribute  string
	FirstNameAttribute string
	LastNameAttribute  string
	// ClockSkew overrides the allowed clock skew for NotBefore/NotOnOrAfter.
	ClockSkew time.Duration
	// SLOURL is the IdP Single Logout endpoint.
	SLOURL string
	// SPSLOURL is the service-provider Single Logout endpoint advertised in
	// metadata and expected as the Destination of IdP LogoutRequest messages.
	SPSLOURL string
	// ArtifactResolutionURL is the IdP artifact resolution endpoint.
	ArtifactResolutionURL string
	// SPPrivateKey decrypts encrypted assertions/NameIDs and signs SP
	// requests when set.
	SPPrivateKey *rsa.PrivateKey
	// SPPrivateKeyPEM is an alternative to SPPrivateKey (PKCS#1 or PKCS#8).
	SPPrivateKeyPEM string
	// SPCertificate is advertised in SP metadata for assertion encryption.
	SPCertificate *x509.Certificate
	// SPCertificatePEM is an alternative to SPCertificate.
	SPCertificatePEM string
}

func (config SAMLConfig) normalize() (SAMLConfig, error) {
	if strings.TrimSpace(config.EntityID) == "" {
		return config, errors.New("auth: SAML EntityID is required")
	}
	if strings.TrimSpace(config.SSOURL) == "" {
		return config, errors.New("auth: SAML SSOURL is required")
	}
	if strings.TrimSpace(config.ACSURL) == "" {
		return config, errors.New("auth: SAML ACSURL is required")
	}
	if config.NameIDFormat == "" {
		config.NameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	}
	if config.EmailAttribute == "" {
		config.EmailAttribute = "email"
	}
	if config.UsernameAttribute == "" {
		config.UsernameAttribute = "username"
	}
	if config.FirstNameAttribute == "" {
		config.FirstNameAttribute = "firstName"
	}
	if config.LastNameAttribute == "" {
		config.LastNameAttribute = "lastName"
	}
	if config.ClockSkew <= 0 {
		config.ClockSkew = 2 * time.Minute
	}
	if config.IdPCertificate == nil && strings.TrimSpace(config.IdPCertificatePEM) != "" {
		block, _ := pem.Decode([]byte(config.IdPCertificatePEM))
		if block == nil || block.Type != "CERTIFICATE" {
			return config, errors.New("auth: invalid SAML IdP certificate PEM")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return config, fmt.Errorf("auth: parse SAML IdP certificate: %w", err)
		}
		config.IdPCertificate = certificate
	}
	if config.IdPCertificate == nil {
		return config, errors.New("auth: SAML IdPCertificate is required")
	}
	if config.SPPrivateKey == nil && strings.TrimSpace(config.SPPrivateKeyPEM) != "" {
		block, _ := pem.Decode([]byte(config.SPPrivateKeyPEM))
		if block == nil {
			return config, errors.New("auth: invalid SAML SP private key PEM")
		}
		key, err := parseRSAPrivateKey(block.Bytes)
		if err != nil {
			return config, fmt.Errorf("auth: parse SAML SP private key: %w", err)
		}
		config.SPPrivateKey = key
	}
	if config.SPCertificate == nil && strings.TrimSpace(config.SPCertificatePEM) != "" {
		block, _ := pem.Decode([]byte(config.SPCertificatePEM))
		if block == nil || block.Type != "CERTIFICATE" {
			return config, errors.New("auth: invalid SAML SP certificate PEM")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return config, fmt.Errorf("auth: parse SAML SP certificate: %w", err)
		}
		config.SPCertificate = certificate
	}
	return config, nil
}

// SAMLUser is the identity claim set extracted from a verified assertion.
type SAMLUser struct {
	NameID       string
	SessionIndex string
	Email        string
	Username     string
	FirstName    string
	LastName     string
	Attributes   map[string][]string
}

func newSAMLRequestID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "_" + hex.EncodeToString(raw[:]), nil
}

// BuildSAMLAuthnRequest creates an AuthnRequest, its XML and the HTTP-Redirect
// URL containing the deflated, base64-encoded request.
func BuildSAMLAuthnRequest(config SAMLConfig, relayState string) (string, string, string, error) {
	config, err := config.normalize()
	if err != nil {
		return "", "", "", err
	}
	requestID, err := newSAMLRequestID()
	if err != nil {
		return "", "", "", err
	}
	issueInstant := time.Now().UTC().Format(time.RFC3339)
	xmlText := fmt.Sprintf(
		`<samlp:AuthnRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s" Destination="%s" ProtocolBinding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" AssertionConsumerServiceURL="%s"><saml:Issuer>%s</saml:Issuer><samlp:NameIDPolicy Format="%s" AllowCreate="true"/></samlp:AuthnRequest>`,
		escapeXMLAttr(requestID), escapeXMLAttr(issueInstant), escapeXMLAttr(config.SSOURL),
		escapeXMLAttr(config.ACSURL), escapeXMLText(config.EntityID), escapeXMLAttr(config.NameIDFormat),
	)
	var compressed bytes.Buffer
	writer, err := flate.NewWriter(&compressed, flate.DefaultCompression)
	if err != nil {
		return "", "", "", err
	}
	if _, err := writer.Write([]byte(xmlText)); err != nil {
		return "", "", "", err
	}
	if err := writer.Close(); err != nil {
		return "", "", "", err
	}
	encoded := base64.StdEncoding.EncodeToString(compressed.Bytes())
	target, err := url.Parse(config.SSOURL)
	if err != nil {
		return "", "", "", err
	}
	query := target.Query()
	query.Set("SAMLRequest", encoded)
	if relayState != "" {
		query.Set("RelayState", relayState)
	}
	target.RawQuery = query.Encode()
	return requestID, xmlText, target.String(), nil
}

// SAMLMetadata returns SP metadata XML advertising the entity id and ACS.
func SAMLMetadata(config SAMLConfig) (string, error) {
	config, err := config.normalizeNoCertificate()
	if err != nil {
		return "", err
	}
	keyDescriptor := ""
	if config.SPCertificate != nil {
		keyDescriptor = `<md:KeyDescriptor use="encryption"><ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:X509Data><ds:X509Certificate>` +
			base64.StdEncoding.EncodeToString(config.SPCertificate.Raw) +
			`</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>`
	}
	slo := ""
	if strings.TrimSpace(config.SPSLOURL) != "" {
		slo = `<md:SingleLogoutService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="` +
			escapeXMLAttr(config.SPSLOURL) + `"/>`
	}
	return fmt.Sprintf(
		`<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s"><md:SPSSODescriptor AuthnRequestsSigned="false" WantAssertionsSigned="true" protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">%s<md:NameIDFormat>%s</md:NameIDFormat>%s<md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="%s" index="1" isDefault="true"/></md:SPSSODescriptor></md:EntityDescriptor>`,
		escapeXMLAttr(config.EntityID), keyDescriptor, escapeXMLText(config.NameIDFormat), slo, escapeXMLAttr(config.ACSURL),
	), nil
}

func (config SAMLConfig) normalizeNoCertificate() (SAMLConfig, error) {
	if strings.TrimSpace(config.EntityID) == "" {
		return config, errors.New("auth: SAML EntityID is required")
	}
	if strings.TrimSpace(config.ACSURL) == "" {
		return config, errors.New("auth: SAML ACSURL is required")
	}
	if config.NameIDFormat == "" {
		config.NameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	}
	if config.SPCertificate == nil && strings.TrimSpace(config.SPCertificatePEM) != "" {
		block, _ := pem.Decode([]byte(config.SPCertificatePEM))
		if block == nil || block.Type != "CERTIFICATE" {
			return config, errors.New("auth: invalid SAML SP certificate PEM")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return config, fmt.Errorf("auth: parse SAML SP certificate: %w", err)
		}
		config.SPCertificate = certificate
	}
	return config, nil
}

// ParseSAMLResponse verifies a base64-decoded SAML Response containing a
// signed Response or Assertion and returns the authenticated identity.
// expectedRequestID may be empty for IdP-initiated responses; when set, the
// Response or SubjectConfirmationData InResponseTo must match it.
func ParseSAMLResponse(config SAMLConfig, content []byte, expectedRequestID string) (*SAMLUser, error) {
	config, err := config.normalize()
	if err != nil {
		return nil, err
	}
	root, err := parseSAMLXML(content)
	if err != nil {
		return nil, err
	}
	return parseSAMLResponseRoot(config, root, root, expectedRequestID)
}

func parseSAMLResponseRoot(config SAMLConfig, root, documentRoot *samlXMLNode, expectedRequestID string) (*SAMLUser, error) {
	if root.Local != "Response" {
		return nil, fmt.Errorf("auth: expected SAML Response root, got %s", root.Local)
	}
	now := time.Now().UTC()
	if destination, ok := root.attr("Destination"); ok && destination != "" && destination != config.ACSURL {
		return nil, errors.New("auth: SAML Response Destination mismatch")
	}
	status := root.first("Status")
	if status == nil {
		return nil, errors.New("auth: SAML Response has no Status")
	}
	statusCode := status.first("StatusCode")
	if statusCode == nil {
		return nil, errors.New("auth: SAML Response has no StatusCode")
	}
	value, _ := statusCode.attr("Value")
	if !strings.HasSuffix(value, ":Success") && value != "urn:oasis:names:tc:SAML:2.0:status:Success" {
		return nil, fmt.Errorf("auth: SAML Response status is %q", value)
	}

	responseSigned := false
	if signature := root.first("Signature"); signature != nil {
		if err := verifySAMLElementSignature(documentRoot, root, signature, config.IdPCertificate); err != nil {
			return nil, fmt.Errorf("auth: SAML Response signature: %w", err)
		}
		responseSigned = true
	}
	assertions := root.all("Assertion")
	encryptedAssertions := root.all("EncryptedAssertion")
	if len(encryptedAssertions) > 0 {
		if len(assertions) > 0 {
			return nil, errors.New("auth: SAML Response must contain exactly one Assertion")
		}
		for _, encrypted := range encryptedAssertions {
			decrypted, err := decryptSAMLEncryptedElement(encrypted, config.SPPrivateKey)
			if err != nil {
				return nil, fmt.Errorf("auth: decrypt SAML EncryptedAssertion: %w", err)
			}
			assertions = append(assertions, decrypted)
		}
	}
	if len(assertions) != 1 {
		return nil, fmt.Errorf("auth: SAML Response must contain exactly one Assertion, got %d", len(assertions))
	}
	assertion := assertions[0]
	assertionRoot := documentRoot
	if assertion.Parent == nil || assertion != root {
		if assertion.Parent == nil {
			assertionRoot = assertion
		}
	}
	assertionSigned := false
	if signature := assertion.first("Signature"); signature != nil {
		if err := verifySAMLElementSignature(assertionRoot, assertion, signature, config.IdPCertificate); err != nil {
			return nil, fmt.Errorf("auth: SAML Assertion signature: %w", err)
		}
		assertionSigned = true
	}
	if !responseSigned && !assertionSigned {
		return nil, errors.New("auth: SAML Response and Assertion are unsigned")
	}
	if responseIssuer := root.first("Issuer"); responseIssuer != nil && config.IdPEntityID != "" &&
		strings.TrimSpace(responseIssuer.text()) != config.IdPEntityID {
		return nil, errors.New("auth: SAML Response Issuer mismatch")
	}
	return parseSAMLAssertion(root, assertion, config, expectedRequestID, now)
}
func parseSAMLAssertion(root, assertion *samlXMLNode, config SAMLConfig, expectedRequestID string, now time.Time) (*SAMLUser, error) {
	issuer := assertion.first("Issuer")
	if issuer == nil {
		return nil, errors.New("auth: SAML Assertion has no Issuer")
	}
	if config.IdPEntityID != "" && strings.TrimSpace(issuer.text()) != config.IdPEntityID {
		return nil, errors.New("auth: SAML Assertion Issuer mismatch")
	}
	conditions := assertion.first("Conditions")
	if conditions == nil {
		return nil, errors.New("auth: SAML Assertion has no Conditions")
	}
	skew := config.ClockSkew
	if raw, ok := conditions.attr("NotBefore"); ok && raw != "" {
		stamp, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, errors.New("auth: invalid SAML NotBefore")
		}
		if now.Add(skew).Before(stamp) {
			return nil, errors.New("auth: SAML Assertion is not yet valid")
		}
	}
	notOnOrAfter, hasExpiry := conditions.attr("NotOnOrAfter")
	if !hasExpiry || notOnOrAfter == "" {
		return nil, errors.New("auth: SAML Assertion has no Conditions NotOnOrAfter")
	}
	expiresAt, err := time.Parse(time.RFC3339, notOnOrAfter)
	if err != nil {
		return nil, errors.New("auth: invalid SAML NotOnOrAfter")
	}
	if !now.Add(-skew).Before(expiresAt) {
		return nil, errors.New("auth: SAML Assertion has expired")
	}
	audienceRestriction := conditions.first("AudienceRestriction")
	if audienceRestriction != nil {
		audiences := audienceRestriction.all("Audience")
		matched := false
		for _, audience := range audiences {
			if strings.TrimSpace(audience.text()) == config.EntityID {
				matched = true
				break
			}
		}
		if !matched {
			return nil, errors.New("auth: SAML Audience mismatch")
		}
	} else {
		return nil, errors.New("auth: SAML Assertion has no AudienceRestriction")
	}
	subject := assertion.first("Subject")
	if subject == nil {
		return nil, errors.New("auth: SAML Assertion has no Subject")
	}
	nameID := subject.first("NameID")
	if nameID == nil {
		if encryptedID := subject.first("EncryptedID"); encryptedID != nil {
			decrypted, err := decryptSAMLEncryptedElement(encryptedID, config.SPPrivateKey)
			if err != nil {
				return nil, fmt.Errorf("auth: decrypt SAML EncryptedID: %w", err)
			}
			nameID = findFirstSAMLNode(decrypted, "NameID")
			if nameID == nil && decrypted.Local == "NameID" {
				nameID = decrypted
			}
		}
	}
	if nameID == nil || strings.TrimSpace(nameID.text()) == "" {
		return nil, errors.New("auth: SAML Subject has no NameID")
	}
	responseInResponseTo, _ := root.attr("InResponseTo")
	if expectedRequestID != "" {
		matched := false
		if responseInResponseTo != "" {
			if responseInResponseTo != expectedRequestID {
				return nil, errors.New("auth: SAML InResponseTo mismatch")
			}
			matched = true
		}
		if confirmation := subject.first("SubjectConfirmation"); confirmation != nil {
			if data := confirmation.first("SubjectConfirmationData"); data != nil {
				if recipient, ok := data.attr("Recipient"); ok && recipient != "" && recipient != config.ACSURL {
					return nil, errors.New("auth: SAML Recipient mismatch")
				}
				if inResponseTo, ok := data.attr("InResponseTo"); ok && inResponseTo != "" {
					if inResponseTo != expectedRequestID {
						return nil, errors.New("auth: SAML InResponseTo mismatch")
					}
					matched = true
				}
				if raw, ok := data.attr("NotOnOrAfter"); ok && raw != "" {
					stamp, err := time.Parse(time.RFC3339, raw)
					if err != nil || !now.Add(-skew).Before(stamp) {
						return nil, errors.New("auth: SAML Subject confirmation expired")
					}
				}
			}
		}
		if !matched {
			return nil, errors.New("auth: SAML Response has no matching InResponseTo")
		}
	}
	attributes := make(map[string][]string)
	for _, statement := range assertion.childrenNamed("AttributeStatement") {
		for _, attribute := range statement.childrenNamed("Attribute") {
			name, _ := attribute.attr("Name")
			if name == "" {
				continue
			}
			for _, value := range attribute.childrenNamed("AttributeValue") {
				attributes[name] = append(attributes[name], strings.TrimSpace(value.text()))
			}
		}
	}
	user := &SAMLUser{
		NameID:     strings.TrimSpace(nameID.text()),
		Attributes: attributes,
	}
	for _, statement := range assertion.childrenNamed("AuthnStatement") {
		if index, ok := statement.attr("SessionIndex"); ok {
			user.SessionIndex = index
		}
	}
	user.Email = NormalizeEmail(samlAttribute(attributes, config.EmailAttribute, "email", "mail"))
	if user.Email == "" && strings.Contains(user.NameID, "@") {
		user.Email = NormalizeEmail(user.NameID)
	}
	nameIDName := user.NameID
	if at := strings.Index(nameIDName, "@"); at > 0 {
		nameIDName = nameIDName[:at]
	}
	user.Username = sanitizeUsername(samlAttribute(attributes, config.UsernameAttribute, "username", "uid", "login"))
	if user.Username == "" {
		user.Username = sanitizeUsername(nameIDName)
	}
	user.FirstName = samlAttribute(attributes, config.FirstNameAttribute, "givenName", "firstName", "first_name")
	user.LastName = samlAttribute(attributes, config.LastNameAttribute, "sn", "lastName", "last_name", "surname")
	return user, nil
}

func samlAttribute(attributes map[string][]string, names ...string) string {
	for _, name := range names {
		if name == "" {
			continue
		}
		if values := attributes[name]; len(values) > 0 {
			return values[0]
		}
		for key, values := range attributes {
			lowerKey := strings.ToLower(key)
			lowerName := strings.ToLower(name)
			if lowerKey == lowerName || strings.HasSuffix(lowerKey, "/"+lowerName) ||
				strings.HasSuffix(lowerKey, ":"+lowerName) {
				if len(values) > 0 {
					return values[0]
				}
			}
		}
	}
	return ""
}

// ---- XMLDSig verification ----

const (
	xmlDSigNamespace = "http://www.w3.org/2000/09/xmldsig#"
	excC14NAlgorithm = "http://www.w3.org/2001/10/xml-exc-c14n#"
	c14nAlgorithm    = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
)

func verifySAMLElementSignature(root, signedNode, signature *samlXMLNode, certificate *x509.Certificate) error {
	if certificate == nil {
		return errors.New("missing IdP certificate")
	}
	canonicalizationAlgorithm := c14nAlgorithm
	inclusivePrefixes := map[string]bool{}
	if signedInfo := signature.first("SignedInfo"); signedInfo != nil {
		if method := signedInfo.first("CanonicalizationMethod"); method != nil {
			if algorithm, ok := method.attr("Algorithm"); ok {
				canonicalizationAlgorithm = algorithm
			}
			if include := method.first("InclusiveNamespaces"); include != nil {
				if list, ok := include.attr("PrefixList"); ok {
					for _, prefix := range strings.Fields(list) {
						inclusivePrefixes[prefix] = true
					}
				}
			}
		}
	}
	signedInfo := signature.first("SignedInfo")
	if signedInfo == nil {
		return errors.New("Signature has no SignedInfo")
	}
	var canonicalizationOptions canonicalOptions
	switch canonicalizationAlgorithm {
	case excC14NAlgorithm:
		canonicalizationOptions = canonicalOptions{exclusive: true, inclusivePrefixes: inclusivePrefixes}
	case c14nAlgorithm:
		canonicalizationOptions = canonicalOptions{exclusive: false}
	default:
		return fmt.Errorf("unsupported canonicalization algorithm %q", canonicalizationAlgorithm)
	}
	signedInfoCanonical, err := canonicalizeXML(signedInfo, canonicalizationOptions)
	if err != nil {
		return err
	}
	signatureMethod := signedInfo.first("SignatureMethod")
	if signatureMethod == nil {
		return errors.New("SignedInfo has no SignatureMethod")
	}
	signatureAlgorithm, _ := signatureMethod.attr("Algorithm")
	hashAlgorithm, cryptoHash, err := xmldsigHash(signatureAlgorithm)
	if err != nil {
		return err
	}
	_ = hashAlgorithm
	signatureValueNode := signature.first("SignatureValue")
	if signatureValueNode == nil {
		return errors.New("Signature has no SignatureValue")
	}
	signatureBytes, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(signatureValueNode.text()), ""))
	if err != nil {
		return fmt.Errorf("invalid SignatureValue: %w", err)
	}
	publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("IdP certificate does not contain an RSA key")
	}
	digest := hashBytes(cryptoHash, signedInfoCanonical)
	if err := rsa.VerifyPKCS1v15(publicKey, cryptoHash, digest, signatureBytes); err != nil {
		return fmt.Errorf("invalid XMLDSig signature: %w", err)
	}
	references := signedInfo.all("Reference")
	if len(references) == 0 {
		return errors.New("SignedInfo has no Reference")
	}
	for _, reference := range references {
		if err := verifySAMLReference(root, signedNode, signature, reference); err != nil {
			return err
		}
	}
	return nil
}

func verifySAMLReference(root, signedNode, signature, reference *samlXMLNode) error {
	uri, _ := reference.attr("URI")
	var target *samlXMLNode
	if uri == "" {
		target = signedNode
	} else if strings.HasPrefix(uri, "#") {
		id := strings.TrimPrefix(uri, "#")
		target = findSAMLNodeByID(root, id)
		if target == nil {
			return fmt.Errorf("Reference %q not found", uri)
		}
	} else {
		return fmt.Errorf("unsupported Reference URI %q", uri)
	}
	// SAML signatures reference the exact Response or Assertion element they
	// sign. Reject references to a descendant so a signature cannot be
	// mistaken for a signature over an enclosing wrapper.
	if target != signedNode {
		return errors.New("Reference target is not the signed element")
	}
	exclusive := false
	inclusivePrefixes := map[string]bool{}
	enveloped := false
	for _, transform := range reference.all("Transform") {
		algorithm, _ := transform.attr("Algorithm")
		switch algorithm {
		case "http://www.w3.org/2000/09/xmldsig#enveloped-signature":
			enveloped = true
		case excC14NAlgorithm:
			exclusive = true
			if include := transform.first("InclusiveNamespaces"); include != nil {
				if list, ok := include.attr("PrefixList"); ok {
					for _, prefix := range strings.Fields(list) {
						inclusivePrefixes[prefix] = true
					}
				}
			}
		case c14nAlgorithm:
			exclusive = false
		default:
			return fmt.Errorf("unsupported Reference transform %q", algorithm)
		}
	}
	options := canonicalOptions{exclusive: exclusive, inclusivePrefixes: inclusivePrefixes}
	if enveloped {
		options.exclude = signature
	}
	canonical, err := canonicalizeXML(target, options)
	if err != nil {
		return err
	}
	digestMethod := reference.first("DigestMethod")
	if digestMethod == nil {
		return errors.New("Reference has no DigestMethod")
	}
	digestAlgorithm, _ := digestMethod.attr("Algorithm")
	_, cryptoHash, err := xmldsigHash(digestAlgorithm)
	if err != nil {
		return err
	}
	digestValueNode := reference.first("DigestValue")
	if digestValueNode == nil {
		return errors.New("Reference has no DigestValue")
	}
	expected, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(digestValueNode.text()), ""))
	if err != nil {
		return fmt.Errorf("invalid DigestValue: %w", err)
	}
	actual := hashBytes(cryptoHash, canonical)
	if !hmac.Equal(expected, actual) {
		return errors.New("XMLDSig digest mismatch")
	}
	return nil
}

func xmldsigHash(algorithm string) (string, crypto.Hash, error) {
	switch algorithm {
	case "http://www.w3.org/2001/04/xmlenc#sha256",
		"http://www.w3.org/2001/04/xmldsig-more#sha256",
		"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256":
		return algorithm, crypto.SHA256, nil
	case "http://www.w3.org/2000/09/xmldsig#sha1",
		"http://www.w3.org/2000/09/xmldsig#rsa-sha1":
		return algorithm, crypto.SHA1, nil
	case "http://www.w3.org/2001/04/xmldsig-more#rsa-sha384",
		"http://www.w3.org/2001/04/xmldsig-more#sha384":
		return algorithm, crypto.SHA384, nil
	case "http://www.w3.org/2001/04/xmldsig-more#rsa-sha512",
		"http://www.w3.org/2001/04/xmldsig-more#sha512":
		return algorithm, crypto.SHA512, nil
	default:
		return "", 0, fmt.Errorf("unsupported XMLDSig algorithm %q", algorithm)
	}
}

func hashBytes(hash crypto.Hash, content []byte) []byte {
	switch hash {
	case crypto.SHA1:
		sum := sha1.Sum(content)
		return sum[:]
	case crypto.SHA256:
		sum := sha256.Sum256(content)
		return sum[:]
	case crypto.SHA384:
		sum := sha512.Sum384(content)
		return sum[:]
	case crypto.SHA512:
		sum := sha512.Sum512(content)
		return sum[:]
	default:
		return nil
	}
}

func findSAMLNodeByID(root *samlXMLNode, id string) *samlXMLNode {
	if root == nil {
		return nil
	}
	candidates := append([]*samlXMLNode{root}, root.descendants()...)
	for _, node := range candidates {
		for _, attr := range node.Attrs {
			if attr.Prefix == "xmlns" || attr.Local == "xmlns" {
				continue
			}
			if (attr.Local == "ID" || attr.Local == "Id" || attr.Local == "id" || (attr.Prefix == "xml" && attr.Local == "id")) && attr.Value == id {
				return node
			}
		}
	}
	return nil
}

func isSAMLDescendant(parent, child *samlXMLNode) bool {
	for current := child.Parent; current != nil; current = current.Parent {
		if current == parent {
			return true
		}
	}
	return false
}

func escapeXMLText(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

func escapeXMLAttr(value string) string {
	value = escapeXMLText(value)
	value = strings.ReplaceAll(value, `"`, "&quot;")
	value = strings.ReplaceAll(value, "\t", "&#x9;")
	value = strings.ReplaceAll(value, "\n", "&#xA;")
	value = strings.ReplaceAll(value, "\r", "&#xD;")
	return value
}

// SAMLOptions configures the HTTP handlers for SP-initiated SSO.
type SAMLOptions struct {
	Config              SAMLConfig
	SuccessURL          string
	ErrorURL            string
	DisableUserCreation bool
	AllowedEmailDomains []string
	LoginBackend        string
	StateLifetime       time.Duration
	// StateCache optionally stores consumed SAML request ids so replays are
	// rejected across instances. When nil an in-process replay table is used.
	StateCache cache.Cache
}

// SAMLLoginHandlers returns the start (GET) and callback (POST) handlers for
// SP-initiated SAML SSO. The callback must be mounted at Config.ACSURL.
func SAMLLoginHandlers(options SAMLOptions) (web.Handler, web.Handler) {
	cookieName := "foundry_saml_state"
	var replayMu sync.Mutex
	replays := make(map[string]int64)
	consumeState := func(state socialState) bool {
		now := time.Now().Unix()
		if options.StateCache != nil {
			ttl := time.Until(time.Unix(state.Expires, 0))
			if ttl <= 0 {
				return false
			}
			added, err := options.StateCache.Add(context.Background(), "saml:state:"+state.State, 1, ttl)
			return err == nil && added
		}
		replayMu.Lock()
		defer replayMu.Unlock()
		for key, expiry := range replays {
			if expiry <= now {
				delete(replays, key)
			}
		}
		if _, exists := replays[state.State]; exists {
			return false
		}
		replays[state.State] = state.Expires
		return true
	}
	start := func(w http.ResponseWriter, r *web.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		relayState, err := oauth.RandomState()
		if err != nil {
			http.Error(w, "Could not start SAML login.", http.StatusInternalServerError)
			return
		}
		requestID, _, redirectURL, err := BuildSAMLAuthnRequest(options.Config, relayState)
		if err != nil {
			http.Error(w, "SAML login is not configured.", http.StatusInternalServerError)
			return
		}
		lifetime := options.StateLifetime
		if lifetime <= 0 {
			lifetime = 10 * time.Minute
		}
		value, err := encodeSocialState(socialState{
			State: requestID, Provider: "saml",
			Next: safeNext(r.URL.Query().Get("next")), Relay: relayState,
			Expires: time.Now().Add(lifetime).Unix(),
		})
		if err != nil {
			http.Error(w, "Could not start SAML login.", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: value, Path: "/", HttpOnly: true,
			Secure: socialSecure(r.Request), SameSite: samlSameSite(r.Request),
			MaxAge: int(lifetime.Seconds()),
		})
		http.Redirect(w, r.Request, redirectURL, http.StatusFound)
	}
	callback := func(w http.ResponseWriter, r *web.Request) {
		fail := func(status int, message string) {
			if options.ErrorURL != "" {
				target := options.ErrorURL
				if safeNext(target) == "" {
					target = "/"
				}
				http.Redirect(w, r.Request, target, http.StatusFound)
				return
			}
			http.Error(w, message, status)
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			fail(http.StatusBadRequest, "Could not read the SAML response.")
			return
		}
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			fail(http.StatusBadRequest, "Missing SAML login state.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: "", Path: "/", HttpOnly: true,
			Secure: socialSecure(r.Request), SameSite: samlSameSite(r.Request), MaxAge: -1,
		})
		state, err := decodeSocialState(cookie.Value)
		if err != nil || state.Provider != "saml" {
			fail(http.StatusBadRequest, "Invalid SAML login state.")
			return
		}
		if state.Relay != "" && r.PostFormValue("RelayState") != state.Relay {
			fail(http.StatusBadRequest, "Invalid SAML RelayState.")
			return
		}
		if !consumeState(state) {
			fail(http.StatusBadRequest, "SAML response has already been used.")
			return
		}
		encoded := strings.TrimSpace(r.PostFormValue("SAMLResponse"))
		if encoded == "" {
			fail(http.StatusBadRequest, "Missing SAMLResponse.")
			return
		}
		content, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			if raw, rawErr := base64.RawStdEncoding.DecodeString(encoded); rawErr == nil {
				content = raw
			} else {
				fail(http.StatusBadRequest, "Invalid SAMLResponse encoding.")
				return
			}
		}
		samlUser, err := ParseSAMLResponse(options.Config, content, state.State)
		if err != nil {
			// Signature and validation errors are deliberately generic here.
			fail(http.StatusBadRequest, "Invalid SAML response.")
			return
		}
		if samlUser.Email == "" {
			fail(http.StatusBadRequest, "The SAML assertion has no email address.")
			return
		}
		if !socialEmailAllowed(samlUser.Email, options.AllowedEmailDomains) {
			fail(http.StatusForbidden, "This email domain is not allowed.")
			return
		}
		user, err := findUserByEmailAddress(r.Context(), samlUser.Email)
		if err != nil {
			fail(http.StatusInternalServerError, "Could not look up the user.")
			return
		}
		if user == nil {
			if options.DisableUserCreation {
				fail(http.StatusForbidden, "No account matches this SAML identity.")
				return
			}
			username, err := uniqueSocialUsername(r.Context(), &SocialUser{
				Username: samlUser.Username, Email: samlUser.Email,
			})
			if err != nil {
				fail(http.StatusInternalServerError, "Could not create the user.")
				return
			}
			user = &User{
				Username: username, Email: NormalizeEmail(samlUser.Email),
				FirstName: samlUser.FirstName, LastName: samlUser.LastName,
				IsActive: true,
			}
			user.SetUnusablePassword()
			if err := createUserRecord(r.Context(), user); err != nil {
				fail(http.StatusInternalServerError, "Could not create the user.")
				return
			}
		}
		if !user.IsActive {
			fail(http.StatusForbidden, "This account is disabled.")
			return
		}
		_ = user.UpdateLastLogin(r.Context())
		backend := options.LoginBackend
		if backend == "" {
			backend = "auth.saml"
		}
		if err := LoginWithBackend(w, r, user, backend); err != nil {
			fail(http.StatusInternalServerError, "Could not start a session.")
			return
		}
		next := state.Next
		if next == "" {
			next = options.SuccessURL
		}
		if next == "" || safeNext(next) == "" {
			next = "/"
		}
		http.Redirect(w, r.Request, next, http.StatusFound)
	}
	return start, callback
}

// samlSameSite lets the state cookie travel with the identity provider's
// cross-site POST. Browsers only accept SameSite=None on secure cookies.
func samlSameSite(r *http.Request) http.SameSite {
	if socialSecure(r) {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

// SAMLCSRFExempt exempts the assertion consumer service of config, and any
// extra paths such as the single logout endpoint, from CSRF checks: the
// identity provider posts to them from its own origin and the SAML signature
// authenticates the message.
//
//	foundry.CSRF{Exempt: auth.SAMLCSRFExempt(config, "/saml/slo/")}
func SAMLCSRFExempt(config SAMLConfig, extra ...string) func(*http.Request) bool {
	paths := map[string]bool{}
	if parsed, err := url.Parse(config.ACSURL); err == nil && parsed.Path != "" {
		paths[parsed.Path] = true
	}
	for _, path := range extra {
		paths[path] = true
	}
	return func(r *http.Request) bool { return paths[r.URL.Path] }
}
