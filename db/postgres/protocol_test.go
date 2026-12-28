package postgres

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
)

func rowDescription(fields ...field) []byte {
	var body bytes.Buffer
	binary.Write(&body, binary.BigEndian, int16(len(fields)))
	for _, f := range fields {
		body.WriteString(f.name)
		body.WriteByte(0)
		binary.Write(&body, binary.BigEndian, f.tableOID)
		binary.Write(&body, binary.BigEndian, f.attr)
		binary.Write(&body, binary.BigEndian, f.typeOID)
		binary.Write(&body, binary.BigEndian, f.typeSize)
		binary.Write(&body, binary.BigEndian, f.typeMod)
		binary.Write(&body, binary.BigEndian, f.format)
	}
	return body.Bytes()
}

func TestParseRowDescription(t *testing.T) {
	body := rowDescription(
		field{name: "id", typeOID: oidInt8, typeSize: 8, typeMod: -1},
		field{name: "title", typeOID: oidText, typeSize: -1, typeMod: -1},
	)
	fields, err := parseRowDescription(body)
	if err != nil {
		t.Fatalf("parseRowDescription: %v", err)
	}
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(fields))
	}
	if fields[0].name != "id" || fields[1].name != "title" {
		t.Errorf("names = %q, %q", fields[0].name, fields[1].name)
	}
	if got := columnNames(fields); len(got) != 2 || got[0] != "id" {
		t.Errorf("columnNames = %v", got)
	}
}

func TestParseDataRowAndDecode(t *testing.T) {
	var body bytes.Buffer
	binary.Write(&body, binary.BigEndian, int16(3))
	binary.Write(&body, binary.BigEndian, int32(2))
	body.WriteString("42")
	binary.Write(&body, binary.BigEndian, int32(-1))
	binary.Write(&body, binary.BigEndian, int32(4))
	body.WriteString("hola")

	raw, err := parseDataRow(body.Bytes())
	if err != nil {
		t.Fatalf("parseDataRow: %v", err)
	}
	if len(raw) != 3 || raw[1] != nil || string(raw[2]) != "hola" {
		t.Fatalf("raw = %v", raw)
	}

	fields := []field{{name: "n", typeOID: oidInt4}, {name: "empty", typeOID: oidText}, {name: "text", typeOID: oidText}}
	values, err := decodeRow(fields, raw)
	if err != nil {
		t.Fatalf("decodeRow: %v", err)
	}
	if values[0] != int64(42) {
		t.Errorf("int = %v (%T), want int64(42)", values[0], values[0])
	}
	if values[1] != nil {
		t.Errorf("null = %v, want nil", values[1])
	}
	if values[2] != "hola" {
		t.Errorf("text = %v", values[2])
	}
}

func TestDecodeTextTypes(t *testing.T) {
	ts, err := decodeText(oidTimestamptz, []byte("2026-12-10 08:44:00.123456+01"))
	if err != nil {
		t.Fatalf("timestamptz: %v", err)
	}
	if _, ok := ts.(time.Time); !ok {
		t.Errorf("timestamptz decoded as %T", ts)
	}
	date, err := decodeText(oidDate, []byte("2026-12-10"))
	if err != nil || date.(time.Time).Day() != 10 {
		t.Errorf("date = %v, err %v", date, err)
	}
	if got, err := decodeText(oidBool, []byte("t")); err != nil || got != true {
		t.Errorf("bool = %v, err %v", got, err)
	}
	if got, err := decodeText(oidFloat8, []byte("1.5")); err != nil || got != 1.5 {
		t.Errorf("float = %v, err %v", got, err)
	}
	if got, err := decodeText(oidNumeric, []byte("10.25")); err != nil || got != "10.25" {
		t.Errorf("numeric = %v, err %v", got, err)
	}
	raw, err := decodeText(oidBytea, []byte(`\xdeadbeef`))
	if err != nil || !bytes.Equal(raw.([]byte), []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Errorf("bytea = %v, err %v", raw, err)
	}
}

func TestParseErrorResponse(t *testing.T) {
	var body bytes.Buffer
	for _, pair := range [][2]string{
		{"S", "ERROR"},
		{"C", "23505"},
		{"M", "duplicate key value violates unique constraint"},
		{"D", "Key (email)=(a@b.c) already exists."},
		{"n", "users_email_key"},
	} {
		body.WriteString(pair[0])
		body.WriteString(pair[1])
		body.WriteByte(0)
	}
	body.WriteByte(0)

	e := parseErrorResponse(body.Bytes())
	if e.Code != "23505" || e.Constraint != "users_email_key" {
		t.Fatalf("error = %+v", e)
	}
	if !errors.Is(e, errs.ErrIntegrity) {
		t.Error("integrity error not matched by errors.Is")
	}
	if errors.Is(e, errs.ErrDoesNotExist) {
		t.Error("integrity error matched an unrelated sentinel")
	}
}

