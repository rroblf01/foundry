// Package crypto implements the cryptographic primitives Foundry needs that
// are not provided by the standard library: PBKDF2 key derivation and
// constant-time comparison helpers. Everything here is implemented with the
// crypto packages of the standard library.
package crypto

import (
	"crypto/hmac"
	"crypto/subtle"
	"encoding/binary"
	"hash"
)

// PBKDF2Key derives a key of keyLen bytes from password and salt using the
// PBKDF2 algorithm described in RFC 2898 with the hash constructor h.
func PBKDF2Key(password, salt []byte, iter, keyLen int, h func() hash.Hash) []byte {
	if iter < 1 {
		iter = 1
	}
	prf := hmac.New(h, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen

	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	u := make([]byte, hashLen)

	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		prf.Reset()
		prf.Write(salt)
		prf.Write(buf[:])
		u = prf.Sum(u[:0])

		t := make([]byte, hashLen)
		copy(t, u)
		for n := 2; n <= iter; n++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for i := range t {
				t[i] ^= u[i]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

// Equal compares two byte slices in constant time.
func Equal(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}
