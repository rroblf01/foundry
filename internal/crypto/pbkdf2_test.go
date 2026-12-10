package crypto

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// Test vectors from RFC 7914 section 11 (PBKDF2-HMAC-SHA-256).
func TestPBKDF2SHA256(t *testing.T) {
	tests := []struct {
		iterations int
		want       string
	}{
		{1, "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"},
		{2, "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43"},
		{4096, "c5e478d59288c841aa530db6845c4c8d962893a001ce4e11a4963873aa98134a"},
	}
	for _, tt := range tests {
		got := PBKDF2Key([]byte("password"), []byte("salt"), tt.iterations, 32, sha256.New)
		if hex.EncodeToString(got) != tt.want {
			t.Errorf("iterations %d: got %x, want %s", tt.iterations, got, tt.want)
		}
	}
}

func TestEqual(t *testing.T) {
	if !Equal([]byte("abc"), []byte("abc")) {
		t.Error("Equal returned false for equal inputs")
	}
	if Equal([]byte("abc"), []byte("abd")) {
		t.Error("Equal returned true for different inputs")
	}
	if Equal([]byte("abc"), []byte("abcd")) {
		t.Error("Equal returned true for different lengths")
	}
}