func TestParseCommandTag(t *testing.T) {
	cases := map[string]int64{
		"INSERT 0 5":   5,
		"UPDATE 3":     3,
		"DELETE 2":     2,
		"SELECT 10":    10,
		"CREATE TABLE": 0,
		"":             0,
	}
	for tag, want := range cases {
		if got := parseCommandTag(tag); got != want {
			t.Errorf("parseCommandTag(%q) = %d, want %d", tag, got, want)
		}
	}
}

func TestEncodeText(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{"hola", "hola"},
		{true, "t"},
		{false, "f"},
		{42, "42"},
		{int64(42), "42"},
		{uint64(42), "42"},
		{math.Pi, "3.141592653589793"},
		{time.Date(2026, 12, 10, 8, 44, 0, 0, time.UTC), "2026-12-10 08:44:00Z"},
	}
	for _, tt := range cases {
		got, err := encodeText(tt.in)
		if err != nil {
			t.Errorf("encodeText(%v): %v", tt.in, err)
			continue
		}
		if string(got) != tt.want {
			t.Errorf("encodeText(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if _, err := encodeText(struct{}{}); err == nil {
		t.Error("encodeText accepted a struct")
	}
}

func TestDecodeDataRowMatchesDecodeRow(t *testing.T) {
	var body bytes.Buffer
	binary.Write(&body, binary.BigEndian, int16(3))
	binary.Write(&body, binary.BigEndian, int32(2))
	body.WriteString("42")
	binary.Write(&body, binary.BigEndian, int32(-1))
	binary.Write(&body, binary.BigEndian, int32(4))
	body.WriteString("hola")
	fields := []field{{name: "n", typeOID: oidInt4}, {name: "empty", typeOID: oidText}, {name: "text", typeOID: oidText}}
	raw, err := parseDataRow(body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodeRow(fields, raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeDataRow(fields, body.Bytes(), nil, nil)
	if err != nil {
		t.Fatalf("decodeDataRow: %v", err)
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("decodeDataRow = %#v, want %#v", got, want)
	}
	if _, err := decodeDataRow(fields[:1], body.Bytes(), nil, nil); err == nil {
		t.Fatal("decodeDataRow accepted a row with the wrong column count")
	}
}

func TestRowsRemainingRowsAndScanValues(t *testing.T) {
	r := &rows{data: [][]any{{int64(1), "uno"}, {int64(2), "dos"}}}
	if got := r.RemainingRows(); got != 2 {
		t.Fatalf("RemainingRows = %d, want 2", got)
	}
	if _, ok := r.ScanValues(); ok {
		t.Fatal("ScanValues succeeded before Next")
	}
	if !r.Next() {
		t.Fatal("Next returned false on first row")
	}
	values, ok := r.ScanValues()
	if !ok || len(values) != 2 || values[0] != int64(1) || values[1] != "uno" {
		t.Fatalf("ScanValues = %#v, ok=%v", values, ok)
	}
	if got := r.RemainingRows(); got != 1 {
		t.Fatalf("RemainingRows after first Next = %d, want 1", got)
	}
	_ = r.Close()
	if _, ok := r.ScanValues(); ok {
		t.Fatal("ScanValues succeeded after Close")
	}
}

func postgresFrame(messageType byte, body []byte) []byte {
	frame := make([]byte, 5+len(body))
	frame[0] = messageType
	binary.BigEndian.PutUint32(frame[1:5], uint32(4+len(body)))
	copy(frame[5:], body)
	return frame
}

func TestReadMessageReusesBoundedBuffer(t *testing.T) {
	first := bytes.Repeat([]byte("a"), 128)
	second := bytes.Repeat([]byte("b"), 256)
	stream := append(postgresFrame(msgDataRow, first), postgresFrame(msgDataRow, second)...)
	c := &conn{br: bufio.NewReader(bytes.NewReader(stream))}
	type1, body1, err := c.readMessage()
	if err != nil || type1 != msgDataRow || !bytes.Equal(body1, first) {
		t.Fatalf("first readMessage = %q %d %v", type1, len(body1), err)
	}
	type2, body2, err := c.readMessage()
	if err != nil || type2 != msgDataRow || !bytes.Equal(body2, second) {
		t.Fatalf("second readMessage = %q %d %v", type2, len(body2), err)
	}
	if cap(c.readBuf) > maxRetainedReadBuffer {
		t.Fatalf("read buffer capacity = %d, want <= %d", cap(c.readBuf), maxRetainedReadBuffer)
	}
}

func TestReadMessageDoesNotRetainHugeBody(t *testing.T) {
	large := bytes.Repeat([]byte("x"), maxRetainedReadBuffer+1)
	stream := postgresFrame(msgDataRow, large)
	c := &conn{br: bufio.NewReader(bytes.NewReader(stream))}
	_, body, err := c.readMessage()
	if err != nil || !bytes.Equal(body, large) {
		t.Fatalf("readMessage large body: len=%d err=%v", len(body), err)
	}
	if cap(c.readBuf) != 0 {
		t.Fatalf("huge frame retained read buffer with capacity %d", cap(c.readBuf))
	}
}

func TestCustomTypeDecoderDoesNotAliasReadBuffer(t *testing.T) {
	decoders := map[string]TypeDecoder{
		"custom_alias": func(raw []byte) (any, error) {
			return raw, nil
		},
	}
	buffer := []byte("first")
	value, err := decodeTextAs(0, typeInfo{name: "custom_alias"}, buffer, nil, decoders)
	if err != nil {
		t.Fatal(err)
	}
	copy(buffer, "other")
	if got := string(value.([]byte)); got != "first" {
		t.Fatalf("decoded value aliased reused input buffer: %q", got)
	}
}

func TestTypeCatalogIsSharedAcrossConnections(t *testing.T) {
	shared := &typeCatalog{}
	loaded := &conn{typeInfo: map[uint32]typeInfo{}}
	types := map[uint32]typeInfo{oidInt8: {name: "int8"}}
	if got := shared.setOrGet(types); len(got) != 1 {
		t.Fatalf("catalog = %v", got)
	}
	if err := loaded.loadTypeCatalog(shared); err != nil {
		t.Fatal(err)
	}
	if loaded.typeInfo[oidInt8].name != "int8" {
		t.Fatalf("connection catalog = %v", loaded.typeInfo)
	}
	// A second catalog population must keep the first published map.
	other := map[uint32]typeInfo{oidText: {name: "text"}}
	if got := shared.setOrGet(other); got[oidInt8].name != "int8" || len(got) != 1 {
		t.Fatalf("catalog replaced shared map: %v", got)
	}
}

func TestDecodeBinaryScalars(t *testing.T) {
	u64 := func(v uint64) []byte {
		out := make([]byte, 8)
		binary.BigEndian.PutUint64(out, v)
		return out
	}
	u32 := func(v uint32) []byte {
		out := make([]byte, 4)
		binary.BigEndian.PutUint32(out, v)
		return out
	}
	u16 := func(v uint16) []byte {
		out := make([]byte, 2)
		binary.BigEndian.PutUint16(out, v)
		return out
	}
	if got, err := decodeBinary(oidBool, []byte{1}); err != nil || got != true {
		t.Fatalf("bool = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidInt2, u16(uint16(65535))); err != nil || got != int64(-1) {
		t.Fatalf("int2 = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidInt4, u32(uint32(0xffffffff))); err != nil || got != int64(-1) {
		t.Fatalf("int4 = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidInt8, u64(uint64(0xffffffffffffffff))); err != nil || got != int64(-1) {
		t.Fatalf("int8 = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidOID, u32(42)); err != nil || got != int64(42) {
		t.Fatalf("oid = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidFloat4, u32(math.Float32bits(1.5))); err != nil || got != float64(1.5) {
		t.Fatalf("float4 = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidFloat8, u64(math.Float64bits(-2.25))); err != nil || got != -2.25 {
		t.Fatalf("float8 = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidUUID, []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}); err != nil || got != "00010203-0405-0607-0809-0a0b0c0d0e0f" {
		t.Fatalf("uuid = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidDate, u32(0)); err != nil || !got.(time.Time).Equal(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidTimestamp, u64(1_000_000)); err != nil || !got.(time.Time).Equal(time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC)) {
		t.Fatalf("timestamp = %#v, %v", got, err)
	}
	if got, err := decodeBinary(oidTimestamptz, u64(uint64(0x7fffffffffffffff))); err != nil || got != "infinity" {
		t.Fatalf("timestamp infinity = %#v, %v", got, err)
	}
	rawBytea := []byte{1, 2, 3}
	got, err := decodeBinary(oidBytea, rawBytea)
	if err != nil {
		t.Fatal(err)
	}
	rawBytea[0] = 9
	if bytes.Equal(got.([]byte), rawBytea) {
		t.Fatal("binary bytea aliased the read buffer")
	}
	if _, err := decodeBinary(oidNumeric, []byte{0}); err == nil {
		t.Fatal("unsupported binary type was accepted")
	}
}

func TestResultFormatsSkipsCustomDecoders(t *testing.T) {
	c := &conn{
		typeInfo: map[uint32]typeInfo{
			oidInt8:    {name: "int8"},
			oidText:    {name: "text"},
			oidNumeric: {name: "numeric"},
			99999:      {name: "custom"},
		},
		typeDecoders: map[string]TypeDecoder{
			"int8": func(raw []byte) (any, error) { return string(raw), nil },
		},
	}
	formats := c.resultFormats([]field{
		{typeOID: oidInt8},
		{typeOID: oidText},
		{typeOID: oidNumeric},
		{typeOID: 99999},
	})
	if len(formats) != 4 || formats[0] != 0 || formats[1] != 1 || formats[2] != 0 || formats[3] != 0 {
		t.Fatalf("formats = %v", formats)
	}
	if got := c.resultFormats([]field{{typeOID: oidNumeric}, {typeOID: 99999}}); got != nil {
		t.Fatalf("all-text formats = %v, want nil", got)
	}
}
