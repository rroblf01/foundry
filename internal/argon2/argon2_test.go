package argon2

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func repeatByte(n int, value byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = value
	}
	return out
}

func TestRFC9106Vectors(t *testing.T) {
	password := repeatByte(32, 0x01)
	salt := repeatByte(16, 0x02)
	secret := repeatByte(8, 0x03)
	data := repeatByte(12, 0x04)
	cases := []struct {
		name string
		mode int
		want string
	}{
		{"argon2d", argon2d, "512b391b6f1162975371d30919734294f868e3be3984f3c1a13a4db9fabe4acb"},
		{"argon2i", argon2i, "c814d9d1dc7f37aa13f0d77f2494bda1c8de6b016dd388d29952a4c4672b6ce8"},
		{"argon2id", argon2id, "0d640df58d78766c08c037a34a8b53c9d01ef0452d75b65eb52520e96b01e659"},
	}
	for _, test := range cases {
		got := deriveKey(test.mode, password, salt, secret, data, 3, 32, 4, 32)
		want, err := hex.DecodeString(test.want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s = %x, want %s", test.name, got, test.want)
		}
	}
}

func TestKeyAndIDKeyProperties(t *testing.T) {
	salt := []byte("0123456789abcdef")
	i := Key([]byte("password"), salt, 2, 32, 1, 32)
	id := IDKey([]byte("password"), salt, 2, 32, 1, 32)
	if len(i) != 32 || len(id) != 32 {
		t.Fatalf("lengths = %d/%d", len(i), len(id))
	}
	if bytes.Equal(i, id) {
		t.Fatal("Argon2i and Argon2id returned identical keys")
	}
	again := IDKey([]byte("password"), salt, 2, 32, 1, 32)
	if !bytes.Equal(id, again) {
		t.Fatal("IDKey is not deterministic")
	}
	different := IDKey([]byte("other"), salt, 2, 32, 1, 32)
	if bytes.Equal(id, different) {
		t.Fatal("different passwords produced the same key")
	}
	// Tiny memory and unusual key lengths exercise clamping and the long hash.
	short := IDKey([]byte("p"), salt, 1, 0, 1, 16)
	if len(short) != 16 {
		t.Fatalf("short key length = %d", len(short))
	}
	long := Key([]byte("p"), salt, 1, 16, 1, 100)
	if len(long) != 100 {
		t.Fatalf("long key length = %d", len(long))
	}
	exact := IDKey([]byte("p"), salt, 1, 16, 1, 64)
	if len(exact) != 64 {
		t.Fatalf("64-byte key length = %d", len(exact))
	}
	multiple := IDKey([]byte("p"), salt, 1, 16, 1, 128)
	if len(multiple) != 128 {
		t.Fatalf("128-byte key length = %d", len(multiple))
	}
}

func TestInvalidParametersPanic(t *testing.T) {
	for _, test := range []struct {
		name string
		fn   func()
	}{
		{"time zero", func() { Key([]byte("p"), []byte("salt"), 0, 32, 1, 32) }},
		{"threads zero", func() { IDKey([]byte("p"), []byte("salt"), 1, 32, 0, 32) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			test.fn()
		})
	}
}
