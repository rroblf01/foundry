package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
)

type cleanUnique struct {
	Model
	Code  string `foundry:"CharField,max_length=10,unique"`
	Room  string `foundry:"CharField,max_length=10"`
	Hour  int    `foundry:"IntegerField"`
	Floor int    `foundry:"IntegerField"`
}

func (*cleanUnique) Validate() error {
	return nil
}

func (cleanUnique) Meta() Meta {
	return Meta{
		TableName:      "clean_unique",
		UniqueTogether: [][]string{{"Room", "Hour"}},
		Constraints:    []Constraint{{Name: "clean_floor", Fields: []string{"Floor"}}},
	}
}

type cleanHook struct {
	Model
	Name string `foundry:"CharField,max_length=10"`
}

func (cleanHook) Validate() error { return errors.New("never valid") }

func TestFullCleanChecksUniqueness(t *testing.T) {
	Register[cleanUnique]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "clean.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE clean_unique (id INTEGER PRIMARY KEY, code TEXT NOT NULL, room TEXT NOT NULL, hour INTEGER NOT NULL, floor INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	stored := &cleanUnique{Code: "a", Room: "r", Hour: 1, Floor: 1}
	if err := Create(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if err := FullClean(ctx, stored); err != nil {
		t.Fatalf("a saved row conflicts with itself: %v", err)
	}
	err = FullClean(ctx, &cleanUnique{Code: "a", Room: "r", Hour: 1, Floor: 1})
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("err = %v", err)
	}
	fields := validation.FieldMessages()
	if len(fields["Code"]) != 1 || len(fields["Floor"]) != 1 || len(validation.Messages()) != 1 {
		t.Fatalf("fields = %v, messages = %v", fields, validation.Messages())
	}
}

func TestFullCleanRunsValidateWithoutContext(t *testing.T) {
	Register[cleanHook]()
	if err := FullClean(context.Background(), &cleanHook{Name: "x"}); !errors.Is(err, errs.ErrValidationFailed) {
		t.Fatalf("err = %v", err)
	}
}
