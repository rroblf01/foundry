package db

import (
	"math"
	"testing"
	"time"
)

func TestAssignConversions(t *testing.T) {
	var (
		i     int
		i8    int8
		u     uint32
		f     float64
		b     bool
		s     string
		bytes []byte
		value any
		ptr   *int64
		ts    time.Time
	)

	err := Assign(
		[]any{&i, &i8, &u, &f, &b, &s, &bytes, &value, &ptr, &ts},
		[]any{int64(42), int64(7), uint64(9), "1.5", "t", []byte("hola"), "raw", int64(3), int64(11), "2026-12-10 08:44:00+00"},
	)
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if i != 42 || i8 != 7 || u != 9 || f != 1.5 || !b || s != "hola" || string(bytes) != "raw" {
		t.Fatalf("unexpected values: %d %d %d %v %v %q %q", i, i8, u, f, b, s, bytes)
	}
	if value != int64(3) {
		t.Errorf("value = %v", value)
	}
	if ptr == nil || *ptr != 11 {
		t.Errorf("ptr = %v", ptr)
	}
	if ts.Hour() != 8 {
		t.Errorf("time = %v", ts)
	}
}

func TestAssignNullLeavesZero(t *testing.T) {
	i := 5
	s := "keep"
	if err := Assign([]any{&i, &s}, []any{nil, nil}); err != nil {
		t.Fatal(err)
	}
	if i != 0 || s != "" {
		t.Errorf("NULL did not zero the values: %d %q", i, s)
	}
}

func TestAssignOverflow(t *testing.T) {
	var i8 int8
	if err := AssignOne(&i8, int64(1000)); err == nil {
		t.Fatal("expected an overflow error")
	}
	var u uint
	if err := AssignOne(&u, int64(-1)); err == nil {
		t.Fatal("expected a negative value error")
	}
}

func TestAssignFloatToInt(t *testing.T) {
	var i int
	if err := AssignOne(&i, 3.0); err != nil {
		t.Fatalf("AssignOne: %v", err)
	}
	if i != 3 {
		t.Errorf("i = %d", i)
	}
	if err := AssignOne(&i, 3.5); err == nil {
		t.Fatal("expected an error for a fractional value")
	}
}

func TestAssignRequiresPointer(t *testing.T) {
	if err := AssignOne(42, int64(1)); err == nil {
		t.Fatal("expected an error for a non-pointer destination")
	}
	var i *int
	if err := AssignOne(i, int64(1)); err == nil {
		t.Fatal("expected an error for a nil pointer destination")
	}
}

func TestAssignCountMismatch(t *testing.T) {
	if err := Assign([]any{new(int)}, []any{int64(1), int64(2)}); err == nil {
		t.Fatal("expected a column count error")
	}
}

func TestAssignNamedStringType(t *testing.T) {
	type Status string
	var status Status
	if err := AssignOne(&status, "active"); err != nil {
		t.Fatal(err)
	}
	if status != "active" {
		t.Errorf("status = %q", status)
	}
}

func TestAssignLimitedFloatRange(t *testing.T) {
	var f float32
	if err := AssignOne(&f, math.MaxFloat64); err == nil {
		t.Fatal("expected an overflow error for float32")
	}
}

func TestParseTimeFormats(t *testing.T) {
	cases := map[string]int{
		"2026-12-10":                       10,
		"2026-12-10 08:44:00":              10,
		"2026-12-10 08:44:00.123456+00":    10,
		"2026-12-10T08:44:00Z":             10,
		"2026-12-10 08:44:00.123456+05:30": 10,
	}
	for input, day := range cases {
		got, err := ParseTime(input)
		if err != nil {
			t.Errorf("ParseTime(%q): %v", input, err)
			continue
		}
		if got.Day() != day {
			t.Errorf("ParseTime(%q).Day() = %d", input, got.Day())
		}
	}
	if _, err := ParseTime("not a time"); err == nil {
		t.Error("ParseTime accepted garbage")
	}
}
