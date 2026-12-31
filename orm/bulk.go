package orm

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// BulkCreate inserts many models in a single statement and fills in their
// primary keys. Models are inserted in slice order.
func BulkCreate[T any](ctx context.Context, models []T, options ...BulkOptions) error {
	return Objects[T]().BulkCreate(ctx, models, options...)
}

// BulkOptions tunes BulkCreate, like the keyword arguments of Django's
// bulk_create.
type BulkOptions struct {
	// BatchSize limits the rows per INSERT. Zero inserts everything at once on
	// SQLite and elsewhere picks a size that stays within the databases'
	// parameter limits. Several batches run in one transaction.
	BatchSize int
	// IgnoreConflicts skips rows that violate a unique constraint. Primary
	// keys are not set on the models.
	IgnoreConflicts bool
	// UpdateFields turns the insert into an upsert: rows conflicting on
	// UniqueFields update these fields. Primary keys are not set on the
	// models.
	UpdateFields []string
	// UniqueFields names the unique fields (or "pk") that detect conflicts
	// for UpdateFields. MySQL uses any unique index instead.
	UniqueFields []string
}

// bulkParameterLimit keeps a batch under PostgreSQL's and MySQL's 65535
// bound parameters.
const bulkParameterLimit = 30000

// BulkCreate is the QuerySet form of BulkCreate.
func (qs *QuerySet[T]) BulkCreate(ctx context.Context, models []T, options ...BulkOptions) error {
	if qs.err != nil {
		return qs.err
	}
	if len(options) > 1 {
		return errs.ImproperlyConfigured("foundry: BulkCreate takes at most one BulkOptions")
	}
	var option BulkOptions
	if len(options) == 1 {
		option = options[0]
	}
	conflict, err := qs.meta.conflictClause(option)
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return nil
	}
	size := option.BatchSize
	if size <= 0 {
		connection, err := database(ctx, qs.alias)
		if err != nil {
			return err
		}
		size = len(models)
		// The native SQLite engine has no parameter limit, and each of its
		// statements costs as much as the table is large.
		if !strings.EqualFold(connection.Dialect().Name(), "sqlite") {
			size = max(1, bulkParameterLimit/max(1, len(qs.meta.Fields)))
		}
	}
	if len(models) <= size {
		return qs.insertBatch(ctx, models, conflict, 0)
	}
	return AtomicOn(ctx, qs.alias, func(ctx context.Context) error {
		for start := 0; start < len(models); start += size {
			if err := qs.insertBatch(ctx, models[start:min(start+size, len(models))], conflict, start); err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *ModelMeta) conflictClause(option BulkOptions) (*query.Conflict, error) {
	update := len(option.UpdateFields) > 0
	switch {
	case !update && !option.IgnoreConflicts:
		if len(option.UniqueFields) > 0 {
			return nil, errs.ImproperlyConfigured("foundry: UniqueFields needs UpdateFields")
		}
		return nil, nil
	case update && option.IgnoreConflicts:
		return nil, errs.ImproperlyConfigured("foundry: IgnoreConflicts and UpdateFields are exclusive")
	case update && len(option.UniqueFields) == 0:
		return nil, errs.ImproperlyConfigured("foundry: UpdateFields needs UniqueFields")
	}
	columns := func(names []string) ([]string, error) {
		out := make([]string, 0, len(names))
		for _, name := range names {
			field := m.FieldFor(name)
			if field == nil || field.Relation == ManyToMany {
				return nil, errs.ImproperlyConfigured("foundry: %s has no column field %q", m.GoType.Name(), name)
			}
			out = append(out, field.Column)
		}
		return out, nil
	}
	target, err := columns(option.UniqueFields)
	if err != nil {
		return nil, err
	}
	updated, err := columns(option.UpdateFields)
	if err != nil {
		return nil, err
	}
	return &query.Conflict{Target: target, Update: updated}, nil
}

// insertBatch inserts models with one statement. offset is the position of
// the first one, for error messages.
func (qs *QuerySet[T]) insertBatch(ctx context.Context, models []T, conflict *query.Conflict, offset int) error {
	if qs.meta.Parent != nil {
		return errs.ImproperlyConfigured("foundry: cannot bulk create the multi-table model %s", qs.meta.GoType.Name())
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return err
	}

	tracker := qs.meta.newUniqueTracker()
	var columns []string
	rows := make([][]query.Expr, 0, len(models))
	for i := range models {
		row := offset + i
		value := reflect.ValueOf(&models[i]).Elem()
		if err := qs.meta.prepareInsert(value, isRawSave(ctx)); err != nil {
			return fmt.Errorf("foundry: bulk create row %d: %w", row, err)
		}
		// With a conflict clause duplicates are expected.
		if conflict == nil {
			if err := qs.meta.checkUnique(ctx, value, nil); err != nil {
				return fmt.Errorf("foundry: bulk create row %d: %w", row, err)
			}
			if err := tracker.add(value); err != nil {
				return fmt.Errorf("foundry: bulk create row %d: %w", row, err)
			}
		}
		rowColumns, rowValues, err := qs.meta.columnValues(value, false)
		if err != nil {
			return err
		}
		if i == 0 {
			columns = rowColumns
		} else if !equalStrings(columns, rowColumns) {
			return fmt.Errorf("foundry: bulk create row %d has inconsistent columns", row)
		}
		rows = append(rows, rowValues)
	}

	statement := &query.Insert{
		Table:    query.Table{Name: qs.meta.Table},
		Columns:  columns,
		Rows:     rows,
		Conflict: conflict,
	}
	// Keys are only known for plain inserts of rows that did not bring one.
	auto := qs.meta.autoPK()
	if auto != nil && (conflict != nil || slices.Contains(columns, auto.Column)) {
		auto = nil
	}
	if auto != nil && connection.Dialect().SupportsReturning() {
		statement.Returning = []string{auto.Column}
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	if len(statement.Returning) == 0 {
		outcome, err := connection.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		// SQLite reports the last generated key and MySQL the first one.
		first := outcome.LastInsertID
		if !strings.EqualFold(connection.Dialect().Name(), "mysql") {
			first -= int64(len(models)) - 1
		}
		for i := range models {
			value := reflect.ValueOf(&models[i]).Elem()
			if auto != nil {
				if err := qs.meta.setPKInt64(value, first+int64(i)); err != nil {
					return err
				}
			}
			if conflict == nil {
				qs.meta.attach(value)
			}
		}
		return qs.refreshBatch(ctx, connection, models, conflict)
	}
	result, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer result.Close()

	index := 0
	for result.Next() {
		if index >= len(models) {
			return fmt.Errorf("foundry: bulk create returned more rows than models")
		}
		var id int64
		if err := result.Scan(&id); err != nil {
			return err
		}
		value := reflect.ValueOf(&models[index]).Elem()
		if err := qs.meta.setPKInt64(value, id); err != nil {
			return err
		}
		qs.meta.attach(value)
		index++
	}
	if err := result.Err(); err != nil {
		return err
	}
	if index != len(models) {
		return fmt.Errorf("foundry: bulk create returned %d ids for %d models", index, len(models))
	}
	if err := result.Close(); err != nil {
		return err
	}
	return qs.refreshBatch(ctx, connection, models, conflict)
}

// refreshBatch reads back generated columns. After a conflict clause the keys
// are unknown, so there is nothing to read.
func (qs *QuerySet[T]) refreshBatch(ctx context.Context, connection conn, models []T, conflict *query.Conflict) error {
	if conflict != nil || len(qs.meta.PK) == 0 {
		return nil
	}
	for i := range models {
		if err := qs.meta.refreshGenerated(ctx, connection, reflect.ValueOf(&models[i]).Elem()); err != nil {
			return err
		}
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
