package orm

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/signals"
)

// Model is embedded in every Foundry model. It provides the automatic
// primary key and the instance helpers Save, Delete and RefreshFromDB.
//
//	post := Post{Title: "Hello"}
//	if err := foundry.Create(ctx, &post); err != nil { ... }
//	post.Title = "Hello again"
//	if err := post.Save(ctx); err != nil { ... }
type Model struct {
	// ID is the automatically managed primary key.
	ID int64

	meta *ModelMeta
}

// Save inserts the object when it has no primary key and updates it otherwise.
// The object must have been created by foundry.Create, foundry.Save or loaded
// from the database, because Foundry needs the model metadata to reach the
// surrounding struct.
func (m *Model) Save(ctx context.Context) error {
	value, err := m.owner()
	if err != nil {
		return err
	}
	return m.meta.saveValue(ctx, value.Elem(), "")
}

// Delete removes the row and clears the primary key.
func (m *Model) Delete(ctx context.Context) error {
	value, err := m.owner()
	if err != nil {
		return err
	}
	return m.meta.deleteValue(ctx, value.Elem(), "")
}

// RefreshFromDB reloads every field from the database.
func (m *Model) RefreshFromDB(ctx context.Context) error {
	value, err := m.owner()
	if err != nil {
		return err
	}
	return m.meta.refreshValue(ctx, value.Elem(), "")
}

// owner recovers the pointer to the surrounding model struct. The offset of the
// embedded Model is computed and validated at registration time; this is the
// only unsafe pointer arithmetic in Foundry.
func (m *Model) owner() (reflect.Value, error) {
	if m.meta == nil {
		return reflect.Value{}, errs.ImproperlyConfigured(
			"foundry: this object is not attached to Foundry; use foundry.Create or foundry.Save")
	}
	ptr := unsafe.Add(unsafe.Pointer(m), -uintptr(m.meta.modelOffset))
	return reflect.NewAt(m.meta.GoType, ptr), nil
}

// Save inserts or updates a model. It is the free-function form and works with
// freshly constructed values, unlike the Model method.
func Save[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.saveValue(ctx, reflect.ValueOf(model).Elem(), "")
}

// Create always inserts a new row and fills in the generated primary key.
func Create[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.insertValue(ctx, reflect.ValueOf(model).Elem(), "")
}

// CreateOn inserts a model into a specific database alias.
func CreateOn[T any](ctx context.Context, model *T, alias string) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.insertValue(ctx, reflect.ValueOf(model).Elem(), alias)
}

// SaveOn inserts or updates a model on a specific database alias.
func SaveOn[T any](ctx context.Context, model *T, alias string) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.saveValue(ctx, reflect.ValueOf(model).Elem(), alias)
}

// DeleteOn deletes a model from a specific database alias.
func DeleteOn[T any](ctx context.Context, model *T, alias string) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.deleteValue(ctx, reflect.ValueOf(model).Elem(), alias)
}

// CreateAny is Create for a model known only at runtime, as used by fixtures.
func CreateAny(ctx context.Context, model any) error {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return err
	}
	return meta.insertValue(ctx, value, "")
}

// SaveAny is Save for a model known only at runtime. It inserts when the
// primary key is zero and updates otherwise.
func SaveAny(ctx context.Context, model any) error {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return err
	}
	return meta.saveValue(ctx, value, "")
}

func valueAndMeta(model any) (reflect.Value, *ModelMeta, error) {
	pointer := reflect.ValueOf(model)
	if pointer.Kind() != reflect.Pointer || pointer.IsNil() {
		return reflect.Value{}, nil, errs.ImproperlyConfigured("foundry: expected a non-nil model pointer, got %T", model)
	}
	value := pointer.Elem()
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, nil, errs.ImproperlyConfigured("foundry: expected a model struct, got %T", model)
	}
	meta, err := metaForType(value.Type())
	if err != nil {
		return reflect.Value{}, nil, err
	}
	return value, meta, nil
}

// Delete removes a model row by primary key.
func Delete[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.deleteValue(ctx, reflect.ValueOf(model).Elem(), "")
}

func (m *ModelMeta) saveValue(ctx context.Context, value reflect.Value, alias string) error {
	if m.pkIsZeroValue(value) {
		return m.insertValue(ctx, value, alias)
	}
	return m.updateValue(ctx, value, alias)
}

