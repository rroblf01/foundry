package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/internal/query"
)

// M2M is a many-to-many relation. The join table is managed automatically and
// named owner_table_field_name:
//
//	type Post struct {
//		Model
//		Tags M2M[Tag] `foundry:"ManyToMany,related_name=posts"`
//	}
//
// The join table must contain <owner>_id and <target>_id columns.
type M2M[T any] struct {
	_ T

	// Values caches the related objects loaded by PrefetchRelated or All.
	Values []T

	ownerID int64
	meta    *ModelMeta
	field   *Field
}

func (m *M2M[T]) ready() error {
	if m.meta == nil || m.field == nil {
		return errs.ImproperlyConfigured(
			"foundry: this relation is not attached to Foundry; load the owner from the database first")
	}
	if m.ownerID == 0 {
		return errs.ImproperlyConfigured("foundry: the owner must be saved before using a many-to-many relation")
	}
	return nil
}

// All returns the related objects, querying the join table on first use.
func (m *M2M[T]) All(ctx context.Context) ([]T, error) {
	if m.Values != nil {
		return append([]T(nil), m.Values...), nil
	}
	if err := m.ready(); err != nil {
		return nil, err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	items, err := m2mLoad(ctx, m.field, m.ownerID, targetMeta)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(items))
	for i, item := range items {
		out[i] = item.Interface().(T)
	}
	m.Values = out
	return append([]T(nil), out...), nil
}

// Add links the related objects to this owner, ignoring duplicates.
func (m *M2M[T]) Add(ctx context.Context, related ...*T) error {
	if err := m.ready(); err != nil {
		return err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return err
	}
	connection, err := database(ctx, "")
	if err != nil {
		return err
	}
	for _, item := range related {
		if item == nil {
			return errs.ImproperlyConfigured("foundry: cannot add a nil relation")
		}
		targetID := targetMeta.pkValue(reflect.ValueOf(item).Elem())
		if targetID == 0 {
			return errs.ImproperlyConfigured("foundry: save the related object before adding it")
		}
		statement := &query.Insert{
			Table:   query.Table{Name: m.field.Through},
			Columns: []string{m.field.OwnerColumn, m.field.TargetColumn},
			Rows: [][]query.Expr{{
				query.Value{V: m.ownerID},
				query.Value{V: targetID},
			}},
		}
		sql, args, err := query.Compile(connection.Dialect(), statement)
		if err != nil {
			return err
		}
		if _, err := connection.Exec(ctx, sql, args...); err != nil && !errors.Is(err, errs.ErrIntegrity) {
			return err
		}
	}
	m.Values = nil
	return nil
}

// Remove unlinks the given objects from this owner.
func (m *M2M[T]) Remove(ctx context.Context, related ...*T) error {
	if err := m.ready(); err != nil {
		return err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return err
	}
	connection, err := database(ctx, "")
	if err != nil {
		return err
	}
	for _, item := range related {
		if item == nil {
			continue
		}
		targetID := targetMeta.pkValue(reflect.ValueOf(item).Elem())
		statement := &query.Delete{
			Table: query.Table{Name: m.field.Through},
			Where: query.And{Exprs: []query.Expr{
				query.Cmp{Op: "=", Left: query.Column{Name: m.field.OwnerColumn}, Right: query.Value{V: m.ownerID}},
				query.Cmp{Op: "=", Left: query.Column{Name: m.field.TargetColumn}, Right: query.Value{V: targetID}},
			}},
		}
		sql, args, err := query.Compile(connection.Dialect(), statement)
		if err != nil {
			return err
		}
		if _, err := connection.Exec(ctx, sql, args...); err != nil {
			return err
		}
	}
	m.Values = nil
	return nil
}

// Clear removes every link for this owner.
func (m *M2M[T]) Clear(ctx context.Context) error {
	if err := m.ready(); err != nil {
		return err
	}
	connection, err := database(ctx, "")
	if err != nil {
		return err
	}
	statement := &query.Delete{
		Table: query.Table{Name: m.field.Through},
		Where: query.Cmp{
			Op:    "=",
			Left:  query.Column{Name: m.field.OwnerColumn},
			Right: query.Value{V: m.ownerID},
		},
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	if _, err := connection.Exec(ctx, sql, args...); err != nil {
		return err
	}
	m.Values = nil
	return nil
}

// m2mLoad queries the join table and returns the related rows as reflect
// values. It is shared by All and PrefetchRelated.
func m2mLoad(ctx context.Context, field *Field, ownerID int64, targetMeta *ModelMeta) ([]reflect.Value, error) {
	if field.Through == "" {
		return nil, errs.ImproperlyConfigured("foundry: relation %q has no join table", field.GoName)
	}
	connection, err := database(ctx, "")
	if err != nil {
		return nil, err
	}
	dialect := connection.Dialect()
	sql := fmt.Sprintf("SELECT %s.* FROM %s AS %s JOIN %s AS %s ON %s.%s = %s.%s WHERE %s.%s = %s",
		dialect.QuoteIdent("t"),
		dialect.QuoteIdent(targetMeta.Table), dialect.QuoteIdent("t"),
		dialect.QuoteIdent(field.Through), dialect.QuoteIdent("j"),
		dialect.QuoteIdent("j"), dialect.QuoteIdent(field.TargetColumn),
		dialect.QuoteIdent("t"), dialect.QuoteIdent(targetMeta.PK.Column),
		dialect.QuoteIdent("j"), dialect.QuoteIdent(field.OwnerColumn),
		dialect.Placeholder(1),
	)
	rows, err := connection.Query(ctx, sql, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := rows.Columns()
	var out []reflect.Value
	for rows.Next() {
		item := reflect.New(targetMeta.GoType).Elem()
		if err := targetMeta.scanRawRow(rows, item, columns); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
