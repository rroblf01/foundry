package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func sampleModels() []orm.SchemaModel {
	return []orm.SchemaModel{{
		Name:     "Post",
		Table:    "blog_posts",
		AppLabel: "blog",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Title", Column: "title", Type: "CharField", SQLType: "varchar(200)", MaxLength: 200},
			{Name: "Published", Column: "published", Type: "BooleanField", SQLType: "boolean", HasDefault: true, Default: true},
		},
	}}
}

func TestDetectAndState(t *testing.T) {
	state := NewState()
	current := sampleModels()

	operations := Detect(current, state)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	if _, ok := operations[0].(CreateModel); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect(current, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}

	// Add a field.
	current[0].Fields = append(current[0].Fields, orm.SchemaField{
		Name: "Slug", Column: "slug", Type: "SlugField", SQLType: "varchar(50)", Null: true,
	})
	operations = Detect(current, state)
	if len(operations) != 1 {
		t.Fatalf("add operations = %v", operations)
	}
	if _, ok := operations[0].(AddField); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	// Change the type and nullability.
	current[0].Fields[1].SQLType = "text"
	current[0].Fields[1].Null = true
	operations = Detect(current, state)
	if len(operations) != 1 {
		t.Fatalf("alter operations = %v", operations)
	}
	if _, ok := operations[0].(AlterField); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	// Remove the added field.
	current[0].Fields = current[0].Fields[:len(current[0].Fields)-1]
	operations = Detect(current, state)
	if len(operations) != 1 {
		t.Fatalf("remove operations = %v", operations)
	}
	if _, ok := operations[0].(RemoveField); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	// Rename the table.
	current[0].Table = "blog_articles"
	operations = Detect(current, state)
	if len(operations) != 1 {
		t.Fatalf("rename operations = %v", operations)
	}
	if rename, ok := operations[0].(RenameModel); !ok || rename.NewTable != "blog_articles" {
		t.Fatalf("operation = %#v", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	// Remove the model.
	operations = Detect(nil, state)
	if len(operations) != 1 {
		t.Fatalf("delete operations = %v", operations)
	}
	if _, ok := operations[0].(DeleteModel); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
}

func TestStateOperations(t *testing.T) {
	state := NewState()
	op := CreateModel{Name: "User", Table: "users", Fields: []FieldDef{
		{Name: "ID", Column: "id", SQLType: "bigserial", PrimaryKey: true},
		{Name: "Name", Column: "name", SQLType: "text"},
	}}
	if err := state.Apply([]Operation{op}); err != nil {
		t.Fatal(err)
	}
	if err := state.Apply([]Operation{AddField{Model: "User", Field: FieldDef{Name: "Age", Column: "age", SQLType: "integer", Null: true}}}); err != nil {
		t.Fatal(err)
	}
	if len(state.Models["User"].Fields) != 3 {
		t.Fatalf("fields = %v", state.Models["User"].Fields)
	}
	if err := state.Apply([]Operation{RenameField{Model: "User", From: "Age", To: "Years", NewColumn: "years"}}); err != nil {
		t.Fatal(err)
	}
	if state.Models["User"].Fields[2].Column != "years" {
		t.Fatalf("fields = %v", state.Models["User"].Fields)
	}
	if err := state.Apply([]Operation{RenameModel{From: "User", To: "Account", NewTable: "accounts"}}); err != nil {
		t.Fatal(err)
	}
	if state.Models["Account"].Table != "accounts" {
		t.Fatalf("models = %v", state.Models)
	}
	if err := state.Apply([]Operation{RemoveField{Model: "Account", Field: "Years"}}); err != nil {
		t.Fatal(err)
	}
	if len(state.Models["Account"].Fields) != 2 {
		t.Fatalf("fields = %v", state.Models["Account"].Fields)
	}
	if err := state.Apply([]Operation{DeleteModel{Name: "Account"}}); err != nil {
		t.Fatal(err)
	}
	if len(state.Models) != 0 {
		t.Fatalf("models = %v", state.Models)
	}
}

func TestGenerate(t *testing.T) {
	operations := Detect(sampleModels(), NewState())
	source, err := Generate("blog", "0001_initial", operations)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	text := string(source)
	for _, want := range []string{
		"package migrations",
		`migrations.Register("blog", "0001_initial"`,
		"migrations.CreateModel{",
		`Name: "Post", Table: "blog_posts"`,
		"Default: true",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("generated source missing %q:\n%s", want, text)
		}
	}

	dir := t.TempDir()
	path, err := WriteFile(dir, "0001_initial.go", source)
	if err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("migration file was not written: %v", err)
	}
	if filepath.Base(path) != "0001_initial.go" {
		t.Errorf("path = %s", path)
	}
}

func TestNextName(t *testing.T) {
	app := "migrations_next_name_test"
	if got := NextName(app); got != "0001_initial" {
		t.Fatalf("first name = %q", got)
	}
	Register(app, "0001_initial", nil)
	if got := NextName(app); got != "0002_auto" {
		t.Fatalf("second name = %q", got)
	}
	Register(app, "0002_auto", nil)
	if got := NextName(app); got != "0003_auto" {
		t.Fatalf("third name = %q", got)
	}
}

