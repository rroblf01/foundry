package orm

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
)

type uniqueConstraint struct {
	fields []*Field
}

func (m *ModelMeta) uniqueConstraints() []uniqueConstraint {
	constraints := make([]uniqueConstraint, 0, len(m.Fields)+len(m.UniqueTogether))
	for _, field := range m.Fields {
		if field.Unique && !field.PrimaryKey {
			constraints = append(constraints, uniqueConstraint{fields: []*Field{field}})
		}
	}
	if len(m.PK) > 1 || (len(m.PK) == 1 && !m.PK[0].Auto) {
		constraints = append(constraints, uniqueConstraint{fields: append([]*Field(nil), m.PK...)})
	}
	for _, group := range m.UniqueTogether {
		fields := make([]*Field, 0, len(group))
		valid := true
		for _, name := range group {
			field := m.FieldFor(name)
			if field == nil {
				valid = false
				break
			}
			fields = append(fields, field)
		}
		if valid && len(fields) > 0 {
			constraints = append(constraints, uniqueConstraint{fields: fields})
		}
	}
	// The value of a generated column is unknown before the row is written; the
	// database enforces those constraints.
	constraints = slices.DeleteFunc(constraints, func(c uniqueConstraint) bool {
		return slices.ContainsFunc(c.fields, func(f *Field) bool { return f.Generated != "" })
	})
	return constraints
}

// checkUnique verifies every unique constraint before writing a row. SQLite
// does not enforce constraints from the DDL produced by the engine, so this
// check is the authoritative guard on both backends; PostgreSQL additionally
// keeps the database constraint.
func (m *ModelMeta) checkUnique(ctx context.Context, value reflect.Value, excludePK []any) error {
	constraints := m.uniqueConstraints()
	if len(constraints) == 0 {
		return nil
	}
	ops := opsForType(m.GoType)
	if ops == nil {
		return nil
	}
	for _, constraint := range constraints {
		parts, ok, err := constraintValues(m, value, constraint)
		if err != nil {
			return err
		}
		if !ok {
			continue // a NULL disables the constraint, as in SQL
		}
		query := ops.NewQuery()
		for _, part := range parts {
			query = query.Filter(part.name, part.value)
		}
		if len(excludePK) > 0 && !pkIsZeroTuple(excludePK) {
			for i, field := range m.PK {
				query = query.Exclude(field.GoName, excludePK[i])
			}
		}
		exists, err := query.Exists(ctx)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("%w: %s with %s already exists",
				errs.ErrIntegrity, m.GoType.Name(), describeConstraint(parts))
		}
	}
	return nil
}

type uniquePart struct {
	name  string
	value any
}

func constraintValues(m *ModelMeta, value reflect.Value, constraint uniqueConstraint) ([]uniquePart, bool, error) {
	parts := make([]uniquePart, 0, len(constraint.fields))
	for _, field := range constraint.fields {
		raw, err := m.fieldValue(value, field)
		if err != nil {
			return nil, false, err
		}
		if raw == nil {
			return nil, false, nil
		}
		parts = append(parts, uniquePart{name: field.GoName, value: raw})
	}
	return parts, true, nil
}

func describeConstraint(parts []uniquePart) string {
	names := make([]string, len(parts))
	for i, part := range parts {
		names[i] = part.name
	}
	return strings.Join(names, ", ")
}

// uniqueTracker detects duplicates inside a single multi-row insert, which the
// database would only see after the whole statement is written.
type uniqueTracker struct {
	constraints []uniqueConstraint
	meta        *ModelMeta
	seen        map[int]map[string]struct{}
}

func (m *ModelMeta) newUniqueTracker() *uniqueTracker {
	return &uniqueTracker{
		constraints: m.uniqueConstraints(),
		meta:        m,
		seen:        make(map[int]map[string]struct{}),
	}
}

func (t *uniqueTracker) add(value reflect.Value) error {
	for index, constraint := range t.constraints {
		parts, ok, err := constraintValues(t.meta, value, constraint)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		key := constraintKey(parts)
		if t.seen[index] == nil {
			t.seen[index] = make(map[string]struct{})
		}
		if _, exists := t.seen[index][key]; exists {
			return fmt.Errorf("%w: %s with %s appears twice in the batch",
				errs.ErrIntegrity, t.meta.GoType.Name(), describeConstraint(parts))
		}
		t.seen[index][key] = struct{}{}
	}
	return nil
}

func constraintKey(parts []uniquePart) string {
	var builder strings.Builder
	for _, part := range parts {
		fmt.Fprintf(&builder, "%T:%v|", part.value, part.value)
	}
	return builder.String()
}
