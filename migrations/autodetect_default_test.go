package migrations

import (
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestSameDefaultNumericTypes(t *testing.T) {
	utc := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	shifted := utc.In(time.FixedZone("UTC+2", 2*60*60))

	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{name: "int and int64 zero", a: int(0), b: int64(0), want: true},
		{name: "int and int64 nonzero", a: int(42), b: int64(42), want: true},
		{name: "uint and int", a: uint(7), b: int(7), want: true},
		{name: "int literal for float default", a: int(1), b: float64(1), want: true},
		{name: "float32 and float64", a: float32(0.1), b: float64(0.1), want: true},
		{name: "different numeric values", a: int64(0), b: int64(1), want: false},
		{name: "numeric and string", a: int(0), b: "0", want: false},
		{name: "nil matches nil", a: nil, b: nil, want: true},
		{name: "nil differs from zero", a: nil, b: int(0), want: false},
		{name: "different bools", a: true, b: false, want: false},
		{name: "equal strings", a: "x", b: "x", want: true},
		{name: "equal instants", a: utc, b: shifted, want: true},
		{name: "different instants", a: utc, b: utc.Add(time.Second), want: false},
		{name: "equal bytes", a: []byte("a"), b: []byte("a"), want: true},
		{name: "different bytes", a: []byte("a"), b: []byte("b"), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameDefault(tc.a, tc.b); got != tc.want {
				t.Fatalf("sameDefault(%#v, %#v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestDetectDefaultTypeNormalizationIsIdempotent(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "Wallet",
		Table:    "wallets",
		AppLabel: "wallet",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "AvailableCents", Column: "available_cents", Type: "BigIntegerField", SQLType: "bigint", HasDefault: true, Default: int64(0)},
		},
	}

	state := NewState()
	if err := state.Apply(Detect([]orm.SchemaModel{model}, state)); err != nil {
		t.Fatal(err)
	}

	// A loaded generated migration decodes `Default: 0` as an untyped int,
	// whereas the ORM schema carries int64(0).
	modelState := state.Models["Wallet"]
	for i := range modelState.Fields {
		if modelState.Fields[i].Name == "AvailableCents" {
			modelState.Fields[i].Default = int(0)
		}
	}
	if operations := Detect([]orm.SchemaModel{model}, state); len(operations) != 0 {
		t.Fatalf("expected no changes after replaying generated default, got %v", operations)
	}

	// A real change to the default must still be detected.
	model.Fields[1].Default = int64(1)
	operations := Detect([]orm.SchemaModel{model}, state)
	if len(operations) != 1 {
		t.Fatalf("expected one operation for changed default, got %v", operations)
	}
	if _, ok := operations[0].(AlterField); !ok {
		t.Fatalf("expected AlterField, got %T", operations[0])
	}
}

func TestDetectFloatDefaultIntegerLiteralIsIdempotent(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "Metric",
		Table:    "metrics",
		AppLabel: "metric",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Weight", Column: "weight", Type: "FloatField", SQLType: "double precision", HasDefault: true, Default: float64(1)},
		},
	}
	state := NewState()
	if err := state.Apply(Detect([]orm.SchemaModel{model}, state)); err != nil {
		t.Fatal(err)
	}
	for i := range state.Models["Metric"].Fields {
		if state.Models["Metric"].Fields[i].Name == "Weight" {
			state.Models["Metric"].Fields[i].Default = int(1)
		}
	}
	if operations := Detect([]orm.SchemaModel{model}, state); len(operations) != 0 {
		t.Fatalf("expected no changes after replaying generated default, got %v", operations)
	}
}
