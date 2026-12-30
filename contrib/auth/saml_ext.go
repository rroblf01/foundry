package auth

import (
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func parseRSAPrivateKey(der []byte) (*rsa.PrivateKey, error) {
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return rsaKey, nil
}

func directSAMLChild(node *samlXMLNode, local string) *samlXMLNode {
	if node == nil {
		return nil
	}
	for _, child := range node.Children {
		if child.Local == local {
			return child
		}
	}
	return nil
}

func findFirstSAMLNode(root *samlXMLNode, local string) *samlXMLNode {
	if root == nil {
		return nil
	}
	if root.Local == local {
		return root
	}
	for _, child := range root.Children {
		if found := findFirstSAMLNode(child, local); found != nil {
			return found
		}
	}
	return nil
}

// ---- Encrypted assertions and NameIDs ----

func decryptSAMLEncryptedElement(container *samlXMLNode, key *rsa.PrivateKey) (*samlXMLNode, error) {
	encryptedData := findFirstSAMLNode(container, "EncryptedData")
	if encryptedData == nil {
		return nil, errors.New("missing EncryptedData")
	}
	plaintext, err := decryptSAMLEncryptedDataNode(encryptedData, key)
	if err != nil {
		return nil, err
	}
	return parseSAMLXML(plaintext)
}

func decryptSAMLEncryptedDataNode(encryptedData *samlXMLNode, spKey *rsa.PrivateKey) ([]byte, error) {
	method := directSAMLChild(encryptedData, "EncryptionMethod")
	if method == nil {
		return nil, errors.New("EncryptedData has no EncryptionMethod")
	}
	dataAlgorithm, _ := method.attr("Algorithm")
	cipherData := directSAMLChild(encryptedData, "CipherData")
	if cipherData == nil {
		return nil, errors.New("EncryptedData has no CipherData")
	}
	cipherValueNode := directSAMLChild(cipherData, "CipherValue")
	if cipherValueNode == nil {
		return nil, errors.New("EncryptedData has no CipherValue")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(cipherValueNode.text()), ""))
	if err != nil {
		return nil, fmt.Errorf("invalid CipherValue: %w", err)
	}
	keyInfo := directSAMLChild(encryptedData, "KeyInfo")
	if keyInfo == nil {
		return nil, errors.New("EncryptedData has no KeyInfo")
	}
	encryptedKeyNode := findFirstSAMLNode(keyInfo, "EncryptedKey")
	if encryptedKeyNode == nil {
		return nil, errors.New("KeyInfo has no EncryptedKey")
	}
	encryptedKeyMethodNode := directSAMLChild(encryptedKeyNode, "EncryptionMethod")
	encryptedKeyCipherData := directSAMLChild(encryptedKeyNode, "CipherData")
	var encryptedKeyValueNode *samlXMLNode
	if encryptedKeyCipherData != nil {
		encryptedKeyValueNode = directSAMLChild(encryptedKeyCipherData, "CipherValue")
	}
	if encryptedKeyMethodNode == nil || encryptedKeyValueNode == nil {
		return nil, errors.New("EncryptedKey is incomplete")
	}
	keyAlgorithm, _ := encryptedKeyMethodNode.attr("Algorithm")
	encryptedKey, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encryptedKeyValueNode.text()), ""))
	if err != nil {
		return nil, fmt.Errorf("invalid encrypted key: %w", err)
	}
	if spKey == nil {
		return nil, errors.New("SAML SPPrivateKey is required to decrypt encrypted assertions")
	}
	sessionKey, err := decryptSAMLKey(keyAlgorithm, encryptedKeyMethodNode, encryptedKey, spKey)
	if err != nil {
		return nil, err
	}
	switch dataAlgorithm {
	case "http://www.w3.org/2001/04/xmlenc#aes128-cbc", "http://www.w3.org/2001/04/xmlenc#aes192-cbc", "http://www.w3.org/2001/04/xmlenc#aes256-cbc":
		expected := 16
		if strings.Contains(dataAlgorithm, "aes192") {
			expected = 24
		} else if strings.Contains(dataAlgorithm, "aes256") {
			expected = 32
		}
		if len(sessionKey) != expected {
			return nil, fmt.Errorf("decrypted AES key has length %d, want %d", len(sessionKey), expected)
		}
		if len(ciphertext) < aes.BlockSize+1 {
			return nil, errors.New("AES ciphertext is too short")
		}
		block, err := aes.NewCipher(sessionKey)
		if err != nil {
			return nil, err
		}
		iv := ciphertext[:aes.BlockSize]
		payload := ciphertext[aes.BlockSize:]
		if len(payload)%aes.BlockSize != 0 {
			return nil, errors.New("AES ciphertext is not block aligned")
		}
		plaintext := make([]byte, len(payload))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, payload)
		return pkcs7Unpad(plaintext, aes.BlockSize)
	case "http://www.w3.org/2009/xmlenc11#aes128-gcm", "http://www.w3.org/2009/xmlenc11#aes192-gcm", "http://www.w3.org/2009/xmlenc11#aes256-gcm":
		expected := 16
		if strings.Contains(dataAlgorithm, "aes192") {
			expected = 24
		} else if strings.Contains(dataAlgorithm, "aes256") {
			expected = 32
		}
		if len(sessionKey) != expected {
			return nil, fmt.Errorf("decrypted AES key has length %d, want %d", len(sessionKey), expected)
		}
		if len(ciphertext) < 12+16 {
			return nil, errors.New("AES-GCM ciphertext is too short")
		}
		block, err := aes.NewCipher(sessionKey)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		iv := ciphertext[:12]
		return gcm.Open(nil, iv, ciphertext[12:], nil)
	default:
		return nil, fmt.Errorf("unsupported XML Encryption algorithm %q", dataAlgorithm)
	}
}

