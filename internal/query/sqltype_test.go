package query

import "testing"

func TestNormalizeRelationType(t *testing.T) {
	cases := map[string]string{
		"serial":      "integer",
		"bigserial":   "bigint",
		"smallserial": "smallint",
		"BIGSERIAL":   "bigint",
		"bigint":      "bigint",
		"varchar(20)": "varchar(20)",
	}
	for input, want := range cases {
		if got := NormalizeRelationType(input); got != want {
			t.Errorf("NormalizeRelationType(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCompileCreateTableNormalizesRelationTypes(t *testing.T) {
	statement := &CreateTable{
		Name: "children",
		Columns: []ColumnDef{
			{Name: "id", Type: "bigserial", PrimaryKey: true},
			{Name: "parent_id", Type: "bigserial", References: &Reference{
				Table: "parents", Column: "id", OnDelete: "CASCADE",
			}},
			{Name: "nullable_parent_id", Type: "serial", References: &Reference{
				Table: "parents", Column: "id",
			}},
		},
	}
	sql, _, err := Compile(postgresDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	want := `CREATE TABLE "children" ("id" bigserial PRIMARY KEY, "parent_id" bigint REFERENCES "parents" ("id") ON DELETE CASCADE, "nullable_parent_id" integer REFERENCES "parents" ("id"))`
	if sql != want {
		t.Fatalf("postgres sql =\n%s\nwant\n%s", sql, want)
	}

	mysqlSQL, _, err := Compile(mysqlTestDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	wantMySQL := "CREATE TABLE `children` (`id` bigserial PRIMARY KEY, `parent_id` bigint, `nullable_parent_id` integer, CONSTRAINT `children_parent_id_fkey` FOREIGN KEY (`parent_id`) REFERENCES `parents` (`id`) ON DELETE CASCADE, CONSTRAINT `children_nullable_parent_id_fkey` FOREIGN KEY (`nullable_parent_id`) REFERENCES `parents` (`id`))"
	if mysqlSQL != wantMySQL {
		t.Fatalf("mysql sql =\n%s\nwant\n%s", mysqlSQL, wantMySQL)
	}
}
