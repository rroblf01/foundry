package auth

import (
	"strings"
	"testing"
)

func TestArgon2Hash(t *testing.T) {
	hash, err := HashArgon2With("secret", 1, 64, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("hash = %q", hash)
	}
	if !CheckPassword(hash, "secret") {
		t.Fatal("correct password rejected")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("wrong password accepted")
	}
	if CheckPassword(hash+"x", "secret") {
		t.Fatal("tampered hash accepted")
	}
	if !IsPasswordHash(hash) {
		t.Fatal("argon2 hash not recognised")
	}
}

func TestScryptHash(t *testing.T) {
	hash, err := HashScryptWith("secret", 1024, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "scrypt$1024$8$1$") {
		t.Fatalf("hash = %q", hash)
	}
	if !CheckPassword(hash, "secret") || CheckPassword(hash, "wrong") {
		t.Fatal("scrypt verification failed")
	}
	if !IsPasswordHash(hash) {
		t.Fatal("scrypt hash not recognised")
	}
	for _, malformed := range []string{"scrypt$bad$8$1$x$y", "scrypt$1024$0$1$x$y", "scrypt$1024$8$1$x$!!!"} {
		if CheckPassword(malformed, "secret") {
			t.Fatalf("malformed scrypt accepted: %q", malformed)
		}
	}
}

func TestBcryptHash(t *testing.T) {
	hash, err := HashBcryptWith("secret", 4)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") || len(hash) != 60 {
		t.Fatalf("hash = %q", hash)
	}
	if !CheckPassword(hash, "secret") || CheckPassword(hash, "wrong") {
		t.Fatal("bcrypt verification failed")
	}
	if !IsPasswordHash(hash) {
		t.Fatal("bcrypt hash not recognised")
	}
}

func TestDefaultAlgorithmAndRehash(t *testing.T) {
	original := DefaultAlgorithm
	defer func() { DefaultAlgorithm = original }()
	if err := SetDefaultAlgorithm("argon2id"); err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || !CheckPassword(hash, "secret") {
		t.Fatalf("hash = %q", hash)
	}
	if NeedsRehash(hash) {
		t.Fatal("current algorithm reported as needing rehash")
	}
	if err := SetDefaultAlgorithm("pbkdf2_sha256"); err != nil {
		t.Fatal(err)
	}
	if !NeedsRehash(hash) {
		t.Fatal("argon2 hash should need rehash")
	}
	if NeedsRehash("garbage") == false {
		t.Fatal("garbage should need rehash")
	}
	if err := SetDefaultAlgorithm("missing"); err == nil {
		t.Fatal("unknown algorithm accepted")
	}
	if _, err := HashPasswordAlgorithm("secret", "missing"); err == nil {
		t.Fatal("unknown algorithm accepted")
	}
}
