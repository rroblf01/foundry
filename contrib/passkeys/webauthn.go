package passkeys

// Verification of WebAuthn responses (https://www.w3.org/TR/webauthn-2/, §7.1
// and §7.2) for passkeys: user verification is required and attestation is not
// asked for, so attestation statements are not examined.

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
)

// COSE algorithm identifiers.
const (
	algES256 = -7
	algEdDSA = -8
	algRS256 = -257
)

const (
	flagUserPresent  = 1 << 0
	flagUserVerified = 1 << 2
	flagAttested     = 1 << 6
	flagExtensions   = 1 << 7
)

// ErrVerification is wrapped by every rejection of a passkey response.
var ErrVerification = errors.New("passkeys: verification failed")

func rejected(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrVerification}, args...)...)
}

// relyingParty is what a response must have been made for.
type relyingParty struct {
	id      string
	origins []string
}

// clientData checks the JSON the browser signed over and returns its challenge.
func (rp relyingParty) clientData(raw []byte, kind string) (string, error) {
	var data struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", rejected("client data is not JSON")
	}
	switch {
	case data.Type != kind:
		return "", rejected("unexpected type %q", data.Type)
	case !slices.Contains(rp.origins, data.Origin):
		return "", rejected("unexpected origin %q", data.Origin)
	case data.CrossOrigin:
		return "", rejected("cross-origin request")
	case data.Challenge == "":
		return "", rejected("no challenge")
	}
	return data.Challenge, nil
}

type authenticatorData struct {
	flags     byte
	signCount uint32
	// Present only when a credential is being registered.
	credentialID []byte
	coseKey      map[any]any
}

func (rp relyingParty) authenticatorData(raw []byte, registering bool) (authenticatorData, error) {
	var out authenticatorData
	if len(raw) < 37 {
		return out, rejected("short authenticator data")
	}
	hash := sha256.Sum256([]byte(rp.id))
	if !bytes.Equal(raw[:32], hash[:]) {
		return out, rejected("made for another site")
	}
	out.flags = raw[32]
	out.signCount = binary.BigEndian.Uint32(raw[33:37])
	if out.flags&flagUserPresent == 0 || out.flags&flagUserVerified == 0 {
		return out, rejected("the user was not verified")
	}
	rest := raw[37:]
	if registering != (out.flags&flagAttested != 0) {
		return out, rejected("unexpected credential data")
	}
	if registering {
		// AAGUID (16 bytes), then the credential id and its public key.
		if len(rest) < 18 {
			return out, rejected("short credential data")
		}
		length := int(binary.BigEndian.Uint16(rest[16:18]))
		rest = rest[18:]
		if length == 0 || length > 1023 || len(rest) < length {
			return out, rejected("bad credential id")
		}
		out.credentialID, rest = rest[:length], rest[length:]
		item, after, err := decodeCBOR(rest, 0)
		if err != nil {
			return out, rejected("bad public key")
		}
		key, ok := item.(map[any]any)
		if !ok {
			return out, rejected("bad public key")
		}
		out.coseKey, rest = key, after
	}
	if out.flags&flagExtensions != 0 {
		_, after, err := decodeCBOR(rest, 0)
		if err != nil {
			return out, rejected("bad extensions")
		}
		rest = after
	}
	if len(rest) != 0 {
		return out, rejected("trailing authenticator data")
	}
	return out, nil
}

// publicKey reads a COSE key (RFC 9053).
func publicKey(cose map[any]any) (crypto.PublicKey, int, error) {
	integer := func(label int64) int64 { value, _ := cose[label].(int64); return value }
	octets := func(label int64) []byte { value, _ := cose[label].([]byte); return value }
	kty, algorithm := integer(1), integer(3)
	switch {
	case kty == 2 && algorithm == algES256 && integer(-1) == 1:
		x, y := octets(-2), octets(-3)
		if len(x) != 32 || len(y) != 32 {
			return nil, 0, rejected("bad EC key")
		}
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), slices.Concat([]byte{4}, x, y))
		if err != nil {
			return nil, 0, rejected("bad EC key")
		}
		return key, algES256, nil
	case kty == 1 && algorithm == algEdDSA && integer(-1) == 6:
		x := octets(-2)
		if len(x) != ed25519.PublicKeySize {
			return nil, 0, rejected("bad Ed25519 key")
		}
		return ed25519.PublicKey(bytes.Clone(x)), algEdDSA, nil
	case kty == 3 && algorithm == algRS256:
		n, e := new(big.Int).SetBytes(octets(-1)), new(big.Int).SetBytes(octets(-2))
		if n.BitLen() < 2048 || n.BitLen() > 8192 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 || e.Bit(0) == 0 {
			return nil, 0, rejected("bad RSA key")
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, algRS256, nil
	}
	return nil, 0, rejected("unsupported key type")
}

type credential struct {
	id        []byte
	publicKey []byte // PKIX
	algorithm int
	signCount uint32
}

// registration checks the response of navigator.credentials.create. The caller
// has to check the returned challenge.
func (rp relyingParty) registration(clientDataJSON, attestationObject []byte) (credential, string, error) {
	var out credential
	challenge, err := rp.clientData(clientDataJSON, "webauthn.create")
	if err != nil {
		return out, "", err
	}
	item, rest, err := decodeCBOR(attestationObject, 0)
	object, ok := item.(map[any]any)
	if err != nil || !ok || len(rest) != 0 {
		return out, "", rejected("bad attestation object")
	}
	raw, ok := object["authData"].([]byte)
	if !ok {
		return out, "", rejected("no authenticator data")
	}
	data, err := rp.authenticatorData(raw, true)
	if err != nil {
		return out, "", err
	}
	key, algorithm, err := publicKey(data.coseKey)
	if err != nil {
		return out, "", err
	}
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return out, "", rejected("bad public key")
	}
	return credential{id: data.credentialID, publicKey: der, algorithm: algorithm, signCount: data.signCount}, challenge, nil
}

// assertion checks the response of navigator.credentials.get against a stored
// credential and returns the new signature counter and the challenge, which the
// caller has to check.
func (rp relyingParty) assertion(stored credential, clientDataJSON, authData, signature []byte) (uint32, string, error) {
	challenge, err := rp.clientData(clientDataJSON, "webauthn.get")
	if err != nil {
		return 0, "", err
	}
	data, err := rp.authenticatorData(authData, false)
	if err != nil {
		return 0, "", err
	}
	key, err := x509.ParsePKIXPublicKey(stored.publicKey)
	if err != nil {
		return 0, "", fmt.Errorf("passkeys: stored public key: %w", err)
	}
	clientHash := sha256.Sum256(clientDataJSON)
	signed := slices.Concat(authData, clientHash[:])
	digest := sha256.Sum256(signed)
	valid := false
	switch typed := key.(type) {
	case *ecdsa.PublicKey:
		valid = stored.algorithm == algES256 && ecdsa.VerifyASN1(typed, digest[:], signature)
	case ed25519.PublicKey:
		valid = stored.algorithm == algEdDSA && ed25519.Verify(typed, signed, signature)
	case *rsa.PublicKey:
		valid = stored.algorithm == algRS256 && rsa.VerifyPKCS1v15(typed, crypto.SHA256, digest[:], signature) == nil
	}
	if !valid {
		return 0, "", rejected("bad signature")
	}
	// A counter that does not advance means the key was copied. Synced
	// passkeys always report zero.
	if (data.signCount != 0 || stored.signCount != 0) && data.signCount <= stored.signCount {
		return 0, "", rejected("the signature counter did not advance")
	}
	return data.signCount, challenge, nil
}
