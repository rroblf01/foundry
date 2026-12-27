package query

import (
	"strings"
	"testing"
)

func TestMySQLCompilerTranslations(t *testing.T) {
	like, _, err := Compile(mysqlTestDialect{}, &Select{
		Columns: []SelectColumn{{Expr: Column{Name: "name"}}},
		From:    Table{Name: "users"},
		Where:   Like{Expr: Column{Name: "name"}, Pattern: Value{V: "%x%"}, Escape: "\\"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(like, `ESCAPE '\\'`) {
		t.Errorf("mysql LIKE escape sql = %s", like)
	}

	jsonSQL, _, err := Compile(mysqlTestDialect{}, &Select{
		Columns: []SelectColumn{{Expr: JSONExtract{Expr: Column{Name: "data"}, Path: []string{"key"}}}},
		From:    Table{Name: "items"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonSQL, "JSON_UNQUOTE(JSON_EXTRACT(`data`, ?))") {
		t.Errorf("mysql JSONExtract sql = %s", jsonSQL)
	}

	dateSQL, _, err := Compile(mysqlTestDialect{}, &Select{
		Columns: []SelectColumn{{Expr: DateAdd{Expr: Column{Name: "created"}, Amount: 1, Unit: "day"}}},
		From:    Table{Name: "items"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dateSQL, "DATE_ADD(`created`, INTERVAL 1 DAY)") {
		t.Errorf("mysql DateAdd sql = %s", dateSQL)
	}

	truncSQL, _, err := Compile(mysqlTestDialect{}, &Select{
		Columns: []SelectColumn{{Expr: Trunc{Expr: Column{Name: "created"}, Part: "month"}}},
		From:    Table{Name: "items"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(truncSQL, "CAST(DATE_FORMAT(`created`, ?) AS DATETIME)") {
		t.Errorf("mysql Trunc sql = %s", truncSQL)
	}

	addColumn, _, err := Compile(mysqlTestDialect{}, &AddColumn{
		Table: "items",
		Column: ColumnDef{
			Name: "owner_id", Type: "BIGINT", NotNull: true,
			References: &Reference{Table: "users", Column: "id", OnDelete: "CASCADE"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "ALTER TABLE `items` ADD COLUMN `owner_id` BIGINT NOT NULL, ADD CONSTRAINT `items_owner_id_fkey` FOREIGN KEY (`owner_id`) REFERENCES `users` (`id`) ON DELETE CASCADE"
	if addColumn != want {
		t.Errorf("mysql AddColumn sql =\n%s\nwant\n%s", addColumn, want)
	}
}

func TestOrderByNullsEmulation(t *testing.T) {
	statement := &Select{
		Columns: []SelectColumn{{Expr: Column{Name: "age"}}},
		From:    Table{Name: "users"},
		OrderBy: []Order{{Expr: Column{Name: "age"}, NullsFirst: true}},
	}
	pg, _, err := Compile(postgresDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pg, `ORDER BY "age" ASC NULLS FIRST`) {
		t.Errorf("postgres nulls first sql = %s", pg)
	}
	mysqlSQL, _, err := Compile(mysqlTestDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mysqlSQL, "ORDER BY (`age` IS NULL) DESC, `age` ASC") {
		t.Errorf("mysql nulls first sql = %s", mysqlSQL)
	}
}
