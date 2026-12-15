package blowfish

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func decodeHex(t *testing.T, value string) []byte {
	t.Helper()
	out, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKnownVectors(t *testing.T) {
	cases := []struct {
		key        string
		plaintext  string
		ciphertext string
	}{
		{"0000000000000000", "0000000000000000", "4ef997456198dd78"},
		{"ffffffffffffffff", "ffffffffffffffff", "51866fd5b85ecb8a"},
		{"3000000000000000", "1000000000000001", "7d856f9a613063f2"},
		{"1111111111111111", "1111111111111111", "2466dd878b963c9d"},
	}
	for _, test := range cases {
		cipher, err := NewCipher(decodeHex(t, test.key))
		if err != nil {
			t.Fatal(err)
		}
		if cipher.BlockSize() != BlockSize {
			t.Fatalf("block size = %d", cipher.BlockSize())
		}
		plaintext := decodeHex(t, test.plaintext)
		expected := decodeHex(t, test.ciphertext)
		encrypted := make([]byte, BlockSize)
		cipher.Encrypt(encrypted, plaintext)
		if !bytes.Equal(encrypted, expected) {
			t.Errorf("Encrypt(key=%s) = %x, want %x", test.key, encrypted, expected)
		}
		decrypted := make([]byte, BlockSize)
		cipher.Decrypt(decrypted, encrypted)
		if !bytes.Equal(decrypted, plaintext) {
			t.Errorf("Decrypt(key=%s) = %x, want %x", test.key, decrypted, plaintext)
		}
	}
}

func TestKeyValidationAndSaltedCipher(t *testing.T) {
	for _, key := range [][]byte{nil, make([]byte, 57)} {
		if _, err := NewCipher(key); err == nil {
			t.Errorf("NewCipher accepted key length %d", len(key))
		} else if _, ok := err.(KeySizeError); !ok {
			t.Errorf("error type = %T", err)
		}
	}
	if err := (KeySizeError(57)); !strings.Contains(err.Error(), "57") {
		t.Errorf("KeySizeError = %q", err.Error())
	}
	if _, err := NewSaltedCipher(nil, []byte("salt")); err == nil {
		t.Fatal("NewSaltedCipher accepted an empty key")
	}
	plain, err := NewCipher([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	saltedEmpty, err := NewSaltedCipher([]byte("key"), nil)
	if err != nil {
		t.Fatal(err)
	}
	src := []byte("12345678")
	plainOut := make([]byte, 8)
	saltedEmpty.Encrypt(plainOut, src)
	direct := make([]byte, 8)
	plain.Encrypt(direct, src)
	if !bytes.Equal(plainOut, direct) {
		t.Fatal("empty salt cipher differs from NewCipher")
	}
	salted, err := NewSaltedCipher(bytes.Repeat([]byte("K"), 72), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	encrypted := make([]byte, 8)
	salted.Encrypt(encrypted, src)
	decrypted := make([]byte, 8)
	salted.Decrypt(decrypted, encrypted)
	if !bytes.Equal(decrypted, src) {
		t.Fatalf("salted round trip = %x", decrypted)
	}
}
