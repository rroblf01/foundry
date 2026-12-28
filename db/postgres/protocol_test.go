package postgres

import (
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
