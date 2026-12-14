package orm

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/db/sqlite"
)

type extraFieldModel struct {
	Model
	Wait time.Duration `foundry:"DurationField"`
	IP   string        `foundry:"GenericIPAddressField"`
	Path string        `foundry:"FilePathField"`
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
	if byName["Wait"].SQLType != "bigint" || byName["IP"].SQLType != "varchar(39)" ||
		byName["Path"].SQLType != "varchar(255)" {
		t.Fatalf("schema = %+v", byName)
	}
	if err := TryRegister[badDurationModel](); err == nil {
		t.Fatal("DurationField accepted a string field")
	}
}

type metadataModel struct {
	Model
	Status  string    `foundry:"CharField,max_length=20,choices=draft:Draft|published:Published,verbose_name=State,help_text=Choose a state"`
	Hidden  string    `foundry:"CharField,max_length=10,editable=false"`
	Slug    string    `foundry:"CharField,max_length=20,unique_for_date=Created"`
	Created time.Time `foundry:"DateTimeField"`
	Name    string    `foundry:"CharField,max_length=20"`
}

func (metadataModel) Meta() Meta {
	return Meta{
		TableName: "metadata_models",
		Constraints: []Constraint{
			{Name: "name_check", Check: "name <> ''"},
			{Name: "name_created_unique", Fields: []string{"Name", "Created"}},
		},
		GetLatestBy:        "Created",
		Permissions:        []Permission{{Codename: "export", Name: "Can export"}},
		DefaultPermissions: []string{"add", "view"},
		Managed:            boolPtr(false),
		DbTablespace:       "fast",
		Validators: map[string][]Validator{
			"Name": {func(value any) error {
				if value == "bad" {
					return fmt.Errorf("bad name")
				}
				return nil
			}},
		},
	}
}

func TestFieldMetadataAndValidation(t *testing.T) {
	Register[metadataModel]()
	schema, err := SchemaFor[metadataModel]()
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]SchemaField)
	for _, field := range schema.Fields {
		byName[field.Name] = field
	}
	status := byName["Status"]
	if len(status.Choices) != 2 || status.Choices[1].Label != "Published" ||
		status.VerboseName != "State" || status.HelpText == "" || !status.Editable {
		t.Fatalf("status = %+v", status)
	}
	if byName["Hidden"].Editable {
		t.Fatal("editable=false was ignored")
	}
	if byName["Slug"].UniqueForDate != "Created" {
		t.Fatalf("unique_for_date = %q", byName["Slug"].UniqueForDate)
	}
	if len(schema.Constraints) != 2 || schema.Constraints[0].Check == "" ||
		len(schema.Constraints[1].Fields) != 2 || schema.Constraints[1].Fields[0] != "name" {
		t.Fatalf("constraints = %+v", schema.Constraints)
	}
	if schema.GetLatestBy != "Created" || len(schema.Permissions) != 1 ||
		!schema.DefaultPermissionsSet || len(schema.DefaultPermissions) != 2 ||
		!schema.Unmanaged || schema.DbTablespace != "fast" {
		t.Fatalf("options = %+v", schema)
	}

	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE metadata_models (
		id INTEGER PRIMARY KEY,
		status TEXT NOT NULL,
		hidden TEXT NOT NULL,
		slug TEXT NOT NULL,
		created TEXT NOT NULL,
		name TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	first := &metadataModel{Status: "draft", Slug: "same", Created: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Name: "ok"}
	if err := Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	duplicate := &metadataModel{Status: "draft", Slug: "same", Created: time.Date(2026, 1, 2, 18, 0, 0, 0, time.UTC), Name: "ok"}
	if err := Validate(ctx, duplicate); err == nil {
		t.Fatal("unique_for_date duplicate accepted")
	}
	otherDay := &metadataModel{Status: "draft", Slug: "same", Created: time.Date(2026, 1, 3, 10, 0, 0, 0, time.UTC), Name: "ok"}
	if err := Validate(ctx, otherDay); err != nil {
		t.Fatalf("different date rejected: %v", err)
	}
	badName := &metadataModel{Status: "draft", Slug: "other", Created: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Name: "bad"}
	if err := Validate(ctx, badName); err == nil {
		t.Fatal("custom validator accepted bad name")
	}
	later := &metadataModel{Status: "published", Slug: "later", Created: time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC), Name: "later"}
	if err := Create(ctx, later); err != nil {
		t.Fatal(err)
	}
	latest, err := Objects[metadataModel]().Latest(ctx)
	if err != nil || latest.Name != "later" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	earliest, err := Objects[metadataModel]().Earliest(ctx)
	if err != nil || earliest.Name != "ok" {
		t.Fatalf("earliest = %+v, %v", earliest, err)
	}
}

func boolPtr(value bool) *bool { return &value }