func decryptSAMLKey(algorithm string, methodNode *samlXMLNode, encryptedKey []byte, key *rsa.PrivateKey) ([]byte, error) {
	switch algorithm {
	case "http://www.w3.org/2001/04/xmlenc#rsa-1_5", "http://www.w3.org/2001/04/xmlenc#rsa-pkcs1v15":
		return rsa.DecryptPKCS1v15(rand.Reader, key, encryptedKey)
	case "http://www.w3.org/2001/04/xmlenc#rsa-oaep-mgf1p":
		digest := sha1.New()
		if digestMethod := directSAMLChild(methodNode, "DigestMethod"); digestMethod != nil {
			if digestAlgorithm, ok := digestMethod.attr("Algorithm"); ok {
				parsed, err := samlDigestHash(digestAlgorithm)
				if err != nil {
					return nil, err
				}
				digest = parsed
			}
		}
		return rsa.DecryptOAEP(digest, rand.Reader, key, encryptedKey, nil)
	case "http://www.w3.org/2009/xmlenc11#rsa-oaep":
		digest := sha1.New()
		if digestMethod := directSAMLChild(methodNode, "DigestMethod"); digestMethod != nil {
			if digestAlgorithm, ok := digestMethod.attr("Algorithm"); ok {
				parsed, err := samlDigestHash(digestAlgorithm)
				if err != nil {
					return nil, err
				}
				digest = parsed
			}
		}
		return rsa.DecryptOAEP(digest, rand.Reader, key, encryptedKey, nil)
	default:
		return nil, fmt.Errorf("unsupported XML Encryption key algorithm %q", algorithm)
	}
}

