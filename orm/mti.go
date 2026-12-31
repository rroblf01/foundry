package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"unsafe"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/signals"
)

// IsMultiTable reports whether the model uses multi-table inheritance.
func (m *ModelMeta) IsMultiTable() bool { return m != nil && m.Parent != nil }

// OwnFields returns fields physically stored in the model's own table.
func (m *ModelMeta) OwnFields() []*Field {
	out := make([]*Field, 0, len(m.Fields))
	for _, field := range m.Fields {
		if !field.Inherited {
			out = append(out, field)
		}
	}
	return out
}

// TableForColumn returns the physical table owning a column.
func (m *ModelMeta) TableForColumn(name string) string {
	for _, field := range m.Fields {
		if strings.EqualFold(field.Column, name) || strings.EqualFold(field.GoName, name) {
			if field.Table != "" {
				return field.Table
			}
			return m.Table
		}
	}
	if m.ParentLink != nil && (strings.EqualFold(m.ParentLink.Column, name) || strings.EqualFold(m.ParentLink.GoName, name)) {
		return m.Table
	}
	if m.Parent != nil {
		if table := m.Parent.TableForColumn(name); table != "" {
			return table
		}
	}
	return m.Table
}

func (m *ModelMeta) qualify(expr query.Expr) query.Expr {
	if m == nil || m.Parent == nil {
		if m == nil {
			return expr
		}
		return qualify(expr, m.Table)
	}
	return qualifyResolve(expr, m.TableForColumn)
}

func (m *ModelMeta) qualifyOrder(orders []query.Order) []query.Order {
	if m == nil || m.Parent == nil {
		if m == nil {
			return orders
		}
		return qualifyOrder(orders, m.Table)
	}
	return qualifyOrderResolve(orders, m.TableForColumn)
}

// ancestorJoins returns INNER JOINs from the child table up to the root parent.
func (m *ModelMeta) ancestorJoins() []query.Join {
	if m == nil || m.Parent == nil {
		return nil
	}
	var joins []query.Join
	child := m
	for child.Parent != nil {
		parent := child.Parent
		link := child.ParentLink
		if link == nil || len(parent.PK) != 1 {
			break
		}
		parentPK := parent.PK[0]
		joins = append(joins, query.Join{
			Type:  query.InnerJoin,
			Table: query.Table{Name: parent.Table},
			On: query.Cmp{
				Op:    "=",
				Left:  query.Column{Table: child.Table, Name: link.Column},
				Right: query.Column{Table: parent.Table, Name: parentPK.Column},
			},
		})
		child = parent
	}
	return joins
}

func (m *ModelMeta) parentValue(value reflect.Value) reflect.Value {
	return fieldAt(value, m.ParentIndex)
}

func (m *ModelMeta) parentLinkValue(value reflect.Value) any {
	keys := m.pkValues(value)
	if len(keys) == 1 {
		return keys[0]
	}
	return nil
}

