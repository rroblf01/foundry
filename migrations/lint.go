package migrations

import (
	"fmt"
	"strings"
)

// LintSeverity classifies a migration lint finding.
type LintSeverity string

// Lint severities.
const (
	LintError   LintSeverity = "error"
	LintWarning LintSeverity = "warning"
)

// LintIssue is one migration lint finding.
type LintIssue struct {
	App       string
	Migration string
	Operation int
	Rule      string
	Severity  LintSeverity
	Message   string
}

// String renders a finding in a stable, grep-friendly form.
func (issue LintIssue) String() string {
	position := issue.Migration
	if issue.Operation >= 0 {
		position = fmt.Sprintf("%s operation %d", position, issue.Operation+1)
	}
	return fmt.Sprintf("%s: %s: %s [%s] %s",
		issue.App, position, issue.Severity, issue.Rule, issue.Message)
}

// LintAll lints every registered migration.
func LintAll() []LintIssue {
	return Lint(All())
}

// Lint analyses migrations in dependency order. It reports destructive
// operations, irreversible data migrations, missing backfills and schema
// replay errors. The analysis does not touch the database.
func Lint(all []*Migration) []LintIssue {
	ordered, err := orderMigrations(all, map[string]bool{})
	if err != nil {
		return []LintIssue{{
			App:       "migrations",
			Migration: "graph",
			Operation: -1,
			Rule:      "dependency",
			Severity:  LintError,
			Message:   err.Error(),
		}}
	}
	state := NewState()
	var issues []LintIssue
	add := func(migration *Migration, index int, severity LintSeverity, rule, message string) {
		issues = append(issues, LintIssue{
			App:       migration.App,
			Migration: migration.Name,
			Operation: index,
			Rule:      rule,
			Severity:  severity,
			Message:   message,
		})
	}
	for _, migration := range ordered {
		if len(migration.Operations) == 0 {
			add(migration, -1, LintWarning, "empty-migration",
				"migration has no operations")
		}
		for index, operation := range migration.Operations {
			operationIssues := lintOperation(migration, index, state, operation)
			issues = append(issues, operationIssues...)
			invalid := false
			for _, issue := range operationIssues {
				if issue.Severity == LintError {
					invalid = true
					break
				}
			}
			if invalid {
				continue
			}
			if err := state.Apply([]Operation{operation}); err != nil {
				add(migration, index, LintError, "state", err.Error())
				break
			}
		}
	}
	return issues
}

func lintOperation(migration *Migration, index int, state *State, operation Operation) []LintIssue {
	var issues []LintIssue
	add := func(severity LintSeverity, rule, message string) {
		issues = append(issues, LintIssue{
			App:       migration.App,
			Migration: migration.Name,
			Operation: index,
			Rule:      rule,
			Severity:  severity,
			Message:   message,
		})
	}
	switch typed := operation.(type) {
	case CreateModel:
		seen := make(map[string]bool, len(typed.Fields))
		for _, field := range typed.Fields {
			if seen[field.Name] {
				add(LintError, "duplicate-field",
					fmt.Sprintf("model %s defines field %s twice", typed.Name, field.Name))
			}
			seen[field.Name] = true
		}
	case DeleteModel:
		add(LintWarning, "destructive-delete-model",
			fmt.Sprintf("deleting model %s drops its table and data", typed.Name))
	case DeleteJoinTable:
		add(LintWarning, "destructive-delete-join-table",
			fmt.Sprintf("deleting join table %s drops its rows", typed.Table))
	case RemoveField:
		add(LintWarning, "destructive-remove-field",
			fmt.Sprintf("removing %s.%s drops the column and its data", typed.Model, typed.Field))
	case AddField:
		model, exists := state.Models[typed.Model]
		if !exists {
			break
		}
		if fieldNeedsBackfill(typed.Field) {
			add(LintError, "add-field-backfill",
				fmt.Sprintf("adding non-nullable %s.%s without a default needs a backfill",
					typed.Model, typed.Field.Name))
		}
		for _, field := range model.Fields {
			if field.Name == typed.Field.Name {
				add(LintError, "duplicate-field",
					fmt.Sprintf("model %s already has field %s", typed.Model, typed.Field.Name))
			}
		}
	case AlterField:
		model, exists := state.Models[typed.Model]
		if !exists {
			break
		}
		old, ok := findField(model, typed.Field.Name)
		if !ok {
			break
		}
		if typed.Field.Null == false && old.Null && !typed.Field.HasDefault {
			add(LintWarning, "alter-field-null",
				fmt.Sprintf("altering %s.%s to NOT NULL without a default can fail on existing rows",
					typed.Model, typed.Field.Name))
		}
		if !strings.EqualFold(old.Type, typed.Field.Type) {
			add(LintWarning, "alter-field-type",
				fmt.Sprintf("altering %s.%s from %s to %s may rewrite the table",
					typed.Model, typed.Field.Name, old.Type, typed.Field.Type))
		}
	case RunPython:
		if typed.Forward == nil {
			add(LintError, "runpython-forward", "RunPython has no Forward function")
		}
		if typed.Forward != nil && typed.Backward == nil && !typed.Elidable {
			add(LintWarning, "irreversible-runpython",
				"RunPython has no Backward function and is not elidable")
		}
	case RunSQL:
		if strings.TrimSpace(typed.SQL) == "" {
			add(LintError, "runsql-empty", "RunSQL has no SQL")
		}
		if strings.TrimSpace(typed.ReverseSQL) == "" {
			add(LintWarning, "irreversible-runsql", "RunSQL has no ReverseSQL")
		}
	}
	return issues
}

func fieldNeedsBackfill(field FieldDef) bool {
	return !field.Null && !field.HasDefault && !field.Auto && !field.PrimaryKey &&
		!field.AutoNow && !field.AutoNowAdd
}

func findField(model *ModelState, name string) (FieldDef, bool) {
	for _, field := range model.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return FieldDef{}, false
}

// HasLintErrors reports whether any finding is an error.
func HasLintErrors(issues []LintIssue) bool {
	for _, issue := range issues {
		if issue.Severity == LintError {
			return true
		}
	}
	return false
}
