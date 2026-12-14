package postgres

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v2/internal/crypto"
)

// scramClient implements the client side of SCRAM-SHA-256 as defined by
// RFC 5802 and RFC 7677. Channel binding is not negotiated ("n,,"), which is
// what PostgreSQL expects over a plain or TLS connection.
type scramClient struct {
	user     string
	password string
	nonce    string

	clientFirstBare string
	serverSignature []byte
	authMessage     string
}

func newSCRAMClient(user, password string) (*scramClient, error) {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("postgres: generate SCRAM nonce: %w", err)
	}
	return &scramClient{
		user:     user,
		password: password,
		nonce:    base64.RawStdEncoding.EncodeToString(raw[:]),
	}, nil
}

// clientFirst returns the SCRAM client-first-message.
func (c *scramClient) clientFirst() []byte {
	c.clientFirstBare = "n=" + saslEscape(c.user) + ",r=" + c.nonce
	return []byte("n,," + c.clientFirstBare)
}

// clientFinal consumes the server-first-message and returns the
// client-final-message with its proof.
func (c *scramClient) clientFinal(serverFirst []byte) ([]byte, error) {
	attrs, err := parseSCRAMAttributes(string(serverFirst))
	if err != nil {
		return nil, err
	}
	serverNonce := attrs["r"]
	if !strings.HasPrefix(serverNonce, c.nonce) || len(serverNonce) <= len(c.nonce) {
		return nil, fmt.Errorf("postgres: SCRAM server nonce does not extend the client nonce")
	}
	salt, err := base64.StdEncoding.DecodeString(attrs["s"])
	if err != nil {
		return nil, fmt.Errorf("postgres: invalid SCRAM salt: %w", err)
	}
	iterations, err := strconv.Atoi(attrs["i"])
	if err != nil || iterations < 1 {
		return nil, fmt.Errorf("postgres: invalid SCRAM iteration count %q", attrs["i"])
	}

	saltedPassword := crypto.PBKDF2Key([]byte(c.password), salt, iterations, sha256.Size, sha256.New)
	clientKey := hmacSHA256(saltedPassword, []byte("Client Key"))
	storedKey := sha256.Sum256(clientKey)

	withoutProof := "c=biws,r=" + serverNonce
	c.authMessage = c.clientFirstBare + "," + string(serverFirst) + "," + withoutProof

	clientSignature := hmacSHA256(storedKey[:], []byte(c.authMessage))
	proof := make([]byte, len(clientKey))
	for i := range clientKey {
		proof[i] = clientKey[i] ^ clientSignature[i]
	}

	serverKey := hmacSHA256(saltedPassword, []byte("Server Key"))
	c.serverSignature = hmacSHA256(serverKey, []byte(c.authMessage))

	final := withoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof)
	return []byte(final), nil
}

// verifyServerFinal validates the server-final-message.
func (c *scramClient) verifyServerFinal(serverFinal []byte) error {
	attrs, err := parseSCRAMAttributes(string(serverFinal))
	if err != nil {
		return err
	}
	if serverErr, ok := attrs["e"]; ok {
		return fmt.Errorf("postgres: SCRAM authentication failed: %s", serverErr)
	}
	signature, err := base64.StdEncoding.DecodeString(attrs["v"])
	if err != nil {
		return fmt.Errorf("postgres: invalid SCRAM server signature: %w", err)
	}
	if !crypto.Equal(signature, c.serverSignature) {
		return fmt.Errorf("postgres: SCRAM server signature mismatch")
	}
	return nil
}

func parseSCRAMAttributes(message string) (map[string]string, error) {
	attrs := make(map[string]string)
	for _, part := range strings.Split(message, ",") {
		key, value, ok := strings.Cut(part, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("postgres: malformed SCRAM attribute %q", part)
		}
		attrs[key] = value
	}
	return attrs, nil
}

// saslEscape escapes '=' and ',' in a SCRAM username.
func saslEscape(s string) string {
	s = strings.ReplaceAll(s, "=", "=3D")
	return strings.ReplaceAll(s, ",", "=2C")
}

func hmacSHA256(key, message []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}

// md5Password computes the response to PostgreSQL's MD5 authentication.
func md5Password(user, password string, salt []byte) string {
	inner := md5.Sum([]byte(password + user))
	innerHex := hex.EncodeToString(inner[:])
	outer := md5.Sum(append([]byte(innerHex), salt...))
	return "md5" + hex.EncodeToString(outer[:])
}
