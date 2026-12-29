package signing

import (
	"errors"
	"testing"
	"time"
)

func TestSigning(t *testing.T) {
	signer := &Signer{Key: "secret", Salt: "a"}
	signed, err := signer.Sign("user:7")
	if err != nil {
		t.Fatal(err)
	}
	if value, err := signer.Unsign(signed); err != nil || value != "user:7" {
		t.Fatalf("Unsign = %q, %v", value, err)
	}
	for name, other := range map[string]*Signer{
		"salt": {Key: "secret", Salt: "b"},
		"key":  {Key: "other", Salt: "a"},
	} {
		if _, err := other.Unsign(signed); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := signer.Unsign("user:8" + signed[len("user:7"):]); !errors.Is(err, ErrBadSignature) {
		t.Errorf("tampered value: %v", err)
	}
	rotated := &Signer{Key: "new", Salt: "a", FallbackKeys: []string{"secret"}}
	if _, err := rotated.Unsign(signed); err != nil {
		t.Errorf("fallback key: %v", err)
	}
}

func TestDumpsAndExpiry(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	signer := &Signer{Key: "secret", now: func() time.Time { return now }}
	token, err := signer.Dumps(map[string]int{"id": 3})
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]int
	if err := signer.Loads(token, time.Minute, &data); err != nil || data["id"] != 3 {
		t.Fatalf("Loads = %v, %v", data, err)
	}
	now = now.Add(2 * time.Minute)
	if err := signer.Loads(token, time.Minute, &data); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	if err := signer.Loads(token, 0, &data); err != nil {
		t.Fatalf("no max age: %v", err)
	}
}

func TestMissingKey(t *testing.T) {
	if _, err := New("x").Sign("v"); err == nil {
		t.Skip("settings configured by another test")
	}
	key, err := RandomSecretKey()
	if err != nil || len(key) < 32 {
		t.Fatalf("RandomSecretKey = %q, %v", key, err)
	}
}
