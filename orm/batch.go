package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// BatchQuery is one typed operation in a Batch. Query describes the queryset
// and Items receives the scanned models.
type BatchQuery[T any] struct {
	Query *QuerySet[T]
	Items []T
}

// NewBatchQuery wraps a queryset as a batch result destination.
func NewBatchQuery[T any](qs *QuerySet[T]) *BatchQuery[T] {
	return &BatchQuery[T]{Query: qs}
}

// BatchItem is implemented by *BatchQuery[T]. It is a sealed interface; use
// BatchQuery values rather than implementing it directly.
type BatchItem interface {
	batchOperation() (*batchOperation, error)
}

type batchOperation struct {
	alias     string
	statement *query.Select
	scan      func(db.Rows) error
	after     func(context.Context) error
}

type ormBatchQuerier interface {
	QueryBatch(context.Context, []postgres.BatchQuery) ([]db.Rows, error)
}

func (item *BatchQuery[T]) batchOperation() (*batchOperation, error) {
	if item == nil || item.Query == nil {
		return nil, errors.New("foundry: BatchQuery has no QuerySet")
	}
	qs := item.Query
	if qs.err != nil {
		return nil, qs.err
	}
	if qs == nil || qs.meta == nil {
		return nil, errors.New("foundry: BatchQuery has an invalid QuerySet")
	}
	fields := qs.meta.Fields
	if len(qs.only) > 0 {
		fields = qs.only
	}
	plans, joins, relatedColumns, err := qs.relationPlans()
	if err != nil {
		return nil, err
	}
	statement := qs.selectStatement(fields)
	statement.Joins = append(statement.Joins, joins...)
	statement.Columns = append(statement.Columns, relatedColumns...)
	alias := qs.alias
	if alias == "" {
		alias = "default"
	}
	operation := &batchOperation{
		alias:     alias,
		statement: statement,
		scan: func(rows db.Rows) error {
			items, err := qs.scanResultRows(rows, fields, plans)
			if err != nil {
				return err
			}
			item.Items = items
			return nil
		},
		after: func(ctx context.Context) error {
			if len(qs.selectRelated) > 0 {
				if err := qs.loadSelectRelated(ctx, item.Items); err != nil {
					return err
				}
			}
			if len(qs.prefetchNames) > 0 {
				if err := qs.prefetch(ctx, item.Items); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return operation, nil
}

// Batch executes several QuerySet operations on the same database alias using
// one PostgreSQL QueryBatch round trip when possible, falling back to
// sequential execution on SQLite, MySQL, transactions and single-item groups.
// A batch is not an implicit transaction; wrap the call in Atomic when
// atomicity is required.
func Batch(ctx context.Context, items ...BatchItem) error {
	if len(items) == 0 {
		return nil
	}
	operations := make([]*batchOperation, len(items))
	for i, item := range items {
		if item == nil {
			return fmt.Errorf("foundry: Batch item %d is nil", i)
		}
		operation, err := item.batchOperation()
		if err != nil {
			return err
		}
		operations[i] = operation
	}
	type group struct {
		alias      string
		operations []*batchOperation
	}
	groups := make(map[string]*group)
	var order []string
	for _, operation := range operations {
		entry := groups[operation.alias]
		if entry == nil {
			entry = &group{alias: operation.alias}
			groups[operation.alias] = entry
			order = append(order, operation.alias)
		}
		entry.operations = append(entry.operations, operation)
	}
	for _, alias := range order {
		entry := groups[alias]
		connection, err := database(ctx, alias)
		if err != nil {
			return err
		}
		if batcher, ok := connection.(ormBatchQuerier); ok && len(entry.operations) > 1 {
			queries := make([]postgres.BatchQuery, len(entry.operations))
			for i, operation := range entry.operations {
				sql, args, compileErr := query.Compile(connection.Dialect(), operation.statement)
				if compileErr != nil {
					return compileErr
				}
				queries[i] = postgres.BatchQuery{SQL: sql, Args: args}
			}
			rows, err := batcher.QueryBatch(ctx, queries)
			if err != nil {
				return err
			}
			for i, operation := range entry.operations {
				if i < len(rows) {
					scanErr := operation.scan(rows[i])
					_ = rows[i].Close()
					if scanErr != nil {
						for j := i + 1; j < len(rows); j++ {
							if rows[j] != nil {
								_ = rows[j].Close()
							}
						}
						return scanErr
					}
				}
			}
		} else {
			for _, operation := range entry.operations {
				rows, err := runSelect(ctx, connection, operation.statement)
				if err != nil {
					return err
				}
				scanErr := operation.scan(rows)
				_ = rows.Close()
				if scanErr != nil {
					return scanErr
				}
			}
		}
		for _, operation := range entry.operations {
			if err := operation.after(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// Pluck extracts one column from a QuerySet into a typed slice. It is a
// convenience wrapper around ValuesList for page headers, IDs and lightweight
// projections.
func Pluck[V any](ctx context.Context, qs any, column string) ([]V, error) {
	valuer, ok := qs.(interface {
		pluckValues(context.Context, string) ([]any, error)
	})
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: Pluck requires a QuerySet")
	}
	values, err := valuer.pluckValues(ctx, column)
	if err != nil {
		return nil, err
	}
	out := make([]V, len(values))
	for i, raw := range values {
		if err := db.AssignOne(&out[i], raw); err != nil {
			var zero V
			return nil, fmt.Errorf("foundry: Pluck column %q row %d into %s: %w", column, i, reflect.TypeOf(zero), err)
		}
	}
	return out, nil
}

func (qs *QuerySet[T]) pluckValues(ctx context.Context, column string) ([]any, error) {
	rows, err := qs.ValuesList(ctx, column)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(rows))
	for i, row := range rows {
		if len(row) > 0 {
			out[i] = row[0]
		}
	}
	return out, nil
}
