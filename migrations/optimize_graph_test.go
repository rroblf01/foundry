package migrations

import (
	"reflect"
	"strings"
	"testing"
)

func applyOperations(t *testing.T, operations []Operation) *State {
	t.Helper()
	state := NewState()
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestOptimizeDeepRenamesAlterAndElidable(t *testing.T) {
	operations := []Operation{
		CreateModel{Name: "Old", Table: "old_table", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true},
		}},
		RenameModel{From: "Old", To: "New"},
		AddField{Model: "New", Field: FieldDef{Name: "Slug", Column: "slug", Type: "CharField"}},
		RenameField{Model: "New", From: "Slug", To: "Path", NewColumn: "path"},
		AlterField{Model: "New", Field: FieldDef{Name: "Path", Column: "path", Type: "TextField"}},
		AlterField{Model: "New", Field: FieldDef{Name: "Path", Column: "path", Type: "CharField"}},
		RunPython{Forward: Noop, Elidable: true},
	}
	optimized := optimizeOperations(operations)
	if len(optimized) != 2 {
		t.Fatalf("optimized = %#v", optimized)
	}
	create, ok := optimized[0].(CreateModel)
	if !ok || create.Name != "New" || create.Table != "old_table" {
		t.Fatalf("create = %#v", optimized[0])
	}
	field, ok := optimized[1].(AddField)
	if !ok || field.Field.Name != "Path" || field.Field.Type != "CharField" || field.Field.Column != "path" {
		t.Fatalf("field = %#v", optimized[1])
	}

	originalState := applyOperations(t, operations)
	optimizedState := applyOperations(t, optimized)
	if !reflect.DeepEqual(originalState.Models["New"], optimizedState.Models["New"]) {
		t.Fatalf("state differs:\noriginal=%#v\noptimized=%#v", originalState.Models["New"], optimizedState.Models["New"])
	}
}

func TestOptimizeRenameChainsAndUnrelatedOperations(t *testing.T) {
	operations := []Operation{
		CreateModel{Name: "A", Table: "a", Fields: []FieldDef{{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true}}},
		RenameModel{From: "A", To: "B"},
		RenameModel{From: "B", To: "C"},
		AddField{Model: "C", Field: FieldDef{Name: "First", Column: "first", Type: "CharField"}},
		AddField{Model: "C", Field: FieldDef{Name: "Second", Column: "second", Type: "CharField"}},
		AlterField{Model: "C", Field: FieldDef{Name: "First", Column: "first", Type: "TextField"}},
		AlterField{Model: "C", Field: FieldDef{Name: "First", Column: "first", Type: "CharField", MaxLength: 20}},
	}
	optimized := optimizeOperations(operations)
	create, ok := optimized[0].(CreateModel)
	if !ok || create.Name != "C" {
		t.Fatalf("create = %#v", optimized[0])
	}
	if len(optimized) != 3 {
		t.Fatalf("optimized = %#v", optimized)
	}
	first, ok := optimized[1].(AddField)
	if !ok || first.Field.Name != "First" || first.Field.MaxLength != 20 {
		t.Fatalf("first = %#v", optimized[1])
	}
	second, ok := optimized[2].(AddField)
	if !ok || second.Field.Name != "Second" {
		t.Fatalf("second = %#v", optimized[2])
	}
}

func TestOptimizeIndexesAndSafety(t *testing.T) {
	operations := []Operation{
		AddIndex{Model: "M", Index: IndexDef{Name: "old_idx", Fields: []string{"name"}}},
		RenameIndex{Model: "M", OldName: "old_idx", NewName: "new_idx"},
		CreateIndex{Table: "m", Name: "gone_idx", Fields: []string{"name"}},
		AddField{Model: "Other", Field: FieldDef{Name: "Keep", Column: "keep"}},
		DeleteIndex{Table: "m", Name: "gone_idx"},
	}
	optimized := optimizeOperations(operations)
	if len(optimized) != 2 {
		t.Fatalf("optimized = %#v", optimized)
	}
	index, ok := optimized[0].(AddIndex)
	if !ok || index.Index.Name != "new_idx" {
		t.Fatalf("index = %#v", optimized[0])
	}
	if field, ok := optimized[1].(AddField); !ok || field.Field.Name != "Keep" {
		t.Fatalf("kept = %#v", optimized[1])
	}
}

func TestBuildGraphLeavesBranchesAndMissing(t *testing.T) {
	all := []*Migration{
		{App: "blog", Name: "0001_initial"},
		{App: "blog", Name: "0002_add", Dependencies: []Dependency{{App: "blog", Name: "0001_initial"}}},
		{App: "blog", Name: "0003_left", Dependencies: []Dependency{{App: "blog", Name: "0002_add"}}},
		{App: "blog", Name: "0004_right", Dependencies: []Dependency{{App: "blog", Name: "0002_add"}}},
		{App: "auth", Name: "0001_initial", Dependencies: []Dependency{{App: "missing", Name: "0001"}}},
	}
	graph, err := BuildGraph(all)
	if err != nil {
		t.Fatal(err)
	}
	leaves := strings.Join(graph.Leaves(), ",")
	if leaves != "auth.0001_initial,blog.0003_left,blog.0004_right" {
		t.Fatalf("leaves = %q", leaves)
	}
	branches := graph.Branches()
	if len(branches["blog"]) != 2 {
		t.Fatalf("branches = %#v", branches)
	}
	if len(graph.Missing) != 1 || graph.Missing[0] != "missing.0001" {
		t.Fatalf("missing = %#v", graph.Missing)
	}
	text := graph.String("blog")
	if !strings.Contains(text, "0002_add <- blog.0001_initial") || !strings.Contains(text, "missing:") {
		t.Fatalf("graph text:\n%s", text)
	}
}

func TestBuildGraphCycle(t *testing.T) {
	all := []*Migration{
		{App: "blog", Name: "0001", Dependencies: []Dependency{{App: "blog", Name: "0002"}}},
		{App: "blog", Name: "0002", Dependencies: []Dependency{{App: "blog", Name: "0001"}}},
	}
	if _, err := BuildGraph(all); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("err = %v", err)
	}
}
