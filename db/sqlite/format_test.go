package sqlite

import (
	"bytes"
	"math"
	"testing"
)

func encodeVarint(value uint64) []byte {
	if value <= 0x7f {
		return []byte{byte(value)}
	}
	var buffer [9]byte
	if value&(uint64(0xff000000)<<32) != 0 {
		buffer[8] = byte(value)
		value >>= 8
		for i := 7; i >= 0; i-- {
			buffer[i] = byte(value&0x7f) | 0x80
			value >>= 7
		}
		return buffer[:]
	}
	n := 0
	for value > 0 {
		buffer[n] = byte(value & 0x7f)
		value >>= 7
		n++
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = buffer[n-1-i] | 0x80
	}
	out[n-1] &= 0x7f
	return out
}

func TestVarintRoundTrip(t *testing.T) {
	values := []uint64{
		0, 1, 127, 128, 16383, 16384, 2097151, 1 << 31, 1 << 40,
		math.MaxUint64, math.MaxInt64,
	}
	for _, value := range values {
		encoded := encodeVarint(value)
		decoded, n := readVarint(encoded)
		if n != len(encoded) || decoded != value {
			t.Errorf("varint %d: encoded %x, decoded %d in %d bytes", value, encoded, decoded, n)
		}
	}
	if _, n := readVarint(nil); n != 0 {
		t.Error("readVarint accepted an empty buffer")
	}
	if _, n := readVarint([]byte{0x80}); n != 0 {
		t.Error("readVarint accepted a truncated varint")
	}
}

func TestDecodeRecord(t *testing.T) {
	var payload bytes.Buffer
	// header: 7 serial types
	serials := []uint64{0, 1, 4, 7, 9, 17, 14}
	payload.WriteByte(byte(1 + len(serials)))
	for _, serial := range serials {
		payload.Write(encodeVarint(serial))
	}
	payload.WriteByte(0xfb) // int8 -5
	payload.Write([]byte{0x00, 0x00, 0x03, 0xe8})
	payload.Write([]byte{0x40, 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}) // 2.5
	payload.WriteString("hi")                                             // text of length 2
	payload.WriteByte(0xab)                                               // blob of length 1

	values, err := decodeRecord(payload.Bytes())
	if err != nil {
		t.Fatalf("decodeRecord: %v", err)
	}
	if len(values) != 7 {
		t.Fatalf("values = %d", len(values))
	}
	if values[0] != nil || values[1] != int64(-5) {
		t.Errorf("values[0:2] = %#v", values[:2])
	}
	if values[2] != int64(1000) || values[3] != 2.5 || values[4] != int64(1) {
		t.Errorf("numeric values = %#v", values[2:5])
	}
	if values[5] != "hi" {
		t.Errorf("text = %#v", values[5])
	}
	if blob, ok := values[6].([]byte); !ok || len(blob) != 1 || blob[0] != 0xab {
		t.Errorf("blob = %#v", values[6])
	}
}

func TestDecodeRecordCorrupt(t *testing.T) {
	cases := [][]byte{
		nil,
		{0x02},       // header length beyond payload
		{0x02, 0x81}, // truncated serial type
	}
	for _, payload := range cases {
		if _, err := decodeRecord(payload); err == nil {
			t.Errorf("decodeRecord(%x) succeeded, want error", payload)
		}
	}
}

func TestDecodeSerialIntegers(t *testing.T) {
	cases := []struct {
		serial uint64
		body   []byte
		want   int64
	}{
		{2, []byte{0xff, 0xfe}, -2},
		{3, []byte{0x00, 0x00, 0x01}, 1},
		{3, []byte{0xff, 0xff, 0xff}, -1},
		{5, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x07}, 7},
		{8, nil, 0},
		{9, nil, 1},
	}
	for _, tt := range cases {
		value, _, err := decodeSerial(tt.serial, tt.body)
		if err != nil || value != tt.want {
			t.Errorf("serial %d: value = %v, err = %v", tt.serial, value, err)
		}
	}
}

func TestParseColumns(t *testing.T) {
	sql := `CREATE TABLE "users" (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name VARCHAR(100) NOT NULL,
		"email" TEXT,
		[weird name] BLOB,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		score NUMERIC(10,2),
		PRIMARY KEY (id),
		UNIQUE (name),
		CHECK (length(name) > 0)
	)`
	columns, err := parseColumns(sql)
	if err != nil {
		t.Fatalf("parseColumns: %v", err)
	}
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	want := []string{"id", "name", "email", "weird name", "created_at", "score"}
	if len(names) != len(want) {
		t.Fatalf("columns = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("column %d = %q, want %q", i, names[i], want[i])
		}
	}
	if !columns[0].PrimaryKey {
		t.Error("id is not marked as primary key")
	}
	if columns[0].DeclType != "INTEGER" {
		t.Errorf("id type = %q", columns[0].DeclType)
	}
	if columns[5].DeclType != "NUMERIC(10,2)" {
		t.Errorf("score type = %q", columns[5].DeclType)
	}

	if _, err := parseColumns("nonsense"); err == nil {
		t.Error("parseColumns accepted a statement without definitions")
	}
	if _, err := parseColumns("CREATE TABLE t ()"); err == nil {
		t.Error("parseColumns accepted an empty column list")
	}
}

func TestParseHeaderErrors(t *testing.T) {
	if _, err := parseHeader(make([]byte, headerSize)); err == nil {
		t.Error("parseHeader accepted a zeroed header")
	}
	headerBytes := make([]byte, headerSize)
	copy(headerBytes, fileMagic)
	headerBytes[16] = 0x03 // 768 is not a power of two
	headerBytes[17] = 0x00
	if _, err := parseHeader(headerBytes); err == nil {
		t.Error("parseHeader accepted a non power-of-two page size")
	}
	headerBytes[16] = 0x04
	headerBytes[17] = 0x00
	headerBytes[56] = 0
	headerBytes[57] = 0
	headerBytes[58] = 0
	headerBytes[59] = 2
	if header, err := parseHeader(headerBytes); err != nil || header.Encoding != 2 {
		t.Errorf("parseHeader rejected UTF-16LE: %+v, %v", header, err)
	}
	headerBytes[59] = 4
	if _, err := parseHeader(headerBytes); err == nil {
		t.Error("parseHeader accepted an unknown text encoding")
	}
}
