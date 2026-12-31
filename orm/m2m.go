package orm

import (
	"context"
	"errors"
	"reflect"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/signals"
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

// TemplateAll lets templates iterate the relation: post.Tags.All. An owner
// that is not stored has no related objects.
func (m *M2M[T]) TemplateAll(ctx context.Context) (any, error) {
	if m.Values == nil && m.ready() != nil {
		return []T{}, nil
	}
	return m.All(ctx)
}

// changed sends M2MChanged. The sender is the join table name; kwargs carry
// "action", "owner_id", "pk_set" and "context".
func (m *M2M[T]) changed(ctx context.Context, action string, ids []int64) error {
	if signals.M2MChanged.ReceiverCount() == 0 {
		return nil
	}
	return firstSignalsError(signals.M2MChanged.Send(m.field.Through, map[string]any{
		"context": ctx, "action": action, "owner_id": m.ownerID, "pk_set": append([]int64(nil), ids...),
	}))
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
	ids := make([]int64, 0, len(related))
	for _, item := range related {
		if item == nil {
			return errs.ImproperlyConfigured("foundry: cannot add a nil relation")
		}
		if err := targetMeta.requireSingleIntPK("many-to-many relations"); err != nil {
			return err
		}
		targetID := targetMeta.pkValueInt64(reflect.ValueOf(item).Elem())
		if targetID == 0 {
			return errs.ImproperlyConfigured("foundry: save the related object before adding it")
		}
		ids = append(ids, targetID)
	}
	if err := m.changed(ctx, "pre_add", ids); err != nil {
		return err
	}
	for _, targetID := range ids {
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
		err = savepoint(ctx, func(ctx context.Context) error {
			connection, err := database(ctx, "")
			if err != nil {
				return err
			}
			_, err = connection.Exec(ctx, sql, args...)
			return err
		})
		if err != nil && !errors.Is(err, errs.ErrIntegrity) {
			return err
		}
	}
	m.Values = nil
	return m.changed(ctx, "post_add", ids)
}

// Set makes the given objects the whole relation, like Django's set(): missing
// links are added and the others removed.
func (m *M2M[T]) Set(ctx context.Context, related ...*T) error {
	if err := m.ready(); err != nil {
		return err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return err
	}
	if err := targetMeta.requireSingleIntPK("many-to-many relations"); err != nil {
		return err
	}
	wanted := make(map[int64]bool, len(related))
	for _, item := range related {
		if item == nil || targetMeta.pkValueInt64(reflect.ValueOf(item).Elem()) == 0 {
			return errs.ImproperlyConfigured("foundry: save the related objects before setting them")
		}
		wanted[targetMeta.pkValueInt64(reflect.ValueOf(item).Elem())] = true
	}
	return Atomic(ctx, func(ctx context.Context) error {
		m.Values = nil
		current, err := m.All(ctx)
		if err != nil {
			return err
		}
		var stale []*T
		for i := range current {
			if !wanted[targetMeta.pkValueInt64(reflect.ValueOf(&current[i]).Elem())] {
				stale = append(stale, &current[i])
			}
		}
		if len(stale) > 0 {
			if err := m.Remove(ctx, stale...); err != nil {
				return err
			}
		}
		if len(related) > 0 {
			return m.Add(ctx, related...)
		}
		return nil
	})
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
	ids := make([]int64, 0, len(related))
	for _, item := range related {
		if item == nil {
			continue
		}
		if err := targetMeta.requireSingleIntPK("many-to-many relations"); err != nil {
			return err
		}
		ids = append(ids, targetMeta.pkValueInt64(reflect.ValueOf(item).Elem()))
	}
	if err := m.changed(ctx, "pre_remove", ids); err != nil {
		return err
	}
	for _, targetID := range ids {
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
	return m.changed(ctx, "post_remove", ids)
}

// Clear removes every link for this owner.
func (m *M2M[T]) Clear(ctx context.Context) error {
	if err := m.ready(); err != nil {
		return err
	}
	if err := m.changed(ctx, "pre_clear", nil); err != nil {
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
	return m.changed(ctx, "post_clear", nil)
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
	columns := make([]query.SelectColumn, 0, len(targetMeta.Fields))
	for _, targetField := range targetMeta.Fields {
		columns = append(columns, query.SelectColumn{
			Expr: query.Column{Table: "t", Name: targetField.Column},
		})
	}
	statement := &query.Select{
		Columns: columns,
		From:    query.Table{Name: field.Through, Alias: "j"},
		Joins: []query.Join{{
			Type:  query.InnerJoin,
			Table: query.Table{Name: targetMeta.Table, Alias: "t"},
			On: query.Cmp{
				Op:    "=",
				Left:  query.Column{Table: "j", Name: field.TargetColumn},
				Right: query.Column{Table: "t", Name: targetMeta.PK[0].Column},
			},
		}},
		Where: query.Cmp{
			Op:    "=",
			Left:  query.Column{Table: "j", Name: field.OwnerColumn},
			Right: query.Value{V: ownerID},
		},
	}
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resultColumns := rows.Columns()
	var out []reflect.Value
	for rows.Next() {
		item := reflect.New(targetMeta.GoType).Elem()
		if err := targetMeta.scanRawRow(rows, item, resultColumns); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
