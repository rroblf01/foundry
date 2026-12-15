package blake2b

import (
	"bytes"
	"crypto"
	"encoding/hex"
	"io"
	"testing"
)

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	out, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestKnownVectors(t *testing.T) {
	cases := []struct {
		input  string
		sum512 string
		sum384 string
		sum256 string
	}{
		{
			"",
			"786a02f742015903c6c6fd852552d272912f4740e15847618a86e217f71f5419d25e1031afee585313896444934eb04b903a685b1448b755d56f701afe9be2ce",
			"b32811423377f52d7862286ee1a72ee540524380fda1724a6f25d7978c6fd3244a6caf0498812673c5e05ef583825100",
			"0e5751c026e543b2e8ab2eb06099daa1d1e5df47778f7787faab45cdf12fe3a8",
		},
		{
			"abc",
			"ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923",
			"6f56a82c8e7ef526dfe182eb5212f7db9df1317e57815dbda46083fc30f54ee6c66ba83be64b302d7cba6ce15bb556f4",
			"bddd813c634239723171ef3fee98579b94964e3bb1cb3e427262c8c068d52319",
		},
	}
	for _, test := range cases {
		got512 := Sum512([]byte(test.input))
		if !bytes.Equal(got512[:], mustHex(t, test.sum512)) {
			t.Errorf("Sum512(%q) = %x", test.input, got512)
		}
		got384 := Sum384([]byte(test.input))
		if !bytes.Equal(got384[:], mustHex(t, test.sum384)) {
			t.Errorf("Sum384(%q) = %x", test.input, got384)
		}
		got256 := Sum256([]byte(test.input))
		if !bytes.Equal(got256[:], mustHex(t, test.sum256)) {
			t.Errorf("Sum256(%q) = %x", test.input, got256)
		}
	}

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	h, err := New512(key)
	if err != nil {
		t.Fatal(err)
	}
	h.Write([]byte("abc"))
	got := h.Sum(nil)
	if !bytes.Equal(got, mustHex(t, "9af0244b7da7fe29d90a89727e06a0c93977ce1ad7edcb76ac0b24142194ea00c77be4a1d3fededd31d5a593625a508e742fc90d708f8b48a5c246e4e8e42d94")) {
		t.Fatalf("keyed Sum512 = %x", got)
	}
}