func samlDigestHash(algorithm string) (hash.Hash, error) {
	switch algorithm {
	case "http://www.w3.org/2000/09/xmldsig#sha1", "http://www.w3.org/2001/04/xmlenc#sha256":
		if strings.HasSuffix(algorithm, "sha256") {
			return sha256.New(), nil
		}
		return sha1.New(), nil
	case "http://www.w3.org/2001/04/xmldsig-more#sha256", "http://www.w3.org/2001/04/xmlenc#sha512":
		if strings.HasSuffix(algorithm, "sha512") {
			return sha512.New(), nil
		}
		return sha256.New(), nil
	case "http://www.w3.org/2001/04/xmldsig-more#sha384":
		return sha512.New384(), nil
	case "http://www.w3.org/2001/04/xmldsig-more#sha512":
		return sha512.New(), nil
	default:
		return nil, fmt.Errorf("unsupported XML Encryption digest algorithm %q", algorithm)
	}
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty padded plaintext")
	}
	padding := int(data[len(data)-1])
	if padding == 0 || padding > blockSize || padding > len(data) {
		return nil, errors.New("invalid PKCS#7 padding")
	}
	for _, b := range data[len(data)-padding:] {
		if int(b) != padding {
			return nil, errors.New("invalid PKCS#7 padding")
		}
	}
	return data[:len(data)-padding], nil
}

// ---- XMLDSig signing helper ----

func signSAMLElement(elementXML string, key *rsa.PrivateKey, referenceID string) (string, error) {
	if key == nil {
		return elementXML, nil
	}
	parsed, err := parseSAMLXML([]byte(elementXML))
	if err != nil {
		return "", err
	}
	canonical, err := canonicalizeXML(parsed, canonicalOptions{exclusive: true})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	signedInfoXML := `<ds:SignedInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` +
		`<ds:CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/>` +
		`<ds:SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"/>` +
		`<ds:Reference URI="#` + escapeXMLAttr(referenceID) + `"><ds:Transforms>` +
		`<ds:Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"/>` +
		`<ds:Transform Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/></ds:Transforms>` +
		`<ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/>` +
		`<ds:DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</ds:DigestValue></ds:Reference></ds:SignedInfo>`
	signedInfoNode, err := parseSAMLXML([]byte(signedInfoXML))
	if err != nil {
		return "", err
	}
	signedInfoCanonical, err := canonicalizeXML(signedInfoNode, canonicalOptions{exclusive: true})
	if err != nil {
		return "", err
	}
	hashed := sha256.Sum256(signedInfoCanonical)
	signatureBytes, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hashed[:])
	if err != nil {
		return "", err
	}
	signatureXML := `<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#">` + signedInfoXML +
		`<ds:SignatureValue>` + base64.StdEncoding.EncodeToString(signatureBytes) + `</ds:SignatureValue></ds:Signature>`
	// Insert the signature right after the Issuer element, matching the usual
	// SAML layout.
	issuerEnd := strings.Index(elementXML, "</saml:Issuer>")
	if issuerEnd < 0 {
		issuerEnd = strings.Index(elementXML, "</Issuer>")
	}
	if issuerEnd < 0 {
		return "", errors.New("SAML element has no Issuer to anchor signature")
	}
	closeTag := "</saml:Issuer>"
	if strings.Contains(elementXML[issuerEnd:], "</Issuer>") && !strings.HasPrefix(elementXML[issuerEnd:], "</saml:Issuer>") {
		closeTag = "</Issuer>"
	}
	insertAt := issuerEnd + len(closeTag)
	return elementXML[:insertAt] + signatureXML + elementXML[insertAt:], nil
}

func deflateRedirectURL(baseURL, parameter, xmlText, relayState string) (string, error) {
	var compressed bytes.Buffer
	writer, err := flate.NewWriter(&compressed, flate.DefaultCompression)
	if err != nil {
		return "", err
	}
	if _, err := writer.Write([]byte(xmlText)); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	target, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	query := target.Query()
	query.Set(parameter, base64.StdEncoding.EncodeToString(compressed.Bytes()))
	if relayState != "" {
		query.Set("RelayState", relayState)
	}
	target.RawQuery = query.Encode()
	return target.String(), nil
}

// ---- Single Logout (SLO) ----

// SAMLLogoutRequest is a parsed SAML LogoutRequest.
type SAMLLogoutRequest struct {
	ID           string
	Issuer       string
	NameID       string
	SessionIndex string
	NotOnOrAfter time.Time
	Destination  string
}

