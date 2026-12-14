package migrations

import (
	"context"
	"strings"
	"testing"
)

func migrationForLint(app, name string, operations ...Operation) *Migration {
	return &Migration{App: app, Name: name, Operations: operations}
}

func TestLintCleanCreateModel(t *testing.T) {
	migration := migrationForLint("blog", "0001_initial", CreateModel{
		Name:  "Post",
		Table: "blog_posts",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true},
			{Name: "Title", Column: "title", Type: "CharField"},
		},
	})
	if issues := Lint([]*Migration{migration}); len(issues) != 0 {
		t.Fatalf("issues = %v", issues)
	}
}

func TestLintAddFieldBackfill(t *testing.T) {
	base := migrationForLint("blog", "0001_initial", CreateModel{
		Name:  "Post",
		Table: "blog_posts",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true},
		},
	})
	add := migrationForLint("blog", "0002_add", AddField{
		Model: "Post",
		Field: FieldDef{Name: "Slug", Column: "slug", Type: "CharField"},
	})
	issues := Lint([]*Migration{base, add})
	if len(issues) != 1 || issues[0].Rule != "add-field-backfill" || issues[0].Severity != LintError {
		t.Fatalf("issues = %v", issues)
	}

	nullable := migrationForLint("blog", "0003_add", AddField{
		Model: "Post",
		Field: FieldDef{Name: "Subtitle", Column: "subtitle", Type: "CharField", Null: true},
	})
	if issues := Lint([]*Migration{base, nullable}); len(issues) != 0 {
		t.Fatalf("nullable add issues = %v", issues)
	}
}

func TestLintDestructiveOperations(t *testing.T) {
	base := migrationForLint("blog", "0001_initial", CreateModel{
		Name: "Post", Table: "blog_posts",
		Fields: []FieldDef{{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true}},
	})
	remove := migrationForLint("blog", "0002_remove", RemoveField{Model: "Post", Field: "ID"})
	issues := Lint([]*Migration{base, remove})
	if len(issues) != 1 || issues[0].Rule != "destructive-remove-field" {
		t.Fatalf("issues = %v", issues)
	}

	drop := migrationForLint("blog", "0002_drop", DeleteModel{Name: "Post"})
	issues = Lint([]*Migration{base, drop})
	if len(issues) != 1 || issues[0].Rule != "destructive-delete-model" {
		t.Fatalf("issues = %v", issues)
	}
}

func TestLintDataMigrations(t *testing.T) {
	nilBackward := migrationForLint("blog", "0001_data", RunPython{
		Forward: func(context.Context) error { return nil },
	})
	issues := Lint([]*Migration{nilBackward})
	if len(issues) != 1 || issues[0].Rule != "irreversible-runpython" {
		t.Fatalf("issues = %v", issues)
	}

	noForward := migrationForLint("blog", "0001_data", RunPython{})
	issues = Lint([]*Migration{noForward})
	if len(issues) != 1 || issues[0].Rule != "runpython-forward" || issues[0].Severity != LintError {
		t.Fatalf("issues = %v", issues)
	}

	noReverse := migrationForLint("blog", "0001_sql", RunSQL{SQL: "UPDATE blog_posts SET title = ''"})
	issues = Lint([]*Migration{noReverse})
	if len(issues) != 1 || issues[0].Rule != "irreversible-runsql" {
		t.Fatalf("issues = %v", issues)
	}
}

func TestLintAlterField(t *testing.T) {
	base := migrationForLint("blog", "0001_initial", CreateModel{
		Name: "Post", Table: "blog_posts",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "AutoField", PrimaryKey: true, Auto: true},
			{Name: "Title", Column: "title", Type: "CharField", Null: true},
		},
	})
	alter := migrationForLint("blog", "0002_alter", AlterField{
		Model: "Post",
		Field: FieldDef{Name: "Title", Column: "title", Type: "TextField"},
	})
	issues := Lint([]*Migration{base, alter})
	if len(issues) != 2 {
		t.Fatalf("issues = %v", issues)
	}
	rules := map[string]bool{}
	for _, issue := range issues {
		rules[issue.Rule] = true
	}
	if !rules["alter-field-null"] || !rules["alter-field-type"] {
		t.Fatalf("rules = %v", rules)
	}
}

func TestLintEmptyAndDependencyIssues(t *testing.T) {
	empty := migrationForLint("blog", "0001_empty")
	issues := Lint([]*Migration{empty})
	if len(issues) != 1 || issues[0].Rule != "empty-migration" {
		t.Fatalf("issues = %v", issues)
	}

	cyclicA := &Migration{App: "blog", Name: "0001_a", Dependencies: []Dependency{{App: "blog", Name: "0002_b"}}}
	cyclicB := &Migration{App: "blog", Name: "0002_b", Dependencies: []Dependency{{App: "blog", Name: "0001_a"}}}
	issues = Lint([]*Migration{cyclicA, cyclicB})
	if len(issues) != 1 || issues[0].Rule != "dependency" || !strings.Contains(issues[0].Message, "cycle") {
		t.Fatalf("issues = %v", issues)
	}
}

func TestLintIssueString(t *testing.T) {
	issue := LintIssue{App: "blog", Migration: "0002_add", Operation: 1, Rule: "x", Severity: LintError, Message: "boom"}
	if got := issue.String(); got != "blog: 0002_add operation 2: error [x] boom" {
		t.Fatalf("String() = %q", got)
	}
}
