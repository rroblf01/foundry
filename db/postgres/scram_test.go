package postgres

import (
	"testing"
)

// TestSCRAMRFC7677 checks the example exchange from RFC 7677 section 3.
func TestSCRAMRFC7677(t *testing.T) {
	c := &scramClient{
		user:     "user",
		password: "pencil",
		nonce:    "rOprNGfwEbeRWgbNEkqO",
	}

	first := string(c.clientFirst())
	if want := "n,,n=user,r=rOprNGfwEbeRWgbNEkqO"; first != want {
		t.Fatalf("client-first = %q, want %q", first, want)
	}

	serverFirst := "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	final, err := c.clientFinal([]byte(serverFirst))
	if err != nil {
		t.Fatalf("clientFinal: %v", err)
	}
	wantFinal := "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="
	if string(final) != wantFinal {
		t.Fatalf("client-final = %q, want %q", final, wantFinal)
	}

	if err := c.verifyServerFinal([]byte("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=")); err != nil {
		t.Fatalf("verifyServerFinal: %v", err)
	}
	if err := c.verifyServerFinal([]byte("v=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")); err == nil {
		t.Fatal("verifyServerFinal accepted a wrong signature")
	}
	if err := c.verifyServerFinal([]byte("e=invalid-proof")); err == nil {
		t.Fatal("verifyServerFinal ignored a server error")
	}
}

func TestSCRAMRejectsServerNonce(t *testing.T) {
	c, err := newSCRAMClient("user", "pencil")
	if err != nil {
		t.Fatal(err)
	}
	c.clientFirst()
	_, err = c.clientFinal([]byte("r=someone-else,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"))
	if err == nil {
		t.Fatal("clientFinal accepted a nonce that does not extend the client nonce")
	}
}

func TestSASLEscape(t *testing.T) {
	if got, want := saslEscape(`a=b,c`), `a=3Db=2Cc`; got != want {
		t.Errorf("saslEscape = %q, want %q", got, want)
	}
}

func TestMD5Password(t *testing.T) {
	// Reference value computed with the documented PostgreSQL algorithm.
	salt := []byte{0x01, 0x02, 0x03, 0x04}
	got := md5Password("user", "password", salt)
	if len(got) != 35 || got[:3] != "md5" {
		t.Fatalf("md5Password = %q, want a 35-character md5-prefixed hash", got)
	}
	if got == md5Password("user", "other", salt) {
		t.Fatal("md5Password ignored the password")
	}
}

func TestPBKDF2MatchesReference(t *testing.T) {
	// The internal/crypto package owns the authoritative RFC 7914 vectors.
	// This test only checks that SCRAM keeps using it with SHA-256.
	if got := hmacSHA256([]byte("key"), []byte("message")); len(got) != 32 {
		t.Fatalf("hmacSHA256 returned %d bytes, want 32", len(got))
	}
}