// BuildSAMLLogoutRequest creates a LogoutRequest XML document and its
// HTTP-Redirect URL. When SPPrivateKey is configured the XML is signed.
func BuildSAMLLogoutRequest(config SAMLConfig, nameID, sessionIndex, relayState string) (string, string, string, error) {
	config, err := config.normalize()
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimSpace(config.SLOURL) == "" {
		return "", "", "", errors.New("auth: SAML SLOURL is required")
	}
	requestID, err := newSAMLRequestID()
	if err != nil {
		return "", "", "", err
	}
	issueInstant := time.Now().UTC().Format(time.RFC3339)
	notOnOrAfter := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)
	sessionXML := ""
	if sessionIndex != "" {
		sessionXML = `<samlp:SessionIndex>` + escapeXMLText(sessionIndex) + `</samlp:SessionIndex>`
	}
	xmlText := fmt.Sprintf(
		`<samlp:LogoutRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s" Destination="%s" NotOnOrAfter="%s"><saml:Issuer>%s</saml:Issuer><saml:NameID Format="%s">%s</saml:NameID>%s</samlp:LogoutRequest>`,
		escapeXMLAttr(requestID), escapeXMLAttr(issueInstant), escapeXMLAttr(config.SLOURL),
		escapeXMLAttr(notOnOrAfter), escapeXMLText(config.EntityID), escapeXMLAttr(config.NameIDFormat),
		escapeXMLText(nameID), sessionXML,
	)
	if config.SPPrivateKey != nil {
		signed, err := signSAMLElement(xmlText, config.SPPrivateKey, requestID)
		if err != nil {
			return "", "", "", err
		}
		xmlText = signed
	}
	redirectURL, err := deflateRedirectURL(config.SLOURL, "SAMLRequest", xmlText, relayState)
	if err != nil {
		return "", "", "", err
	}
	return requestID, xmlText, redirectURL, nil
}

// ParseSAMLLogoutRequest validates a signed LogoutRequest from the IdP.
func ParseSAMLLogoutRequest(config SAMLConfig, content []byte) (*SAMLLogoutRequest, error) {
	config, err := config.normalize()
	if err != nil {
		return nil, err
	}
	root, err := parseSAMLXML(content)
	if err != nil {
		return nil, err
	}
	if root.Local != "LogoutRequest" {
		return nil, fmt.Errorf("auth: expected SAML LogoutRequest root, got %s", root.Local)
	}
	signature := root.first("Signature")
	if signature == nil {
		return nil, errors.New("auth: SAML LogoutRequest is unsigned")
	}
	if err := verifySAMLElementSignature(root, root, signature, config.IdPCertificate); err != nil {
		return nil, fmt.Errorf("auth: SAML LogoutRequest signature: %w", err)
	}
	issuer := root.first("Issuer")
	if issuer == nil || config.IdPEntityID != "" && strings.TrimSpace(issuer.text()) != config.IdPEntityID {
		return nil, errors.New("auth: SAML LogoutRequest Issuer mismatch")
	}
	id, _ := root.attr("ID")
	if id == "" {
		return nil, errors.New("auth: SAML LogoutRequest has no ID")
	}
	destination, _ := root.attr("Destination")
	expectedDestination := config.SPSLOURL
	if expectedDestination == "" {
		expectedDestination = config.SLOURL
	}
	if destination != "" && expectedDestination != "" && destination != expectedDestination {
		return nil, errors.New("auth: SAML LogoutRequest Destination mismatch")
	}
	now := time.Now().UTC()
	if raw, ok := root.attr("NotOnOrAfter"); ok && raw != "" {
		expires, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, errors.New("auth: invalid SAML LogoutRequest NotOnOrAfter")
		}
		if !now.Add(-config.ClockSkew).Before(expires) {
			return nil, errors.New("auth: SAML LogoutRequest has expired")
		}
	}
	nameID := root.first("NameID")
	if nameID == nil {
		if encryptedID := root.first("EncryptedID"); encryptedID != nil {
			decrypted, err := decryptSAMLEncryptedElement(encryptedID, config.SPPrivateKey)
			if err != nil {
				return nil, fmt.Errorf("auth: decrypt SAML LogoutRequest NameID: %w", err)
			}
			nameID = findFirstSAMLNode(decrypted, "NameID")
		}
	}
	if nameID == nil {
		return nil, errors.New("auth: SAML LogoutRequest has no NameID")
	}
	request := &SAMLLogoutRequest{
		ID:          id,
		Issuer:      strings.TrimSpace(issuer.text()),
		NameID:      strings.TrimSpace(nameID.text()),
		Destination: destination,
	}
	if sessionIndex := root.first("SessionIndex"); sessionIndex != nil {
		request.SessionIndex = strings.TrimSpace(sessionIndex.text())
	}
	if raw, ok := root.attr("NotOnOrAfter"); ok && raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			request.NotOnOrAfter = parsed
		}
	}
	return request, nil
}

