package bcrypt

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestGenerateCompareAndCost(t *testing.T) {
	hash, err := GenerateFromPassword([]byte("secret"), MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != 60 || !strings.HasPrefix(string(hash), "$2a$04$") {
		t.Fatalf("hash = %q", hash)
	}
	if err := CompareHashAndPassword(hash, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if err := CompareHashAndPassword(hash, []byte("wrong")); !errors.Is(err, ErrMismatchedHashAndPassword) {
		t.Fatalf("wrong password error = %v", err)
	}
	cost, err := Cost(hash)
	if err != nil || cost != MinCost {
		t.Fatalf("cost = %d, %v", cost, err)
	}
	if _, err := GenerateFromPassword(make([]byte, 73), MinCost); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("long password error = %v", err)
	}
	if _, err := GenerateFromPassword([]byte("secret"), MaxCost+1); err == nil {
		t.Fatal("cost above maximum accepted")
	} else {
		var invalid InvalidCostError
		if !errors.As(err, &invalid) {
			t.Fatalf("cost error type = %T", err)
		}
		if !strings.Contains(invalid.Error(), "outside allowed") {
			t.Fatalf("InvalidCostError = %q", invalid.Error())
		}
	}
	if err := checkCost(MinCost); err != nil {
		t.Fatal(err)
	}
	if err := checkCost(MaxCost); err != nil {
		t.Fatal(err)
	}

	// A cost below MinCost falls back to DefaultCost.
	hashDefault, err := GenerateFromPassword([]byte("secret"), 3)
	if err != nil {
		t.Fatal(err)
	}
	cost, err = Cost(hashDefault)
	if err != nil || cost != DefaultCost {
		t.Fatalf("default cost = %d, %v", cost, err)
	}

	// A generated hash with a non-empty minor version is formatted with it.
	parsed, err := newFromHash(hash)
	if err != nil {
		t.Fatal(err)
	}
	parsed.minor = 0
	if got := parsed.Hash(); len(got) != 59 || !strings.HasPrefix(string(got), "$2$04$") {
		t.Fatalf("hash without minor = %q", got)
	}
	if text := parsed.String(); !strings.Contains(text, "cost: 4") {
		t.Fatalf("hashed String = %q", text)
	}
}

func TestCompareErrors(t *testing.T) {
	if err := CompareHashAndPassword([]byte("short"), []byte("x")); !errors.Is(err, ErrHashTooShort) {
		t.Fatalf("short hash error = %v", err)
	}
	hashLike := func(prefix, body string) []byte {
		out := make([]byte, 60)
		for i := range out {
			out[i] = 'a'
		}
		copy(out, prefix)
		copy(out[len(prefix):], body)
		return out
	}
	invalidPrefix := hashLike("x", "$2a$04$")
	var prefixErr InvalidHashPrefixError
	if err := CompareHashAndPassword(invalidPrefix, []byte("x")); !errors.As(err, &prefixErr) {
		t.Fatalf("prefix error = %v", err)
	} else if !strings.Contains(prefixErr.Error(), "must start with '$'") {
		t.Fatalf("InvalidHashPrefixError = %q", prefixErr.Error())
	}
	version := hashLike("$9a$04$", "")
	var versionErr HashVersionTooNewError
	if err := CompareHashAndPassword(version, []byte("x")); !errors.As(err, &versionErr) {
		t.Fatalf("version error = %v", err)
	} else if !strings.Contains(versionErr.Error(), "version '9'") {
		t.Fatalf("HashVersionTooNewError = %q", versionErr.Error())
	}
	badCost := hashLike("$2a$xx$", "")
	if err := CompareHashAndPassword(badCost, []byte("x")); err == nil {
		t.Fatal("invalid cost string accepted")
	}
	tooHigh := hashLike("$2a$99$", "")
	var costErr InvalidCostError
	if err := CompareHashAndPassword(tooHigh, []byte("x")); !errors.As(err, &costErr) {
		t.Fatalf("cost error = %v", err)
	}
	badSalt := []byte("$2a$04$" + strings.Repeat("!", 22) + strings.Repeat("a", 31))
	if err := CompareHashAndPassword(badSalt, []byte("x")); err == nil {
		t.Fatal("invalid salt accepted")
	}
}

func TestBase64Codec(t *testing.T) {
	for _, length := range []int{0, 1, 2, 3, 16, 23} {
		input := make([]byte, length)
		for i := range input {
			input[i] = byte(i * 7)
		}
		encoded := base64Encode(input)
		if bytes.Contains(encoded, []byte("=")) {
			t.Errorf("encoded %d bytes contains padding: %q", length, encoded)
		}
		decoded, err := base64Decode(encoded)
		if err != nil {
			t.Fatalf("decode %q: %v", encoded, err)
		}
		if length > 0 && !bytes.Equal(decoded[:length], input) {
			t.Errorf("round trip %d bytes = %x, want %x", length, decoded[:length], input)
		}
	}
	if _, err := base64Decode([]byte("!!!!")); err == nil {
		t.Fatal("invalid base64 accepted")
	}
}
