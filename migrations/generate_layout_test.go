package migrations

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestGeneratedMigrationIsReadableAndValid(t *testing.T) {
	index := IndexDef{Name: "item_title_idx", Fields: []string{"Title"}, Using: "gin", OpClasses: []string{"gin_trgm_ops"}, Concurrently: true}
	source, err := Generate("shop", "0001_initial", []Operation{
		CreateModel{Name: "Item", Table: "shop_item", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Title", Column: "title", Type: "CharField", SQLType: "varchar(20)", MaxLength: 20},
		}, Indexes: []IndexDef{index}},
		AddIndex{Model: "Item", Index: index},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if _, err := parser.ParseFile(token.NewFileSet(), "m.go", source, parser.ParseComments); err != nil {
		t.Fatalf("invalid Go: %v\n%s", err, text)
	}
	if strings.Contains(text, "DO NOT EDIT") {
		t.Fatalf("migrations are meant to be editable:\n%s", text)
	}
	for _, want := range []string{"\n\t\t\t{Name: \"ID\"", "\n\t\t\t{Name: \"Title\""} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Count(text, `Using: "gin"`) != 2 {
		t.Fatalf("index options lost:\n%s", text)
	}
}