// BuildSAMLLogoutResponse creates a LogoutResponse XML document and its
// HTTP-Redirect URL. status defaults to urn:oasis:names:tc:SAML:2.0:status:Success.
func BuildSAMLLogoutResponse(config SAMLConfig, inResponseTo, status, relayState string) (string, string, string, error) {
	config, err := config.normalize()
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimSpace(status) == "" {
		status = "urn:oasis:names:tc:SAML:2.0:status:Success"
	}
	responseID, err := newSAMLRequestID()
	if err != nil {
		return "", "", "", err
	}
	issueInstant := time.Now().UTC().Format(time.RFC3339)
	xmlText := fmt.Sprintf(
		`<samlp:LogoutResponse xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s" Destination="%s" InResponseTo="%s"><saml:Issuer>%s</saml:Issuer><samlp:Status><samlp:StatusCode Value="%s"/></samlp:Status></samlp:LogoutResponse>`,
		escapeXMLAttr(responseID), escapeXMLAttr(issueInstant), escapeXMLAttr(config.SLOURL),
		escapeXMLAttr(inResponseTo), escapeXMLText(config.EntityID), escapeXMLAttr(status),
	)
	if config.SPPrivateKey != nil {
		signed, err := signSAMLElement(xmlText, config.SPPrivateKey, responseID)
		if err != nil {
			return "", "", "", err
		}
		xmlText = signed
	}
	target := config.SLOURL
	if strings.TrimSpace(target) == "" {
		target = config.ACSURL
	}
	redirectURL, err := deflateRedirectURL(target, "SAMLResponse", xmlText, relayState)
	if err != nil {
		return "", "", "", err
	}
	return responseID, xmlText, redirectURL, nil
}

// ParseSAMLLogoutResponse validates a signed LogoutResponse from the IdP.
func ParseSAMLLogoutResponse(config SAMLConfig, content []byte, expectedInResponseTo string) error {
	config, err := config.normalize()
	if err != nil {
		return err
	}
	root, err := parseSAMLXML(content)
	if err != nil {
		return err
	}
	if root.Local != "LogoutResponse" {
		return fmt.Errorf("auth: expected SAML LogoutResponse root, got %s", root.Local)
	}
	signature := root.first("Signature")
	if signature == nil {
		return errors.New("auth: SAML LogoutResponse is unsigned")
	}
	if err := verifySAMLElementSignature(root, root, signature, config.IdPCertificate); err != nil {
		return fmt.Errorf("auth: SAML LogoutResponse signature: %w", err)
	}
	if expectedInResponseTo != "" {
		actual, _ := root.attr("InResponseTo")
		if actual != expectedInResponseTo {
			return errors.New("auth: SAML LogoutResponse InResponseTo mismatch")
		}
	}
	if issuer := root.first("Issuer"); issuer != nil && config.IdPEntityID != "" && strings.TrimSpace(issuer.text()) != config.IdPEntityID {
		return errors.New("auth: SAML LogoutResponse Issuer mismatch")
	}
	status := root.first("Status")
	if status == nil {
		return errors.New("auth: SAML LogoutResponse has no Status")
	}
	statusCode := status.first("StatusCode")
	if statusCode == nil {
		return errors.New("auth: SAML LogoutResponse has no StatusCode")
	}
	value, _ := statusCode.attr("Value")
	if !strings.HasSuffix(value, ":Success") && value != "urn:oasis:names:tc:SAML:2.0:status:Success" {
		return fmt.Errorf("auth: SAML LogoutResponse status is %q", value)
	}
	return nil
}

