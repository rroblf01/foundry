package query

import "testing"

func TestNormalizeOnDelete(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"CASCADE":     "CASCADE",
		"PROTECT":     "RESTRICT",
		"RESTRICT":    "RESTRICT",
		"SET_NULL":    "SET NULL",
		"SET NULL":    "SET NULL",
		"set_null":    "SET NULL",
		"SET_DEFAULT": "SET DEFAULT",
		"SET DEFAULT": "SET DEFAULT",
		"DO_NOTHING":  "NO ACTION",
		"NO ACTION":   "NO ACTION",
	}
	for input, want := range cases {
		if got := NormalizeOnDelete(input); got != want {
			t.Errorf("NormalizeOnDelete(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCompileCreateTableNormalizesOnDelete(t *testing.T) {
	statement := &CreateTable{
		Name: "items",
		Columns: []ColumnDef{
			{Name: "category_id", Type: "bigint", References: &Reference{
				Table: "categories", Column: "id", OnDelete: "PROTECT",
			}},
			{Name: "owner_id", Type: "bigint", References: &Reference{
				Table: "users", Column: "id", OnDelete: "SET_NULL",
			}},
		},
	}
	sql, _, err := Compile(postgresDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	want := `CREATE TABLE "items" ("category_id" bigint REFERENCES "categories" ("id") ON DELETE RESTRICT, "owner_id" bigint REFERENCES "users" ("id") ON DELETE SET NULL)`
	if sql != want {
		t.Fatalf("postgres sql =\n%s\nwant\n%s", sql, want)
	}

	mysqlSQL, _, err := Compile(mysqlTestDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	wantMySQL := "CREATE TABLE `items` (`category_id` bigint, `owner_id` bigint, CONSTRAINT `items_category_id_fkey` FOREIGN KEY (`category_id`) REFERENCES `categories` (`id`) ON DELETE RESTRICT, CONSTRAINT `items_owner_id_fkey` FOREIGN KEY (`owner_id`) REFERENCES `users` (`id`) ON DELETE SET NULL)"
	if mysqlSQL != wantMySQL {
		t.Fatalf("mysql sql =\n%s\nwant\n%s", mysqlSQL, wantMySQL)
	}
}
