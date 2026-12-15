package db

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
)

type scanStringer struct{ value string }

func (s scanStringer) String() string { return s.value }

type scanScanner struct {
	called bool
	value  any
}

func (s *scanScanner) SetDatabaseValue(src any) error {
	s.called = true
	s.value = src
	return nil
}

type scanScannerFail struct{}

func (*scanScannerFail) SetDatabaseValue(any) error { return errors.New("scan failed") }

func TestAssignPointersInterfacesAndScanners(t *testing.T) {
	var ptr *int
	if err := AssignOne(&ptr, int64(9)); err != nil || ptr == nil || *ptr != 9 {
		t.Fatalf("pointer allocation = %v, %v", ptr, err)
	}
	ptr2 := &ptr
	if err := AssignOne(ptr2, int64(11)); err != nil || **ptr2 != 11 {
		t.Fatalf("pointer to pointer = %v, %v", **ptr2, err)
	}
	var empty any
	if err := AssignOne(&empty, int64(5)); err != nil || empty != int64(5) {
		t.Fatalf("empty interface = %v, %v", empty, err)
	}
	var stringer fmt.Stringer
	if err := AssignOne(&stringer, scanStringer{"ok"}); err != nil || stringer.String() != "ok" {
		t.Fatalf("non-empty interface = %v, %v", stringer, err)
	}
	if err := AssignOne(&stringer, "plain"); err == nil {
		t.Fatal("incompatible interface assignment succeeded")
	}
	var scanner scanScanner
	if err := AssignOne(&scanner, "raw"); err != nil || !scanner.called || scanner.value != "raw" {
		t.Fatalf("scanner = %+v, %v", scanner, err)
	}
	var failing scanScannerFail
	if err := AssignOne(&failing, "raw"); err == nil || err.Error() != "scan failed" {
		t.Fatalf("failing scanner error = %v", err)
	}
	var nilScanner *scanScanner
	if err := AssignOne(&nilScanner, "raw"); err != nil || nilScanner == nil || !nilScanner.called {
		t.Fatalf("nil scanner allocation = %+v, %v", nilScanner, err)
	}
	var sliceStruct struct{ Value int }
	if err := AssignOne(&sliceStruct, struct{ Value int }{Value: 3}); err != nil || sliceStruct.Value != 3 {
		t.Fatalf("struct assign = %+v, %v", sliceStruct, err)
	}
}

func TestAssignStringBoolAndTimeForms(t *testing.T) {
	var s string
	for _, test := range []struct {
		src  any
		want string
	}{
		{"text", "text"},
		{[]byte("bytes"), "bytes"},
		{true, "true"},
		{false, "false"},
		{int64(4), "4"},
		{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02T03:04:05Z"},
	} {
		if err := AssignOne(&s, test.src); err != nil || s != test.want {
			t.Errorf("string from %T = %q, %v (want %q)", test.src, s, err, test.want)
		}
	}

	for _, test := range []struct {
		src  any
		want bool
	}{
		{true, true}, {false, false},
		{"t", true}, {"true", true}, {"TRUE", true}, {"1", true}, {"yes", true}, {"on", true},
		{"f", false}, {"false", false}, {"FALSE", false}, {"0", false}, {"no", false}, {"off", false},
		{[]byte("yes"), true}, {int64(1), true}, {int64(0), false},
		{int(2), true}, {int8(0), false}, {int16(1), true}, {int32(0), false},
		{uint(1), true}, {uint8(0), false}, {uint16(1), true}, {uint32(0), false}, {uint64(1), true},
	} {
		var b bool
		if err := AssignOne(&b, test.src); err != nil || b != test.want {
			t.Errorf("bool from %T(%v) = %v, %v (want %v)", test.src, test.src, b, err, test.want)
		}
	}
	var b bool
	if err := AssignOne(&b, "maybe"); err == nil {
		t.Fatal("invalid bool string accepted")
	}

	var ts time.Time
	if err := AssignOne(&ts, time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)); err != nil || ts.Year() != 2026 {
		t.Fatalf("time.Time source = %v, %v", ts, err)
	}
	if err := AssignOne(&ts, []byte("2026-05-06 07:08:09")); err != nil || ts.Hour() != 7 {
		t.Fatalf("time bytes = %v, %v", ts, err)
	}
	if err := AssignOne(&ts, "not a time"); err == nil {
		t.Fatal("invalid time accepted")
	}
	var timePtr *time.Time
	if err := AssignOne(&timePtr, "2026-05-06"); err != nil || timePtr == nil || timePtr.Day() != 6 {
		t.Fatalf("time pointer = %v, %v", timePtr, err)
	}
}

