package orm

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// autoPK returns the single database-generated primary key field, if any.
func (m *ModelMeta) autoPK() *Field {
	if len(m.PK) == 1 && m.PK[0].Auto {
		return m.PK[0]
	}
	return nil
}

// pkColumns returns the database columns of the primary key.
func (m *ModelMeta) pkColumns() []string {
	out := make([]string, len(m.PK))
	for i, field := range m.PK {
		out[i] = field.Column
	}
	return out
}

// pkValues reads the primary key of value as a tuple.
func (m *ModelMeta) pkValues(value reflect.Value) []any {
	out := make([]any, len(m.PK))
	for i, field := range m.PK {
		raw, err := m.fieldValue(value, field)
		if err != nil {
			return out
		}
		out[i] = raw
	}
	return out
}

// setPKValues writes a primary key tuple into value.
func (m *ModelMeta) setPKValues(value reflect.Value, keys []any) error {
	if len(keys) != len(m.PK) {
		return fmt.Errorf("foundry: %s expects %d primary key values, got %d",
			m.GoType.Name(), len(m.PK), len(keys))
	}
	for i, field := range m.PK {
		target := fieldAt(value, field.Index)
		if err := db.AssignOne(target.Addr().Interface(), keys[i]); err != nil {
			return fmt.Errorf("foundry: set primary key %s.%s: %w", m.GoType.Name(), field.GoName, err)
		}
	}
	return nil
}

// pkIsZero reports whether every component of a primary key tuple is the zero
// value.
func pkIsZeroTuple(keys []any) bool {
	for _, key := range keys {
		if !zeroKey(key) {
			return false
		}
	}
	return true
}

// pkIsZeroValue reports whether value has no primary key yet.
func (m *ModelMeta) pkIsZeroValue(value reflect.Value) bool {
	return pkIsZeroTuple(m.pkValues(value))
}

func zeroKey(key any) bool {
	if key == nil {
		return true
	}
	rv := reflect.ValueOf(key)
	switch rv.Kind() {
	case reflect.String:
		return rv.String() == ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil() || zeroKey(rv.Elem().Interface())
	case reflect.Slice, reflect.Array:
		if rv.Len() == 0 {
			return true
		}
		for i := 0; i < rv.Len(); i++ {
			if !zeroKey(rv.Index(i).Interface()) {
				return false
			}
		}
		return true
	}
	return false
}

// pkValueInt64 returns the primary key as int64 when it is a single integer
// column; otherwise it returns zero. Relations and join tables use it.
func (m *ModelMeta) pkValueInt64(value reflect.Value) int64 {
	if len(m.PK) != 1 {
		return 0
	}
	raw, err := m.fieldValue(value, m.PK[0])
	if err != nil {
		return 0
	}
	if id, ok := keyInt64(raw); ok {
		return id
	}
	return 0
}

func keyInt64(key any) (int64, bool) {
	switch typed := key.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint8:
		return int64(typed), true
	case uint16:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	}
	rv := reflect.ValueOf(key)
	if rv.IsValid() {
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return rv.Int(), true
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return int64(rv.Uint()), true
		case reflect.Pointer:
			if !rv.IsNil() {
				return keyInt64(rv.Elem().Interface())
			}
		}
	}
	return 0, false
}

// setPKInt64 writes a single integer primary key.
func (m *ModelMeta) setPKInt64(value reflect.Value, id int64) error {
	if len(m.PK) != 1 {
		return fmt.Errorf("foundry: %s has a composite primary key", m.GoType.Name())
	}
	target := fieldAt(value, m.PK[0].Index)
	return db.AssignOne(target.Addr().Interface(), id)
}

// pkWhere builds an equality predicate matching a primary key tuple.
func (m *ModelMeta) pkWhere(keys []any) (query.Expr, error) {
	if len(keys) != len(m.PK) {
		return nil, fmt.Errorf("foundry: %s expects %d primary key values, got %d",
			m.GoType.Name(), len(m.PK), len(keys))
	}
	exprs := make([]query.Expr, 0, len(keys))
	for i, field := range m.PK {
		exprs = append(exprs, query.Cmp{
			Op:    "=",
			Left:  query.Column{Name: field.Column},
			Right: query.Value{V: keys[i]},
		})
	}
	if len(exprs) == 1 {
		return exprs[0], nil
	}
	return query.And{Exprs: exprs}, nil
}

// pkComparable returns the primary key of value as a comparable Go value. It is
// used to index loaded objects by primary key.
func (m *ModelMeta) pkComparable(value reflect.Value) any {
	keys := m.pkValues(value)
	if len(keys) == 1 {
		return normalizeKey(keys[0])
	}
	return tupleKey(keys)
}

// tupleKey renders a primary key tuple as a stable string.
func tupleKey(keys []any) string {
	var builder strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&builder, "%T=%v|", key, key)
	}
	return builder.String()
}

func normalizeKey(key any) any {
	if id, ok := keyInt64(key); ok {
		return id
	}
	return key
}

// defaultPKOrder returns the ordering used when no explicit ordering is set.
func (m *ModelMeta) defaultPKOrder() []query.Order {
	terms := make([]query.Order, 0, len(m.PK))
	for _, field := range m.PK {
		terms = append(terms, query.Order{Expr: query.Column{Name: field.Column}})
	}
	return terms
}

// pkDescription formats a primary key for error messages.
func (m *ModelMeta) pkDescription(keys []any) string {
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = fmt.Sprintf("%s=%v", m.PK[i].GoName, key)
	}
	return strings.Join(parts, ", ")
}

// requireSingleIntPK reports a clear error when a relation needs an integer
// primary key that is not available.
func (m *ModelMeta) requireSingleIntPK(feature string) error {
	if len(m.PK) != 1 {
		return errs.ImproperlyConfigured(
			"foundry: %s does not support %s with a composite primary key", feature, m.GoType.Name())
	}
	switch m.PK[0].GoType.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return nil
	}
	return errs.ImproperlyConfigured(
		"foundry: %s does not support %s with the non-integer primary key %s.%s",
		feature, m.GoType.Name(), m.GoType.Name(), m.PK[0].GoName)
}

func isIntegerKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func keyIsZero(key any) bool {
	return key == nil || zeroKey(key)
}

// coerceRelationKey checks a lookup value against the primary key type of a
// target model.
func (m *ModelMeta) coerceRelationKey(key any) (any, error) {
	if key == nil {
		return nil, nil
	}
	if len(m.PK) != 1 {
		return nil, errs.ImproperlyConfigured(
			"foundry: relation lookups do not support the composite primary key of %s", m.GoType.Name())
	}
	switch m.PK[0].GoType.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		id, ok := keyInt64(key)
		if !ok {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s primary key expects an integer, got %T", m.GoType.Name(), key)
		}
		return id, nil
	case reflect.String:
		text, ok := key.(string)
		if !ok {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s primary key expects a string, got %T", m.GoType.Name(), key)
		}
		return text, nil
	}
	return key, nil
}