// attach stores the metadata in the embedded Model so that post.Save works.
func (m *ModelMeta) attach(value reflect.Value) {
	embedded := fieldAt(value, m.modelIndex)
	if embedded.IsValid() && embedded.CanAddr() {
		if metaField := embedded.FieldByName("meta"); metaField.IsValid() && metaField.CanAddr() {
			setUnexported(metaField, m)
		}
	}
	if len(m.M2M) > 0 {
		ownerID := m.pkValueInt64(value)
		for _, field := range m.M2M {
			target := fieldAt(value, field.Index)
			if !target.IsValid() || !target.CanAddr() {
				continue
			}
			setUnexported(target.FieldByName("ownerID"), ownerID)
			setUnexported(target.FieldByName("meta"), m)
			setUnexported(target.FieldByName("field"), field)
		}
	}
}

// setUnexported writes to an unexported field of a Foundry-owned type. It is
// only used for the internal state of M2M and never touches user structs.
func setUnexported(field reflect.Value, value any) {
	if !field.IsValid() || !field.CanAddr() {
		return
	}
	reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).
		Elem().Set(reflect.ValueOf(value))
}

func (m *ModelMeta) insertValue(ctx context.Context, value reflect.Value, alias string) error {
	if m.Parent != nil {
		return m.mtiInsert(ctx, value, alias)
	}
	if err := m.prepareInsert(value, isRawSave(ctx)); err != nil {
		return err
	}
	if err := callBeforeSave(ctx, value); err != nil {
		return err
	}
	if err := m.checkUnique(ctx, value, nil); err != nil {
		return err
	}
	if err := sendSignal(&signals.PreSave, value, map[string]any{
		"context": ctx, "using": alias,
	}); err != nil {
		return err
	}
	columns, values, err := m.columnValues(value, false)
	if err != nil {
		return err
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
	if auto := m.autoPK(); auto != nil {
		statement.Returning = []string{auto.Column}
		id, err := insertAndReturnID(ctx, connection, statement)
		if err != nil {
			return fmt.Errorf("foundry: insert into %s: %w", m.Table, err)
		}
		if err := m.setPKInt64(value, id); err != nil {
			return err
		}
	} else {
		sql, args, err := query.Compile(connection.Dialect(), statement)
		if err != nil {
			return err
		}
		if _, err := connection.Exec(ctx, sql, args...); err != nil {
			return fmt.Errorf("foundry: insert into %s: %w", m.Table, err)
		}
	}
	m.attach(value)
	if err := m.refreshGenerated(ctx, connection, value); err != nil {
		return err
	}
	if err := callAfterSave(ctx, value); err != nil {
		return err
	}
	return sendSignal(&signals.PostSave, value, map[string]any{
		"created": true, "context": ctx, "using": alias, "connection": connection,
	})
}

func (m *ModelMeta) updateValue(ctx context.Context, value reflect.Value, alias string) error {
	if m.Parent != nil {
		return m.mtiUpdate(ctx, value, alias)
	}
	if err := m.prepareUpdate(value, isRawSave(ctx)); err != nil {
		return err
	}
	if err := callBeforeSave(ctx, value); err != nil {
		return err
	}
	keys := m.pkValues(value)
	if err := m.checkUnique(ctx, value, keys); err != nil {
		return err
	}
	if err := sendSignal(&signals.PreSave, value, map[string]any{
		"context": ctx, "using": alias,
	}); err != nil {
		return err
	}
	columns, values, err := m.columnValues(value, true)
	if err != nil {
		return err
	}
	where, err := m.pkWhere(keys)
	if err != nil {
		return err
	}
	sets := make([]query.Assignment, 0, len(columns))
	for i, column := range columns {
		sets = append(sets, query.Assignment{Column: column, Value: values[i]})
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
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
	m.attach(value)
	if err := m.refreshGenerated(ctx, connection, value); err != nil {
		return err
	}
	if err := callAfterSave(ctx, value); err != nil {
		return err
	}
	return sendSignal(&signals.PostSave, value, map[string]any{
		"created": false, "context": ctx, "using": alias, "connection": connection,
	})
}

func (m *ModelMeta) deleteValue(ctx context.Context, value reflect.Value, alias string) error {
	if m.Parent != nil {
		return m.mtiDelete(ctx, value, alias)
	}
	if err := callBeforeDelete(ctx, value); err != nil {
		return err
	}
	keys := m.pkValues(value)
	if pkIsZeroTuple(keys) {
		return fmt.Errorf("%w: %s has no primary key", errs.ErrDoesNotExist, m.GoType.Name())
	}
	if err := sendSignal(&signals.PreDelete, value, map[string]any{
		"context": ctx, "using": alias,
	}); err != nil {
		return err
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	where, err := m.pkWhere(keys)
	if err != nil {
		return err
	}
	statement := &query.Delete{
		Table: query.Table{Name: m.Table},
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

func sendSignal(signal *signals.Signal, value reflect.Value, kwargs map[string]any) error {
	if signal.ReceiverCount() == 0 {
		return nil
	}
	return firstSignalsError(signal.Send(value.Addr().Interface(), kwargs))
}

func firstSignalsError(errs []error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *ModelMeta) refreshValue(ctx context.Context, value reflect.Value, alias string) error {
	keys := m.pkValues(value)
	if pkIsZeroTuple(keys) {
		return fmt.Errorf("%w: %s has no primary key", errs.ErrDoesNotExist, m.GoType.Name())
	}
	fresh := reflect.New(m.GoType).Elem()
	if err := m.fetchByPKValues(ctx, keys, fresh, alias); err != nil {
		return err
	}
	value.Set(fresh)
	return nil
}

// fetchByPK loads a row from a single integer primary key.
func (m *ModelMeta) fetchByPK(ctx context.Context, id int64, destination reflect.Value, alias string) error {
	return m.fetchByPKValues(ctx, []any{id}, destination, alias)
}

func (m *ModelMeta) fetchByPKValues(ctx context.Context, keys []any, destination reflect.Value, alias string) error {
	columns := make([]query.SelectColumn, 0, len(m.Fields))
	for _, field := range m.Fields {
		table := field.Table
		if table == "" {
			table = m.Table
		}
		columns = append(columns, query.SelectColumn{Expr: query.Column{Table: table, Name: field.Column}})
	}
	var where query.Expr
	var err error
	if m.Parent != nil {
		if len(keys) != 1 {
			return fmt.Errorf("foundry: %s multi-table primary key requires one value", m.GoType.Name())
		}
		where = query.Cmp{
			Op:    "=",
			Left:  query.Column{Table: m.Table, Name: m.ParentLink.Column},
			Right: query.Value{V: keys[0]},
		}
	} else {
		where, err = m.pkWhere(keys)
		if err != nil {
			return err
		}
	}
	limit := int64(1)
	statement := &query.Select{
		Columns: columns,
		From:    query.Table{Name: m.Table},
		Joins:   m.ancestorJoins(),
		Where:   where,
		Limit:   &limit,
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return fmt.Errorf("%w: %s with %s", errs.ErrDoesNotExist, m.GoType.Name(), m.pkDescription(keys))
	}
	if err := m.scanRow(rows, destination); err != nil {
		return err
	}
	return nil
}

// prepareInsert fills timestamps and defaults, then validates the values. A raw
// save only fills the timestamps that are missing.
func (m *ModelMeta) prepareInsert(value reflect.Value, raw bool) error {
	now := time.Now()
	for _, field := range m.Fields {
		if field.PrimaryKey {
			continue
		}
		target := fieldAt(value, field.Index)
		switch {
		case raw && !target.IsZero():
		case field.AutoNowAdd || field.AutoNow || field.DefaultNow:
			if err := db.AssignOne(target.Addr().Interface(), now); err != nil {
				return err
			}
		case !raw && field.HasDefault && target.IsZero():
			if err := db.AssignOne(target.Addr().Interface(), field.Default); err != nil {
				return err
			}
		}
	}
	return m.validate(value)
}

// prepareUpdate refreshes auto_now fields and validates the values.
func (m *ModelMeta) prepareUpdate(value reflect.Value, raw bool) error {
	now := time.Now()
	for _, field := range m.Fields {
		if !raw && (field.AutoNow || field.DefaultNow) {
			target := fieldAt(value, field.Index)
			if err := db.AssignOne(target.Addr().Interface(), now); err != nil {
				return err
			}
		}
	}
	return m.validate(value)
}

func (m *ModelMeta) validate(value reflect.Value) error {
	var validation *errs.ValidationError
	for _, field := range m.Fields {
		if field.PrimaryKey || field.Generated != "" {
			continue
		}
		target := fieldAt(value, field.Index)
		if field.Relation == ForeignKey || field.Relation == OneToOne {
			if !field.Null && keyIsZero(fkFieldKey(target)) {
				if validation == nil {
					validation = &errs.ValidationError{}
				}
				validation.Add(field.GoName, "this field cannot be null")
			}
			continue
		}
		if !field.Null && target.Kind() == reflect.Pointer && target.IsNil() {
			if validation == nil {
				validation = &errs.ValidationError{}
			}
			validation.Add(field.GoName, "this field cannot be null")
			continue
		}
		if field.MaxLength > 0 && target.Kind() == reflect.String {
			if n := utf8.RuneCountInString(target.String()); n > field.MaxLength {
				if validation == nil {
					validation = &errs.ValidationError{}
				}
				validation.Add(field.GoName,
					"ensure this value has at most %d characters (it has %d)", field.MaxLength, n)
			}
		}
	}
	if validation != nil {
		return validation
	}
	return nil
}

// columnValues returns the columns and values to persist. Updates always omit
// the primary key; inserts omit it only when the database generates it.
func (m *ModelMeta) columnValues(value reflect.Value, forUpdate bool) ([]string, []query.Expr, error) {
	columns := make([]string, 0, len(m.Fields))
	values := make([]query.Expr, 0, len(m.Fields))
	for _, field := range m.Fields {
		if field.Generated != "" {
			continue
		}
		if field.PrimaryKey {
			if forUpdate {
				continue
			}
			if field.Auto && fieldAt(value, field.Index).IsZero() {
				continue
			}
		}
		raw, err := m.fieldValue(value, field)
		if err != nil {
			return nil, nil, err
		}
		columns = append(columns, field.Column)
		values = append(values, query.Value{V: raw})
	}
	return columns, values, nil
}

func (m *ModelMeta) fieldValue(value reflect.Value, field *Field) (any, error) {
	target := fieldAt(value, field.Index)
	if field.Relation == ForeignKey || field.Relation == OneToOne {
		if targetMeta, err := metaForType(field.Target); err == nil && len(targetMeta.PK) > 1 {
			keys, err := FKKeys(target)
			if err != nil {
				return nil, err
			}
			if len(keys) == 0 {
				return nil, nil
			}
			if err := coerceCompositeKeys(targetMeta, keys); err != nil {
				return nil, err
			}
			if pkIsZeroTuple(keys) {
				return nil, nil
			}
			return EncodeRelationKey(keys)
		}
		key := fkFieldKey(target)
		if keyIsZero(key) {
			return nil, nil
		}
		return key, nil
	}
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			return nil, nil
		}
		target = target.Elem()
	}
	// A nullable time left empty is NULL, not the year 1.
	if t, ok := target.Interface().(time.Time); ok && field.Null && t.IsZero() {
		return nil, nil
	}
	switch field.Type {
	case RasterField:
		if marshaler, ok := target.Interface().(interface{ MarshalText() ([]byte, error) }); ok {
			text, err := marshaler.MarshalText()
			if err != nil {
				return nil, err
			}
			return string(text), nil
		}
		return target.Interface(), nil
	case DateField:
		if t, ok := target.Interface().(time.Time); ok {
			return t.Format("2006-01-02"), nil
		}
	case TimeField:
		if t, ok := target.Interface().(time.Time); ok {
			return t.Format("15:04:05.999999999"), nil
		}
	case JSONField:
		switch target.Kind() {
		case reflect.String:
			return target.String(), nil
		case reflect.Slice:
			if target.Type().Elem().Kind() == reflect.Uint8 {
				return target.Bytes(), nil
			}
			if target.IsNil() {
				return nil, nil
			}
		case reflect.Map:
			if target.IsNil() {
				return nil, nil
			}
		}
		encoded, err := json.Marshal(target.Interface())
		if err != nil {
			return nil, fmt.Errorf("foundry: marshal %s.%s: %w", m.GoType.Name(), field.GoName, err)
		}
		return encoded, nil
	}
	return target.Interface(), nil
}

type beforeSaver interface{ BeforeSave(context.Context) error }
type afterSaver interface{ AfterSave(context.Context) error }
type beforeDeleter interface{ BeforeDelete(context.Context) error }
type afterDeleter interface{ AfterDelete(context.Context) error }

func callBeforeSave(ctx context.Context, value reflect.Value) error {
	if hook, ok := value.Addr().Interface().(beforeSaver); ok {
		return hook.BeforeSave(ctx)
	}
	return nil
}

func callAfterSave(ctx context.Context, value reflect.Value) error {
	if hook, ok := value.Addr().Interface().(afterSaver); ok {
		return hook.AfterSave(ctx)
	}
	return nil
}

func callBeforeDelete(ctx context.Context, value reflect.Value) error {
	if hook, ok := value.Addr().Interface().(beforeDeleter); ok {
		return hook.BeforeDelete(ctx)
	}
	return nil
}

func callAfterDelete(ctx context.Context, value reflect.Value) error {
	if hook, ok := value.Addr().Interface().(afterDeleter); ok {
		return hook.AfterDelete(ctx)
	}
	return nil
}
