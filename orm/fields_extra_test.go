package orm

import (
	"testing"
	"time"
)

type extraFieldModel struct {
	Model
	Wait time.Duration `foundry:"DurationField"`
	IP   string        `foundry:"GenericIPAddressField"`
}

func (extraFieldModel) Meta() Meta { return Meta{TableName: "extra_field_models"} }

type badDurationModel struct {
	Model
	Wait string `foundry:"DurationField"`
}

func (badDurationModel) Meta() Meta { return Meta{TableName: "bad_duration_models"} }

func TestDurationAndIPSchema(t *testing.T) {
	Register[extraFieldModel]()
	schema, err := SchemaFor[extraFieldModel]()
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]SchemaField)
	for _, field := range schema.Fields {
		byName[field.Name] = field
	}
	if byName["Wait"].SQLType != "bigint" || byName["IP"].SQLType != "varchar(39)" {
		t.Fatalf("schema = %+v", byName)
	}
	if err := TryRegister[badDurationModel](); err == nil {
		t.Fatal("DurationField accepted a string field")
	}
}
