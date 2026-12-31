package passkeys

import "testing"

func FuzzAuthenticatorData(f *testing.F) {
	rp := relyingParty{id: "localhost"}
	f.Add([]byte{0xa1, 0x01, 0x02})
	f.Add([]byte{0x9b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add(make([]byte, 64))
	f.Fuzz(func(t *testing.T, data []byte) {
		if item, _, err := decodeCBOR(data, 0); err == nil {
			if key, ok := item.(map[any]any); ok {
				_, _, _ = publicKey(key)
			}
		}
		_, _ = rp.authenticatorData(data, true)
		_, _ = rp.authenticatorData(data, false)
	})
}
