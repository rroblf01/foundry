package fixtures

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type rawRow struct {
	orm.Model
	Active  bool      `foundry:"BooleanField,default=true"`
	Stock   int       `foundry:"IntegerField,default=5"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
}

func TestLoadStoresValuesAsWritten(t *testing.T) {
	orm.Register[rawRow]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "raw.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE fixtures_raw_row (id INTEGER PRIMARY KEY, active INTEGER NOT NULL, stock INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	ops, err := orm.OpsFor[rawRow]()
	if err != nil {
		t.Fatal(err)
	}
	name := ops.AppLabel + "." + ops.Name
	data := `[{"model":"` + name + `","pk":1,"fields":{"Active":false,"Stock":0,"Created":"2001-02-03T04:05:06Z"}},
		{"model":"` + name + `","pk":2,"fields":{}}]`
	for range 2 { // inserting, then updating
		if err := Load(ctx, []byte(data)); err != nil {
			t.Fatal(err)
		}
		rows, err := orm.Objects[rawRow]().OrderBy("ID").All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if rows[0].Active || rows[0].Stock != 0 || rows[0].Created.Year() != 2001 {
			t.Fatalf("written values changed: %+v", rows[0])
		}
		if !rows[1].Active || rows[1].Stock != 5 || rows[1].Created.IsZero() {
			t.Fatalf("omitted values not defaulted: %+v", rows[1])
		}
	}
}
