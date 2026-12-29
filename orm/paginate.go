package orm

import (
	"context"
	"errors"
	"fmt"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Paginate returns one page of matching rows and the total number of matching
// rows. PostgreSQL, SQLite and MySQL use COUNT(*) OVER () so the page and the
// total arrive in one query; DISTINCT, grouping and set operations fall back
// to a separate COUNT query to preserve their semantics.
func (qs *QuerySet[T]) Paginate(ctx context.Context, page, perPage int) ([]T, int64, error) {
	if qs == nil || qs.err != nil {
		if qs == nil {
			return nil, 0, errors.New("foundry: Paginate on nil queryset")
		}
		return nil, 0, qs.err
	}
	if perPage <= 0 {
		return nil, 0, errs.ImproperlyConfigured("foundry: Paginate perPage must be positive")
	}
	if page < 1 {
		page = 1
	}
	offset := int64(page-1) * int64(perPage)
	// Pagination replaces any previous slice, so the total ignores it too.
	qs = qs.unsliced()
	if !qs.supportsWindowPagination() {
		return qs.paginateSeparate(ctx, perPage, offset)
	}
	items, total, err := qs.paginateWindow(ctx, perPage, offset)
	if err == nil {
		if len(items) == 0 && page > 1 {
			total, err = qs.Count(ctx)
			if err != nil {
				return nil, 0, err
			}
		}
		return items, total, nil
	}
	if !errors.Is(err, errs.ErrNotSupported) {
		return nil, 0, err
	}
	return qs.paginateSeparate(ctx, perPage, offset)
}

func (qs *QuerySet[T]) supportsWindowPagination() bool {
	return !qs.distinct &&
		len(qs.setOps) == 0 &&
		len(qs.groupBy) == 0 &&
		len(qs.groupingSets) == 0
}

func (qs *QuerySet[T]) paginateSeparate(ctx context.Context, perPage int, offset int64) ([]T, int64, error) {
	total, err := qs.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	items, err := qs.Clone().Limit(int64(perPage)).Offset(offset).All(ctx)
	if err != nil {
		return nil, 0, err
	}
	if offset >= total && total > 0 {
		return nil, total, nil
	}
	return items, total, nil
}

func (qs *QuerySet[T]) paginateWindow(ctx context.Context, perPage int, offset int64) ([]T, int64, error) {
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, 0, err
	}
	fields := qs.meta.Fields
	if len(qs.only) > 0 {
		fields = qs.only
	}
	plans, joins, relatedColumns, err := qs.relationPlans()
	if err != nil {
		return nil, 0, err
	}
	statement := qs.selectStatement(fields)
	statement.Joins = append(statement.Joins, joins...)
	statement.Columns = append(statement.Columns, relatedColumns...)
	width := len(statement.Columns)
	statement.Columns = append(statement.Columns, query.SelectColumn{
		Expr: query.Window{Expr: query.Func{Name: "COUNT", Args: []query.Expr{query.Star{}}}},
	})
	limit := int64(perPage)
	statement.Limit = &limit
	statement.Offset = offset

	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	wrapped := &totalRows{Rows: rows, width: width}
	items, err := qs.scanResultRows(wrapped, fields, plans)
	if err != nil {
		return nil, 0, err
	}
	if len(qs.selectRelated) > 0 {
		if err := qs.loadSelectRelated(ctx, items); err != nil {
			return nil, 0, err
		}
	}
	if len(qs.prefetchNames) > 0 {
		if err := qs.prefetch(ctx, items); err != nil {
			return nil, 0, err
		}
	}
	return items, wrapped.total, nil
}

// totalRows hides the trailing COUNT(*) OVER () column from the ORM scanner
// while recording its value from each row.
type totalRows struct {
	db.Rows
	width int
	total int64
}

func (r *totalRows) capture(value any) {
	var total int64
	if err := db.AssignOne(&total, value); err == nil {
		r.total = total
	}
}

func (r *totalRows) RemainingRows() int {
	if counter, ok := r.Rows.(interface{ RemainingRows() int }); ok {
		return counter.RemainingRows()
	}
	return 0
}

func (r *totalRows) ScanValues() ([]any, bool) {
	raw, ok := r.Rows.(interface{ ScanValues() ([]any, bool) })
	if !ok {
		return nil, false
	}
	values, ok := raw.ScanValues()
	if !ok || len(values) != r.width+1 {
		return nil, false
	}
	r.capture(values[r.width])
	return values[:r.width], true
}

func (r *totalRows) Scan(dest ...any) error {
	if len(dest) != r.width {
		return fmt.Errorf("foundry: paginate scan expects %d destinations, got %d", r.width, len(dest))
	}
	extra := new(any)
	destinations := make([]any, len(dest)+1)
	copy(destinations, dest)
	destinations[len(dest)] = extra
	if err := r.Rows.Scan(destinations...); err != nil {
		return err
	}
	r.capture(*extra)
	return nil
}

func (r *totalRows) Next() bool {
	if !r.Rows.Next() {
		return false
	}
	if raw, ok := r.Rows.(interface{ ScanValues() ([]any, bool) }); ok {
		if values, ok := raw.ScanValues(); ok && len(values) == r.width+1 {
			r.capture(values[r.width])
		}
	}
	return true
}