// ---- Artifact binding ----

// ValidSAMLArtifact reports whether raw is a base64-encoded SAML 2.0 artifact
// of type 0x0004.
func ValidSAMLArtifact(raw string) bool {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(decoded) != 44 {
		return false
	}
	return binary.BigEndian.Uint16(decoded[:2]) == 0x0004
}

// BuildSAMLArtifactResolve creates an ArtifactResolve request.
func BuildSAMLArtifactResolve(config SAMLConfig, artifact string) (string, string, error) {
	config, err := config.normalize()
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(config.ArtifactResolutionURL) == "" {
		return "", "", errors.New("auth: SAML ArtifactResolutionURL is required")
	}
	if !ValidSAMLArtifact(artifact) {
		return "", "", errors.New("auth: invalid SAML artifact")
	}
	requestID, err := newSAMLRequestID()
	if err != nil {
		return "", "", err
	}
	issueInstant := time.Now().UTC().Format(time.RFC3339)
	xmlText := fmt.Sprintf(
		`<samlp:ArtifactResolve xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s" Destination="%s"><saml:Issuer>%s</saml:Issuer><samlp:Artifact>%s</samlp:Artifact></samlp:ArtifactResolve>`,
		escapeXMLAttr(requestID), escapeXMLAttr(issueInstant), escapeXMLAttr(config.ArtifactResolutionURL),
		escapeXMLText(config.EntityID), escapeXMLText(strings.TrimSpace(artifact)),
	)
	if config.SPPrivateKey != nil {
		signed, err := signSAMLElement(xmlText, config.SPPrivateKey, requestID)
		if err != nil {
			return "", "", err
		}
		xmlText = signed
	}
	return requestID, xmlText, nil
}

// ParseSAMLArtifactResponse validates an ArtifactResponse and extracts the
// user from the embedded SAML Response.
func ParseSAMLArtifactResponse(config SAMLConfig, content []byte, expectedRequestID string) (*SAMLUser, error) {
	config, err := config.normalize()
	if err != nil {
		return nil, err
	}
	root, err := parseSAMLXML(content)
	if err != nil {
		return nil, err
	}
	if root.Local != "ArtifactResponse" {
		return nil, fmt.Errorf("auth: expected SAML ArtifactResponse root, got %s", root.Local)
	}
	if signature := root.first("Signature"); signature != nil {
		if err := verifySAMLElementSignature(root, root, signature, config.IdPCertificate); err != nil {
			return nil, fmt.Errorf("auth: SAML ArtifactResponse signature: %w", err)
		}
	}
	if expectedRequestID != "" {
		actual, _ := root.attr("InResponseTo")
		if actual != expectedRequestID {
			return nil, errors.New("auth: SAML ArtifactResponse InResponseTo mismatch")
		}
	}
	status := root.first("Status")
	if status == nil {
		return nil, errors.New("auth: SAML ArtifactResponse has no Status")
	}
	statusCode := status.first("StatusCode")
	if statusCode == nil {
		return nil, errors.New("auth: SAML ArtifactResponse has no StatusCode")
	}
	value, _ := statusCode.attr("Value")
	if !strings.HasSuffix(value, ":Success") && value != "urn:oasis:names:tc:SAML:2.0:status:Success" {
		return nil, fmt.Errorf("auth: SAML ArtifactResponse status is %q", value)
	}
	response := findFirstSAMLNode(root, "Response")
	if response == nil {
		return nil, errors.New("auth: SAML ArtifactResponse contains no Response")
	}
	return parseSAMLResponseRoot(config, response, root, "")
}

