package orm

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/internal/query"
)

type relationPlan struct {
	field *Field
	meta  *ModelMeta
	value reflect.Value
	alias string
}

func (qs *QuerySet[T]) relationPlans() ([]relationPlan, []query.Join, []query.SelectColumn, error) {
	if len(qs.selectRelated) == 0 {
		return nil, nil, nil, nil
	}
	var (
		plans   []relationPlan
		joins   []query.Join
		columns []query.SelectColumn
	)
	for i, name := range qs.selectRelated {
		field := qs.meta.FieldFor(name)
		if field == nil {
			return nil, nil, nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q", qs.meta.GoType.Name(), name)
		}
		if field.Relation != ForeignKey && field.Relation != OneToOne {
			return nil, nil, nil, errs.ImproperlyConfigured(
				"foundry: SelectRelated only supports foreign keys, %q is %s", name, field.Relation)
		}
		target, err := metaForType(field.Target)
		if err != nil {
			return nil, nil, nil, err
		}
		alias := fmt.Sprintf("r%d", i)
		plans = append(plans, relationPlan{
			field: field,
			meta:  target,
			value: reflect.New(target.GoType).Elem(),
			alias: alias,
		})
		joins = append(joins, query.Join{
			Type:  query.LeftJoin,
			Table: query.Table{Name: target.Table, Alias: alias},
			On: query.Cmp{
				Op:    "=",
				Left:  query.Column{Table: alias, Name: target.PK.Column},
				Right: query.Column{Table: qs.meta.Table, Name: field.Column},
			},
		})
		for _, targetField := range target.Fields {
			columns = append(columns, query.SelectColumn{
				Expr: query.Column{Table: alias, Name: targetField.Column},
			})
		}
	}
	return plans, joins, columns, nil
}

func (m *ModelMeta) scanJoined(rows db.Rows, value reflect.Value, fields []*Field, plans []relationPlan) error {
	destinations, jsonTargets, err := m.scanDestinations(value, fields)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		relatedDestinations, relatedJSON, err := plan.meta.scanDestinations(plan.value, plan.meta.Fields)
		if err != nil {
			return err
		}
		destinations = append(destinations, relatedDestinations...)
		jsonTargets = append(jsonTargets, relatedJSON...)
	}
	if err := rows.Scan(destinations...); err != nil {
		return err
	}
	for _, target := range jsonTargets {
		if err := target.apply(); err != nil {
			return err
		}
	}
	m.attach(value)
	for _, plan := range plans {
		plan.meta.attach(plan.value)
		if plan.value.FieldByIndex(plan.meta.PK.Index).Int() == 0 {
			continue // LEFT JOIN with no matching row
		}
		value.FieldByIndex(plan.field.Index).FieldByName("Value").Set(plan.value.Addr())
	}
	return nil
}

// prefetch loads the requested relations for an already fetched batch.
func (qs *QuerySet[T]) prefetch(ctx context.Context, items []T) error {
	for _, name := range qs.prefetchNames {
		field := qs.meta.FieldFor(name)
		if field == nil {
			return errs.ImproperlyConfigured("foundry: %s has no field %q", qs.meta.GoType.Name(), name)
		}
		switch field.Relation {
		case ForeignKey, OneToOne:
			if err := qs.prefetchForeignKey(ctx, items, field); err != nil {
				return err
			}
		case ManyToMany:
			if err := qs.prefetchManyToMany(ctx, items, field); err != nil {
				return err
			}
		default:
			return errs.ImproperlyConfigured(
				"foundry: PrefetchRelated does not support field %q", name)
		}
	}
	return nil
}

func (qs *QuerySet[T]) prefetchForeignKey(ctx context.Context, items []T, field *Field) error {
	target, err := metaForType(field.Target)
	if err != nil {
		return err
	}
	seen := make(map[int64]struct{})
	var ids []any
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		id := item.FieldByIndex(field.Index).FieldByName("ID").Int()
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return err
	}
	columns := make([]query.SelectColumn, 0, len(target.Fields))
	for _, targetField := range target.Fields {
		columns = append(columns, query.SelectColumn{Expr: query.Column{Name: targetField.Column}})
	}
	statement := &query.Select{
		Columns: columns,
		From:    query.Table{Name: target.Table},
		Where: query.In{
			Expr:   query.Column{Name: target.PK.Column},
			Values: exprsFrom(ids),
		},
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	rows, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	byID := make(map[int64]reflect.Value, len(ids))
	for rows.Next() {
		item := reflect.New(target.GoType)
		if err := target.scanRow(rows, item.Elem()); err != nil {
			return err
		}
		byID[item.Elem().FieldByIndex(target.PK.Index).Int()] = item
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		fk := item.FieldByIndex(field.Index)
		id := fk.FieldByName("ID").Int()
		if targetValue, ok := byID[id]; ok {
			fk.FieldByName("Value").Set(targetValue)
		}
	}
	return nil
}

func (qs *QuerySet[T]) prefetchManyToMany(ctx context.Context, items []T, field *Field) error {
	target, err := metaForType(field.Target)
	if err != nil {
		return err
	}
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		ownerID := item.FieldByIndex(qs.meta.PK.Index).Int()
		loaded, err := m2mLoad(ctx, field, ownerID, target)
		if err != nil {
			return err
		}
		slice := reflect.MakeSlice(reflect.SliceOf(field.Target), 0, len(loaded))
		for _, value := range loaded {
			slice = reflect.Append(slice, value)
		}
		item.FieldByIndex(field.Index).FieldByName("Values").Set(slice)
	}
	return nil
}

func exprsFrom(values []any) []query.Expr {
	out := make([]query.Expr, len(values))
	for i, value := range values {
		out[i] = query.Value{V: value}
	}
	return out
}