func TestGenerateUniqueTogether(t *testing.T) {
	models := []orm.SchemaModel{{
		Name:     "Pair",
		Table:    "pairs",
		AppLabel: "misc",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Left", Column: "left", Type: "CharField", SQLType: "text"},
			{Name: "Right", Column: "right", Type: "CharField", SQLType: "text"},
		},
		UniqueTogether: [][]string{{"Left", "Right"}},
	}}
	operations := Detect(models, NewState())
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	create, ok := operations[0].(CreateModel)
	if !ok || len(create.UniqueTogether) != 1 {
		t.Fatalf("operation = %#v", operations[0])
	}
	state := NewState()
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if len(state.Models["Pair"].UniqueTogether) != 1 {
		t.Fatalf("state = %#v", state.Models["Pair"])
	}
	source, err := Generate("misc", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "UniqueTogether: [][]string{{\"Left\", \"Right\"}}") {
		t.Errorf("generated source missing UniqueTogether:\n%s", source)
	}
}

func TestIndexDetectionAndCodegen(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "Post",
		Table:    "blog_posts",
		AppLabel: "blog",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Title", Column: "title", Type: "CharField", SQLType: "text"},
			{Name: "Published", Column: "published", Type: "BooleanField", SQLType: "boolean"},
		},
		Indexes: []orm.SchemaIndex{
			{Name: "blog_posts_title_idx", Fields: []string{"title"}, Unique: false},
		},
	}
	state := NewState()
	operations := Detect([]orm.SchemaModel{model}, state)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	create := operations[0].(CreateModel)
	if len(create.Indexes) != 1 || create.Indexes[0].Name != "blog_posts_title_idx" {
		t.Fatalf("create = %#v", create)
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect([]orm.SchemaModel{model}, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}

	// Removing the index from the model produces DeleteIndex.
	without := model
	without.Indexes = nil
	operations = Detect([]orm.SchemaModel{without}, state)
	if len(operations) != 1 {
		t.Fatalf("delete operations = %v", operations)
	}
	if _, ok := operations[0].(DeleteIndex); !ok {
		t.Fatalf("operation = %T", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	// Adding it back produces CreateIndex (not a new model).
	operations = Detect([]orm.SchemaModel{model}, state)
	if len(operations) != 1 {
		t.Fatalf("create operations = %v", operations)
	}
	if index, ok := operations[0].(CreateIndex); !ok || index.Name != "blog_posts_title_idx" {
		t.Fatalf("operation = %#v", operations[0])
	}
	source, err := Generate("blog", "0002_auto", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "migrations.CreateIndex{") ||
		!strings.Contains(string(source), `Fields: []string{"title"}`) {
		t.Errorf("generated source missing CreateIndex:\n%s", source)
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
}

func TestCompositePrimaryKeyDetectionAndCodegen(t *testing.T) {
	model := orm.SchemaModel{
		Name:       "Membership",
		Table:      "memberships",
		AppLabel:   "misc",
		PrimaryKey: []string{"tenant", "member"},
		Fields: []orm.SchemaField{
			{Name: "Tenant", Column: "tenant", Type: "CharField", SQLType: "varchar(20)"},
			{Name: "Member", Column: "member", Type: "CharField", SQLType: "varchar(20)"},
			{Name: "Role", Column: "role", Type: "CharField", SQLType: "varchar(20)"},
		},
	}
	state := NewState()
	operations := Detect([]orm.SchemaModel{model}, state)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	create, ok := operations[0].(CreateModel)
	if !ok || len(create.PrimaryKey) != 2 || create.PrimaryKey[0] != "tenant" {
		t.Fatalf("create = %#v", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect([]orm.SchemaModel{model}, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}
	source, err := Generate("misc", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `PrimaryKey: []string{"tenant", "member"}`) {
		t.Errorf("generated source missing composite primary key:\n%s", source)
	}
}

func TestAlterUniqueTogetherDetectionAndCodegen(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "Pair",
		Table:    "pairs",
		AppLabel: "misc",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Left", Column: "left", Type: "CharField", SQLType: "text"},
			{Name: "Right", Column: "right", Type: "CharField", SQLType: "text"},
		},
		UniqueTogether: [][]string{{"Left", "Right"}},
	}
	state := NewState()
	if err := state.Apply(Detect([]orm.SchemaModel{model}, state)); err != nil {
		t.Fatal(err)
	}

	without := model
	without.UniqueTogether = nil
	operations := Detect([]orm.SchemaModel{without}, state)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	alter, ok := operations[0].(AlterUniqueTogether)
	if !ok || alter.Model != "Pair" || len(alter.UniqueTogether) != 0 {
		t.Fatalf("operation = %#v", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect([]orm.SchemaModel{without}, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}
	source, err := Generate("misc", "0002_alter", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "migrations.AlterUniqueTogether{Model: \"Pair\", UniqueTogether: [][]string{}}") {
		t.Errorf("generated source missing AlterUniqueTogether:\n%s", source)
	}
}

func TestAlterFieldForeignKeyDetection(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "Post",
		Table:    "posts",
		AppLabel: "misc",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Author", Column: "author_id", Type: "ForeignKey", SQLType: "bigint", TargetTable: "users", TargetColumn: "id", OnDelete: "CASCADE"},
		},
	}
	state := NewState()
	if err := state.Apply(Detect([]orm.SchemaModel{model}, state)); err != nil {
		t.Fatal(err)
	}
	changed := model
	changed.Fields = append([]orm.SchemaField(nil), model.Fields...)
	changed.Fields[1].OnDelete = "SET NULL"
	operations := Detect([]orm.SchemaModel{changed}, state)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	alter, ok := operations[0].(AlterField)
	if !ok || alter.Field.OnDelete != "SET NULL" {
		t.Fatalf("operation = %#v", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect([]orm.SchemaModel{changed}, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}
}