// ---- IdP metadata ----

// SAMLIdPMetadata is parsed SAML IdP metadata.
type SAMLIdPMetadata struct {
	EntityID               string
	SSOURL                 string
	SLOURL                 string
	ArtifactResolutionURL  string
	SigningCertificates    []*x509.Certificate
	EncryptionCertificates []*x509.Certificate
	NameIDFormats          []string
}

// ParseSAMLIdPMetadata parses an IdP EntityDescriptor XML document.
func ParseSAMLIdPMetadata(content []byte) (*SAMLIdPMetadata, error) {
	root, err := parseSAMLXML(content)
	if err != nil {
		return nil, err
	}
	if root.Local != "EntityDescriptor" {
		return nil, fmt.Errorf("auth: expected SAML EntityDescriptor root, got %s", root.Local)
	}
	descriptor := findFirstSAMLNode(root, "IDPSSODescriptor")
	if descriptor == nil {
		return nil, errors.New("auth: SAML metadata has no IDPSSODescriptor")
	}
	metadata := &SAMLIdPMetadata{}
	metadata.EntityID, _ = root.attr("entityID")
	if metadata.EntityID == "" {
		return nil, errors.New("auth: SAML metadata has no entityID")
	}
	for _, service := range descriptor.all("SingleSignOnService") {
		binding, _ := service.attr("Binding")
		location, _ := service.attr("Location")
		if location == "" {
			continue
		}
		if metadata.SSOURL == "" || strings.Contains(binding, "HTTP-Redirect") {
			metadata.SSOURL = location
			if strings.Contains(binding, "HTTP-Redirect") {
				break
			}
		}
	}
	for _, service := range descriptor.all("SingleLogoutService") {
		if location, _ := service.attr("Location"); location != "" && metadata.SLOURL == "" {
			metadata.SLOURL = location
		}
	}
	for _, service := range descriptor.all("ArtifactResolutionService") {
		if location, _ := service.attr("Location"); location != "" && metadata.ArtifactResolutionURL == "" {
			metadata.ArtifactResolutionURL = location
		}
	}
	for _, format := range descriptor.all("NameIDFormat") {
		if text := strings.TrimSpace(format.text()); text != "" {
			metadata.NameIDFormats = append(metadata.NameIDFormats, text)
		}
	}
	for _, keyDescriptor := range descriptor.all("KeyDescriptor") {
		use, _ := keyDescriptor.attr("use")
		for _, certNode := range keyDescriptor.all("X509Certificate") {
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(certNode.text()), ""))
			if err != nil {
				return nil, fmt.Errorf("auth: decode SAML metadata certificate: %w", err)
			}
			certificate, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("auth: parse SAML metadata certificate: %w", err)
			}
			switch strings.ToLower(use) {
			case "encryption":
				metadata.EncryptionCertificates = append(metadata.EncryptionCertificates, certificate)
			case "signing", "":
				metadata.SigningCertificates = append(metadata.SigningCertificates, certificate)
				if use == "" {
					metadata.EncryptionCertificates = append(metadata.EncryptionCertificates, certificate)
				}
			}
		}
	}
	if metadata.SSOURL == "" {
		return nil, errors.New("auth: SAML metadata has no SingleSignOnService")
	}
	if len(metadata.SigningCertificates) == 0 {
		return nil, errors.New("auth: SAML metadata has no signing certificate")
	}
	return metadata, nil
}

// SAMLConfigFromIdPMetadata fills SAML endpoints and the IdP certificate from
// metadata, preserving already configured SP fields.
func SAMLConfigFromIdPMetadata(config SAMLConfig, content []byte) (SAMLConfig, error) {
	metadata, err := ParseSAMLIdPMetadata(content)
	if err != nil {
		return config, err
	}
	if config.IdPEntityID == "" {
		config.IdPEntityID = metadata.EntityID
	}
	if metadata.SSOURL != "" {
		config.SSOURL = metadata.SSOURL
	}
	if metadata.SLOURL != "" {
		config.SLOURL = metadata.SLOURL
	}
	if metadata.ArtifactResolutionURL != "" {
		config.ArtifactResolutionURL = metadata.ArtifactResolutionURL
	}
	if config.IdPCertificate == nil {
		config.IdPCertificate = metadata.SigningCertificates[0]
	}
	if config.NameIDFormat == "" && len(metadata.NameIDFormats) > 0 {
		config.NameIDFormat = metadata.NameIDFormats[0]
	}
	return config, nil
}