func TestNewValidationAndStreaming(t *testing.T) {
	for _, size := range []int{0, 65, -1} {
		if _, err := New(size, nil); err != errHashSize {
			t.Errorf("New(%d) error = %v", size, err)
		}
	}
	if _, err := New512(make([]byte, Size+1)); err != errKeySize {
		t.Fatalf("long key error = %v", err)
	}
	sizes := []int{0, 1, 10, 127, 128, 129, 255, 256, 257, 300}
	for _, size := range sizes {
		data := bytes.Repeat([]byte("0123456789abcdef"), (size+15)/16)[:size]
		expected := Sum512(data)
		stepFuncs := []func(int) int{
			func(int) int { return size },
			func(int) int { return 1 },
			func(offset int) int { return offset + []int{17, 64, 129, 1}[offset%4] },
		}
		for pattern, step := range stepFuncs {
			h, _ := New512(nil)
			for offset := 0; offset < size; {
				end := step(offset)
				if end <= offset {
					end = offset + 1
				}
				if end > size {
					end = size
				}
				n, err := h.Write(data[offset:end])
				if err != nil || n != end-offset {
					t.Fatalf("Write(size=%d, pattern=%d) = %d, %v", size, pattern, n, err)
				}
				offset = end
			}
			got := h.Sum(nil)
			if !bytes.Equal(got, expected[:]) {
				t.Errorf("streaming size=%d pattern=%d mismatch", size, pattern)
			}
			if h.BlockSize() != BlockSize || h.Size() != Size {
				t.Errorf("digest sizes = %d/%d", h.BlockSize(), h.Size())
			}
			h.Reset()
			h.Write(data)
			if !bytes.Equal(h.Sum(nil), expected[:]) {
				t.Errorf("reset size=%d mismatch", size)
			}
		}
	}
	if _, err := New256(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := New384(nil); err != nil {
		t.Fatal(err)
	}
}

func TestDigestKeyedAndStateMarshaling(t *testing.T) {
	// Keyed digests hit the Write offset>0 branch.
	h, err := New512(bytes.Repeat([]byte("k"), 64))
	if err != nil {
		t.Fatal(err)
	}
	h.Write([]byte("abc"))
	first := h.Sum(nil)

	h, _ = New512(bytes.Repeat([]byte("k"), 64))
	if _, err := h.(*digest).MarshalBinary(); err == nil {
		t.Fatal("keyed digest marshaled")
	}

	emptyDigest, _ := New512(nil)
	state, err := emptyDigest.(*digest).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	restored, _ := New512(nil)
	if err := restored.(*digest).UnmarshalBinary(state); err != nil {
		t.Fatal(err)
	}
	emptySum := Sum512(nil)
	if restored.Size() != Size || !bytes.Equal(restored.Sum(nil), emptySum[:]) {
		t.Fatal("empty state round trip mismatch")
	}

	h1, _ := New512(nil)
	h1.Write([]byte("hello "))
	state, err = h1.(*digest).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := New512(nil)
	if err := h2.(*digest).UnmarshalBinary(state); err != nil {
		t.Fatal(err)
	}
	h2.Write([]byte("world"))
	want := Sum512([]byte("hello world"))
	if !bytes.Equal(h2.Sum(nil), want[:]) {
		t.Fatal("resumed digest mismatch")
	}

	if first == nil {
		t.Fatal("keyed digest returned nil")
	}

	target, _ := New512(nil)
	if err := target.(*digest).UnmarshalBinary([]byte("bad state")); err == nil {
		t.Fatal("invalid magic accepted")
	}
	if err := target.(*digest).UnmarshalBinary([]byte("b2x")); err == nil {
		t.Fatal("wrong magic accepted")
	}
	badMagic := append([]byte("b2b"), make([]byte, marshaledSize-len(magic))...)
	if err := target.(*digest).UnmarshalBinary(badMagic[:len(badMagic)-1]); err == nil {
		t.Fatal("short state accepted")
	}
}

func TestXOFBranches(t *testing.T) {
	if _, err := NewXOF(10, make([]byte, 65)); err != errKeySize {
		t.Fatalf("XOF key error = %v", err)
	}
	if _, err := NewXOF(magicUnknownOutputLength, nil); err == nil {
		t.Fatal("magic unknown length accepted")
	}
	x, err := NewXOF(200, []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	x.Write([]byte("abc"))
	if x.(*xof).BlockSize() != BlockSize {
		t.Fatalf("XOF block size = %d", x.(*xof).BlockSize())
	}
	var out bytes.Buffer
	for _, size := range []int{1, 2, 130, 1000, 1} {
		buf := make([]byte, size)
		n, err := x.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if out.Len() != 200 {
		t.Fatalf("XOF output = %d bytes", out.Len())
	}
	first := append([]byte(nil), out.Bytes()...)

	// Write after read panics.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("write after read did not panic")
			}
		}()
		x.Write([]byte("x"))
	}()

	// Clone preserves state; Reset rewinds and must produce identical bytes.
	clone := x.Clone()
	if clone.(*xof).BlockSize() != BlockSize {
		t.Fatal("clone block size")
	}
	x.Reset()
	x.Write([]byte("abc"))
	resetOut := make([]byte, 200)
	if _, err := io.ReadFull(x, resetOut); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, resetOut) {
		t.Fatal("reset XOF differs")
	}

	unknown, err := NewXOF(OutputLengthUnknown, nil)
	if err != nil {
		t.Fatal(err)
	}
	unknown.Write([]byte("data"))
	prefix := make([]byte, 10)
	if _, err := io.ReadFull(unknown, prefix); err != nil {
		t.Fatal(err)
	}
	if unknown.Clone() == nil {
		t.Fatal("unknown XOF clone is nil")
	}
	unknown.Reset()
	unknown.Write([]byte("data"))
	again := make([]byte, 10)
	if _, err := io.ReadFull(unknown, again); err != nil || !bytes.Equal(prefix, again) {
		t.Fatalf("unknown XOF reset = %x/%x, %v", prefix, again, err)
	}

	// Standard library hash registration.
	if crypto.BLAKE2b_512.New().Size() != Size {
		t.Fatal("registered BLAKE2b_512 has wrong size")
	}
}

func TestSumLongInputs(t *testing.T) {
	for _, size := range []int{128, 129, 256, 512, 1000} {
		data := bytes.Repeat([]byte("x"), size)
		direct := Sum512(data)
		h, _ := New512(nil)
		h.Write(data)
		if !bytes.Equal(h.Sum(nil), direct[:]) {
			t.Errorf("long input %d mismatch", size)
		}
	}
}