func TestAssignNumericConversions(t *testing.T) {
	var i int64
	for _, test := range []struct {
		src  any
		want int64
	}{
		{int64(1), 1}, {int(2), 2}, {int8(3), 3}, {int16(4), 4}, {int32(5), 5},
		{uint(6), 6}, {uint8(7), 7}, {uint16(8), 8}, {uint32(9), 9}, {uint64(10), 10},
		{float32(11), 11}, {float64(12), 12}, {true, 1}, {false, 0},
		{"13", 13}, {[]byte("14"), 14},
	} {
		if err := AssignOne(&i, test.src); err != nil || i != test.want {
			t.Errorf("int64 from %T(%v) = %d, %v (want %d)", test.src, test.src, i, err, test.want)
		}
	}
	for _, bad := range []any{uint64(math.MaxUint64), uint64(math.MaxInt64) + 1, float64(math.NaN()), float64(math.Inf(1)), float64(1e20), float32(1e20), "bad", make(chan int)} {
		if err := AssignOne(&i, bad); err == nil {
			t.Errorf("int64 accepted %T(%v)", bad, bad)
		}
	}
	if err := AssignOne(&i, uint64(math.MaxInt64)); err != nil || i != math.MaxInt64 {
		t.Fatalf("max int64 = %d, %v", i, err)
	}
	var small int8
	if err := AssignOne(&small, int64(127)); err != nil || small != 127 {
		t.Fatalf("int8 = %d, %v", small, err)
	}
	if err := AssignOne(&small, int64(128)); err == nil {
		t.Fatal("int8 overflow accepted")
	}

	var u uint64
	for _, test := range []struct {
		src  any
		want uint64
	}{
		{uint64(1), 1}, {uint(2), 2}, {uint8(3), 3}, {uint16(4), 4}, {uint32(5), 5},
		{int64(6), 6}, {int(7), 7}, {int8(8), 8}, {int16(9), 9}, {int32(10), 10},
		{float64(11), 11}, {float32(12), 12}, {"13", 13}, {[]byte("14"), 14},
	} {
		if err := AssignOne(&u, test.src); err != nil || u != test.want {
			t.Errorf("uint64 from %T(%v) = %d, %v (want %d)", test.src, test.src, u, err, test.want)
		}
	}
	for _, bad := range []any{int64(-1), int(-1), int8(-1), int16(-1), int32(-1), float64(-1), float32(-1), float64(1.5), float64(math.NaN()), float64(math.Inf(1)), float64(1e20), "bad", make(chan int)} {
		if err := AssignOne(&u, bad); err == nil {
			t.Errorf("uint64 accepted %T(%v)", bad, bad)
		}
	}
	var smallU uint8
	if err := AssignOne(&smallU, int64(255)); err != nil || smallU != 255 {
		t.Fatalf("uint8 = %d, %v", smallU, err)
	}
	if err := AssignOne(&smallU, int64(256)); err == nil {
		t.Fatal("uint8 overflow accepted")
	}

	var f float64
	for _, test := range []struct {
		src  any
		want float64
	}{
		{float64(1.5), 1.5}, {float32(2.5), 2.5}, {int64(3), 3}, {int(4), 4},
		{int8(5), 5}, {int16(6), 6}, {int32(7), 7}, {uint(8), 8}, {uint8(9), 9},
		{uint16(10), 10}, {uint32(11), 11}, {uint64(12), 12}, {"13.5", 13.5}, {[]byte("14.5"), 14.5},
	} {
		if err := AssignOne(&f, test.src); err != nil || f != test.want {
			t.Errorf("float64 from %T(%v) = %v, %v (want %v)", test.src, test.src, f, err, test.want)
		}
	}
	if err := AssignOne(&f, "bad"); err == nil {
		t.Fatal("invalid float accepted")
	}

	bytes := []byte("old")
	if err := AssignOne(&bytes, []byte("new")); err != nil || string(bytes) != "new" {
		t.Fatalf("bytes from []byte = %q, %v", bytes, err)
	}
	if err := AssignOne(&bytes, "text"); err != nil || string(bytes) != "text" {
		t.Fatalf("bytes from string = %q, %v", bytes, err)
	}
	var ints []int
	if err := AssignOne(&ints, []any{int64(1), int64(2)}); err != nil || len(ints) != 2 || ints[1] != 2 {
		t.Fatalf("slice conversion = %v, %v", ints, err)
	}
	var badInts []int
	if err := AssignOne(&badInts, []any{"bad"}); err == nil {
		t.Fatal("invalid slice element accepted")
	}
}

func TestParseTimeEmptyAndError(t *testing.T) {
	if parsed, err := ParseTime(""); err != nil || !parsed.IsZero() {
		t.Fatalf("empty ParseTime = %v, %v", parsed, err)
	}
	if _, err := ParseTime("not a time"); err == nil || !strings.Contains(err.Error(), "cannot parse time") {
		t.Fatalf("ParseTime error = %v", err)
	}
}

func TestDBErrorFormattingAndIs(t *testing.T) {
	err := &Error{Code: "23505", Message: "duplicate", Detail: "key exists", Constraint: "unique_name"}
	text := err.Error()
	for _, want := range []string{"foundry: database error", "(23505)", "duplicate", "detail: key exists", "constraint: unique_name"} {
		if !strings.Contains(text, want) {
			t.Errorf("Error() = %q missing %q", text, want)
		}
	}
	if !err.Is(errs.ErrIntegrity) {
		t.Fatal("23505 should map to ErrIntegrity")
	}
	if (&Error{Code: "42000"}).Is(errs.ErrIntegrity) {
		t.Fatal("42000 should not map to ErrIntegrity")
	}
	if errors.Is(err, errs.ErrIntegrity) == false {
		t.Fatal("errors.Is integration failed")
	}
	empty := (&Error{}).Error()
	if empty != "foundry: database error" {
		t.Fatalf("empty Error() = %q", empty)
	}
}