// SAMLLogoutHandlers returns handlers for SP-initiated logout (GET start) and
// an IdP-initiated/front-channel logout callback (GET/POST). The callback
// validates LogoutRequest or LogoutResponse and clears the session.
func SAMLLogoutHandlers(options SAMLOptions) (web.Handler, web.Handler) {
	start := func(w http.ResponseWriter, r *web.Request) {
		nameID := r.URL.Query().Get("name_id")
		sessionIndex := r.URL.Query().Get("session_index")
		relayState := oauthStateOrEmpty(r)
		_, _, redirectURL, err := BuildSAMLLogoutRequest(options.Config, nameID, sessionIndex, relayState)
		if err != nil {
			http.Error(w, "SAML logout is not configured.", http.StatusInternalServerError)
			return
		}
		Logout(w, r)
		http.Redirect(w, r.Request, redirectURL, http.StatusFound)
	}
	callback := func(w http.ResponseWriter, r *web.Request) {
		_ = r.ParseForm()
		if requestXML := r.FormValue("SAMLRequest"); requestXML != "" {
			content, err := decodeSAMLRedirectPayload(requestXML)
			if err != nil {
				http.Error(w, "Invalid SAML logout request.", http.StatusBadRequest)
				return
			}
			request, err := ParseSAMLLogoutRequest(options.Config, content)
			if err != nil {
				http.Error(w, "Invalid SAML logout request.", http.StatusBadRequest)
				return
			}
			Logout(w, r)
			_, _, redirectURL, err := BuildSAMLLogoutResponse(options.Config, request.ID, "", r.FormValue("RelayState"))
			if err != nil {
				http.Error(w, "Could not build SAML logout response.", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r.Request, redirectURL, http.StatusFound)
			return
		}
		if responseXML := r.FormValue("SAMLResponse"); responseXML != "" {
			content, err := decodeSAMLRedirectPayload(responseXML)
			if err != nil {
				http.Error(w, "Invalid SAML logout response.", http.StatusBadRequest)
				return
			}
			if err := ParseSAMLLogoutResponse(options.Config, content, ""); err != nil {
				http.Error(w, "Invalid SAML logout response.", http.StatusBadRequest)
				return
			}
			Logout(w, r)
			target := options.SuccessURL
			if target == "" || safeNext(target) == "" {
				target = "/"
			}
			http.Redirect(w, r.Request, target, http.StatusFound)
			return
		}
		http.Error(w, "Missing SAML logout payload.", http.StatusBadRequest)
	}
	return start, callback
}

func oauthStateOrEmpty(r *web.Request) string {
	return r.URL.Query().Get("relay_state")
}

func decodeSAMLRedirectPayload(value string) ([]byte, error) {
	if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value)); err == nil {
		return maybeInflateSAML(decoded)
	}
	if raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(value)); err == nil {
		return maybeInflateSAML(raw)
	}
	return nil, errors.New("invalid base64")
}

// maxSAMLMessage bounds a decompressed redirect payload.
const maxSAMLMessage = 1 << 20

func maybeInflateSAML(data []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return trimmed, nil
	}
	reader := flate.NewReader(bytes.NewReader(data))
	defer reader.Close()
	var out bytes.Buffer
	if _, err := out.ReadFrom(io.LimitReader(reader, maxSAMLMessage+1)); err != nil {
		return nil, err
	}
	if out.Len() > maxSAMLMessage {
		return nil, errors.New("auth: SAML message is too large")
	}
	return out.Bytes(), nil
}
