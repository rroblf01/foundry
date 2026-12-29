package migrations

import (
	"cmp"
	"slices"

	"github.com/rroblf01/foundry/v3/orm"
)

// DetectModelRenames pairs models that disappeared with new ones declaring the
// same fields. They are only candidates: the caller must confirm each one, as
// makemigrations does, and apply the accepted ones with WithRenames.
func DetectModelRenames(current []orm.SchemaModel, state *State) []RenameModel {
	present := make(map[string]bool, len(current))
	for _, model := range current {
		present[model.Name] = true
	}
	var removed []*ModelState
	for name, model := range state.Models {
		if !present[name] {
			removed = append(removed, model)
		}
	}
	slices.SortFunc(removed, func(a, b *ModelState) int { return cmp.Compare(a.Name, b.Name) })
	var out []RenameModel
	for _, model := range current {
		if _, known := state.Models[model.Name]; known {
			continue
		}
		for _, old := range removed {
			if sameModelShape(old, model) {
				out = append(out, RenameModel{From: old.Name, To: model.Name, NewTable: model.Table})
			}
		}
	}
	return out
}

func sameModelShape(old *ModelState, current orm.SchemaModel) bool {
	fields := fieldsFromSchema(current)
	if len(fields) != len(old.Fields) {
		return false
	}
	byName := make(map[string]FieldDef, len(old.Fields))
	for _, field := range old.Fields {
		byName[field.Name] = field
	}
	for _, field := range fields {
		previous, ok := byName[field.Name]
		if !ok {
			return false
		}
		// A self reference follows the table being renamed.
		if previous.TargetTable == old.Table && field.TargetTable == current.Table {
			previous.TargetTable = field.TargetTable
		}
		if !sameField(previous, field) {
			return false
		}
	}
	return true
}

// DetectFieldRenames pairs removed fields with added fields of the same model
// whose definition is identical apart from the name and column. A field may
// appear in several candidates; accept at most one of them.
func DetectFieldRenames(current []orm.SchemaModel, state *State) []RenameField {
	var out []RenameField
	for _, model := range current {
		old, ok := state.Models[model.Name]
		if !ok {
			continue
		}
		kept := make(map[string]bool, len(old.Fields))
		for _, field := range old.Fields {
			kept[field.Name] = true
		}
		declared := make(map[string]bool, len(model.Fields))
		added := fieldsFromSchema(model)
		for _, field := range added {
			declared[field.Name] = true
		}
		for _, previous := range old.Fields {
			if declared[previous.Name] || previous.PrimaryKey {
				continue
			}
			for _, field := range added {
				renamed := previous
				renamed.Column = field.Column
				if !kept[field.Name] && sameField(renamed, field) {
					out = append(out, RenameField{Model: model.Name, From: previous.Name, To: field.Name, NewColumn: field.Column})
				}
			}
		}
	}
	return out
}

// WithRenames returns a copy of state in which the accepted renames have
// happened, so that Detect only reports the remaining changes.
func WithRenames(state *State, renames []Operation) (*State, error) {
	next := state.clone()
	if err := next.Apply(renames); err != nil {
		return nil, err
	}
	return next, nil
}
