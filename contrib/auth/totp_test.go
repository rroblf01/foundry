package auth

import (
	"testing"
	"time"
)

func TestTOTP_RFC4226Vectors(t *testing.T) {
	totp := &TOTP{Secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", Digits: 6}
	want := []string{
		"755224", "287082", "359152", "969429", "338314",
		"254676", "287922", "162583", "399871", "520489",
	}
	for counter, expected := range want {
		got, err := totp.CodeAt(uint64(counter))
		if err != nil {
			t.Fatal(err)
		}
		if got != expected {
			t.Fatalf("counter %d = %s, want %s", counter, got, expected)
		}
	}
}

func TestTOTP_RFC6238Vectors(t *testing.T) {
	// RFC 6238 uses the ASCII secret "12345678901234567890".
	totp := &TOTP{Secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", Digits: 8, Algorithm: "SHA1"}
	times := []int64{59, 1111111109, 1111111111, 1234567890, 2000000000, 20000000000}
	want := []string{"94287082", "07081804", "14050471", "89005924", "69279037", "65353130"}
	for i, unix := range times {
		got, err := totp.Code(time.Unix(unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != want[i] {
			t.Fatalf("time %d = %s, want %s", unix, got, want[i])
		}
	}
}

func TestTOTPVerifyAndURL(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	totp := DefaultTOTP(secret)
	now := time.Unix(1700000000, 0)
	code, err := totp.Code(now)
	if err != nil {
		t.Fatal(err)
	}
	if !totp.Verify(code, now) {
		t.Fatal("current code rejected")
	}
	if totp.Verify(code, now.Add(90*time.Second)) {
		t.Fatal("code accepted outside skew")
	}
	if totp.Verify("000000", now) && code != "000000" {
		t.Fatal("wrong code accepted")
	}
	totp.Skew = 0
	if totp.Verify(code, now.Add(30*time.Second)) {
		t.Fatal("next period accepted with zero skew")
	}
	totp.Skew = 1
	if !totp.Verify(code, now.Add(30*time.Second)) {
		t.Fatal("next period rejected with skew")
	}
	link := totp.URL("Foundry", "ada@example.com")
	if link == "" || link[:15] != "otpauth://totp/" {
		t.Fatalf("url = %q", link)
	}
	if _, err := (&TOTP{Secret: "!!!"}).Code(now); err == nil {
		t.Fatal("invalid secret accepted")
	}
	if _, err := (&TOTP{Secret: secret, Algorithm: "MD5"}).Code(now); err == nil {
		t.Fatal("unsupported algorithm accepted")
	}
}