// mtiInsert inserts the embedded parent row first, then the child row linked
// by the shared primary key.
func (m *ModelMeta) mtiInsert(ctx context.Context, value reflect.Value, alias string) error {
	parent := m.Parent
	parentValue := m.parentValue(value)
	if err := parent.insertValue(ctx, parentValue, alias); err != nil {
		return err
	}
	keys := m.pkValues(value)
	if len(keys) != 1 || keyIsZero(keys[0]) {
		return errs.ImproperlyConfigured("foundry: %s multi-table parent did not assign a primary key", m.GoType.Name())
	}
	if err := m.prepareInsert(value, isRawSave(ctx)); err != nil {
		return err
	}
	if err := callBeforeSave(ctx, value); err != nil {
		return err
	}
	// Parent validation/unique checks already ran for inherited fields.
	own := m.OwnFields()
	columns := make([]string, 0, len(own)+1)
	values := make([]query.Expr, 0, len(own)+1)
	columns = append(columns, m.ParentLink.Column)
	values = append(values, query.Value{V: keys[0]})
	for _, field := range own {
		if field.PrimaryKey || field.Auto || field.Generated != "" || field.Relation == ManyToMany {
			continue
		}
		raw, err := m.fieldValue(value, field)
		if err != nil {
			return err
		}
		columns = append(columns, field.Column)
		values = append(values, query.Value{V: raw})
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	statement := &query.Insert{
		Table:   query.Table{Name: m.Table},
		Columns: columns,
		Rows:    [][]query.Expr{values},
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	if _, err := connection.Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("foundry: insert into %s: %w", m.Table, err)
	}
	m.attach(value)
	if err := callAfterSave(ctx, value); err != nil {
		return err
	}
	return sendSignal(&signals.PostSave, value, map[string]any{
		"created": true, "context": ctx, "using": alias, "connection": connection,
	})
}

// mtiUpdate updates the embedded parent row and then the child row.
func (m *ModelMeta) mtiUpdate(ctx context.Context, value reflect.Value, alias string) error {
	if err := m.prepareUpdate(value, isRawSave(ctx)); err != nil {
		return err
	}
	if err := callBeforeSave(ctx, value); err != nil {
		return err
	}
	keys := m.pkValues(value)
	parent := m.Parent
	parentValue := m.parentValue(value)
	if err := parent.updateValue(ctx, parentValue, alias); err != nil {
		return err
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	sets := make([]query.Assignment, 0)
	for _, field := range m.OwnFields() {
		if field.PrimaryKey || field.Auto || field.Generated != "" || field.Relation == ManyToMany {
			continue
		}
		raw, err := m.fieldValue(value, field)
		if err != nil {
			return err
		}
		sets = append(sets, query.Assignment{Column: field.Column, Value: query.Value{V: raw}})
	}
	if len(sets) > 0 {
		where := query.Cmp{Op: "=", Left: query.Column{Table: m.Table, Name: m.ParentLink.Column}, Right: query.Value{V: keys[0]}}
		statement := &query.Update{
			Table: query.Table{Name: m.Table},
			Sets:  sets,
			Where: where,
		}
		sql, args, err := query.Compile(connection.Dialect(), statement)
		if err != nil {
			return err
		}
		result, err := connection.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: %s with %s", errs.ErrDoesNotExist, m.GoType.Name(), m.pkDescription(keys))
		}
	}
	m.attach(value)
	if err := callAfterSave(ctx, value); err != nil {
		return err
	}
	return sendSignal(&signals.PostSave, value, map[string]any{
		"created": false, "context": ctx, "using": alias, "connection": connection,
	})
}

// mtiDelete deletes the child row and then the embedded parent row.
func (m *ModelMeta) mtiDelete(ctx context.Context, value reflect.Value, alias string) error {
	if err := callBeforeDelete(ctx, value); err != nil {
		return err
	}
	keys := m.pkValues(value)
	if pkIsZeroTuple(keys) {
		return fmt.Errorf("%w: %s has no primary key", errs.ErrDoesNotExist, m.GoType.Name())
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	where := query.Cmp{Op: "=", Left: query.Column{Table: m.Table, Name: m.ParentLink.Column}, Right: query.Value{V: keys[0]}}
	statement := &query.Delete{Table: query.Table{Name: m.Table}, Where: where}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	result, err := connection.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: %s with %s", errs.ErrDoesNotExist, m.GoType.Name(), m.pkDescription(keys))
	}
	if err := m.Parent.deleteValue(ctx, m.parentValue(value), alias); err != nil {
		return err
	}
	if err := m.setPKValues(value, make([]any, len(m.PK))); err != nil {
		return err
	}
	if err := callAfterDelete(ctx, value); err != nil {
		return err
	}
	return sendSignal(&signals.PostDelete, value, map[string]any{
		"context": ctx, "using": alias, "connection": connection,
	})
}

func assignFieldValue(target reflect.Value, raw any) error {
	if target.Kind() == reflect.Pointer {
		if raw == nil {
			target.SetZero()
			return nil
		}
		if target.IsNil() {
			target.Set(reflect.New(target.Type().Elem()))
		}
		target = target.Elem()
	}
	if target.CanAddr() && target.CanInterface() {
		return db.AssignOne(target.Addr().Interface(), raw)
	}
	if target.CanAddr() {
		accessible := reflect.NewAt(target.Type(), unsafe.Pointer(target.UnsafeAddr())).Elem()
		return db.AssignOne(accessible.Addr().Interface(), raw)
	}
	return fmt.Errorf("foundry: field is not assignable")
}

func dbAssignKey(target reflect.Value, id any) error {
	if idField := target.FieldByName("ID"); idField.IsValid() && idField.CanSet() {
		return assignFieldValue(idField, id)
	}
	if keyField := target.FieldByName("Key"); keyField.IsValid() && keyField.CanSet() {
		return assignFieldValue(keyField, id)
	}
	return fmt.Errorf("foundry: relation has no ID or Key field")
}

var _ = reflect.Value{}
