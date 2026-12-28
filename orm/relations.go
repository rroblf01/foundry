package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

type relationPlan struct {
	field  *Field
	meta   *ModelMeta
	value  reflect.Value
	alias  string
	parent int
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
	var add func(meta *ModelMeta, path string, parent int) error
	add = func(meta *ModelMeta, path string, parent int) error {
		parts := strings.Split(path, ".")
		current := meta
		parentIndex := parent
		for _, name := range parts {
			field := current.FieldFor(name)
			if field == nil {
				return errs.ImproperlyConfigured(
					"foundry: %s has no field %q in SelectRelated %q", current.GoType.Name(), name, path)
			}
			if field.Relation != ForeignKey && field.Relation != OneToOne {
				return errs.ImproperlyConfigured(
					"foundry: SelectRelated only supports foreign keys, %q is %s", name, field.Relation)
			}
			target, err := metaForType(field.Target)
			if err != nil {
				return err
			}
			if len(target.PK) > 1 {
				// Composite relations are loaded with follow-up queries in
				// loadSelectRelated rather than SQL joins on an encoded key.
				return nil
			}
			alias := fmt.Sprintf("r%d", len(plans))
			parentTable := current.Table
			if parentIndex >= 0 {
				parentTable = plans[parentIndex].alias
			}
			plans = append(plans, relationPlan{
				field: field, meta: target,
				value: reflect.New(target.GoType).Elem(),
				alias: alias, parent: parentIndex,
			})
			joins = append(joins, query.Join{
				Type:  query.LeftJoin,
				Table: query.Table{Name: target.Table, Alias: alias},
				On: query.Cmp{
					Op:    "=",
					Left:  query.Column{Table: alias, Name: target.PK[0].Column},
					Right: query.Column{Table: parentTable, Name: field.Column},
				},
			})
			for _, targetField := range target.Fields {
				columns = append(columns, query.SelectColumn{
					Expr: query.Column{Table: alias, Name: targetField.Column},
				})
			}
			parentIndex = len(plans) - 1
			current = target
		}
		return nil
	}
	for _, name := range qs.selectRelated {
		if err := add(qs.meta, name, -1); err != nil {
			return nil, nil, nil, err
		}
	}
	return plans, joins, columns, nil
}

func (m *ModelMeta) scanJoined(rows db.Rows, value reflect.Value, fields []*Field, plans []relationPlan) error {
	if rawRows, ok := rows.(rawValueRows); ok {
		if values, ok := rawRows.ScanValues(); ok {
			if scanned, err := m.scanJoinedFast(value, fields, plans, values); err != nil {
				return err
			} else if scanned {
				return nil
			}
		}
	}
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
	if err := m.hydrateCompositeRelations(value, fields); err != nil {
		return err
	}
	m.attach(value)
	for index, plan := range plans {
		plan.meta.attach(plan.value)
		if plan.meta.pkIsZeroValue(plan.value) {
			continue // LEFT JOIN with no matching row
		}
		target := value
		if plan.parent >= 0 && plan.parent < index {
			target = plans[plan.parent].value
		}
		fieldAt(target, plan.field.Index).FieldByName("Value").Set(plan.value.Addr())
	}
	return nil
}

// scanJoinedFast scans a joined row directly from raw database values when
// every column uses a supported scalar type. Unsupported columns fall back to
// the generic reflective scanner.
func (m *ModelMeta) scanJoinedFast(value reflect.Value, fields []*Field, plans []relationPlan, values []any) (bool, error) {
	total := len(fields)
	for _, plan := range plans {
		total += len(plan.meta.Fields)
	}
	if len(values) != total {
		return false, nil
	}
	offset := 0
	basePlan := m.scanPlanFor(fields)
	if basePlan == nil || !basePlan.fast {
		return false, nil
	}
	if ok, err := scanFastPlan(value, basePlan, values[:len(fields)]); err != nil {
		return false, err
	} else if !ok {
		return false, nil
	}
	offset += len(fields)
	for i := range plans {
		end := offset + len(plans[i].meta.Fields)
		if end > len(values) {
			return false, nil
		}
		relatedPlan := plans[i].meta.scanPlanFor(plans[i].meta.Fields)
		if relatedPlan == nil || !relatedPlan.fast {
			return false, nil
		}
		if ok, err := scanFastPlan(plans[i].value, relatedPlan, values[offset:end]); err != nil {
			return false, err
		} else if !ok {
			return false, nil
		}
		offset = end
	}
	m.attach(value)
	for index, plan := range plans {
		plan.meta.attach(plan.value)
		if plan.meta.pkIsZeroValue(plan.value) {
			continue
		}
		target := value
		if plan.parent >= 0 && plan.parent < index {
			target = plans[plan.parent].value
		}
		fieldAt(target, plan.field.Index).FieldByName("Value").Set(plan.value.Addr())
	}
	return true, nil
}

// prefetch loads the requested relations for an already fetched batch.
// Independent relations run concurrently with bounded concurrency; each
// relation writes to a different struct field of the cached items.
func (qs *QuerySet[T]) prefetch(ctx context.Context, items []T) error {
	if len(qs.prefetchNames) == 0 || len(items) == 0 {
		return nil
	}
	type prefetchTask struct {
		name  string
		field *Field
	}
	seen := make(map[*Field]bool, len(qs.prefetchNames))
	tasks := make([]prefetchTask, 0, len(qs.prefetchNames))
	for _, name := range qs.prefetchNames {
		field := qs.meta.FieldFor(name)
		if field == nil {
			return errs.ImproperlyConfigured("foundry: %s has no field %q", qs.meta.GoType.Name(), name)
		}
		if field.Relation != ForeignKey && field.Relation != OneToOne && field.Relation != ManyToMany {
			return errs.ImproperlyConfigured(
				"foundry: PrefetchRelated does not support field %q", name)
		}
		if seen[field] {
			continue
		}
		seen[field] = true
		tasks = append(tasks, prefetchTask{name: name, field: field})
	}
	if len(tasks) == 1 {
		task := tasks[0]
		if task.field.Relation == ManyToMany {
			return qs.prefetchManyToMany(ctx, items, task.field)
		}
		return qs.prefetchForeignKey(ctx, items, task.field)
	}
	const maxParallelPrefetch = 4
	sem := make(chan struct{}, maxParallelPrefetch)
	derived, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make([]error, len(tasks))
	var wg sync.WaitGroup
	for i, task := range tasks {
		wg.Add(1)
		go func(index int, task prefetchTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-derived.Done():
				errs[index] = derived.Err()
				return
			}
			var err error
			if task.field.Relation == ManyToMany {
				err = qs.prefetchManyToMany(derived, items, task.field)
			} else {
				err = qs.prefetchForeignKey(derived, items, task.field)
			}
			if err != nil {
				errs[index] = err
				cancel()
			}
		}(i, task)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func (qs *QuerySet[T]) prefetchForeignKey(ctx context.Context, items []T, field *Field) error {
	target, err := metaForType(field.Target)
	if err != nil {
		return err
	}
	if len(target.PK) > 1 {
		for i := range items {
			item := reflect.ValueOf(&items[i]).Elem()
			fk := fieldAt(item, field.Index)
			if err := loadFKValue(ctx, fk); err != nil {
				return err
			}
		}
		return nil
	}
	seen := make(map[any]struct{})
	var ids []any
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		fk := fieldAt(item, field.Index)
		id := fkFieldKey(fk)
		if keyIsZero(id) {
			continue
		}
		id = normalizeKey(id)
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
			Expr:   query.Column{Name: target.PK[0].Column},
			Values: exprsFrom(ids),
		},
	}
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return err
	}
	defer rows.Close()

	byID := make(map[any]reflect.Value, len(ids))
	for rows.Next() {
		item := reflect.New(target.GoType)
		if err := target.scanRow(rows, item.Elem()); err != nil {
			return err
		}
		byID[target.pkComparable(item.Elem())] = item
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		fk := fieldAt(item, field.Index)
		id := normalizeKey(fkFieldKey(fk))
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
	if err := qs.meta.requireSingleIntPK("many-to-many prefetching"); err != nil {
		return err
	}
	if field.Through == "" {
		return errs.ImproperlyConfigured("foundry: relation %q has no join table", field.GoName)
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return err
	}
	ownerIDs := make([]int64, 0, len(items))
	ownerSeen := make(map[int64]bool, len(items))
	for i := range items {
		ownerID := qs.meta.pkValueInt64(reflect.ValueOf(&items[i]).Elem())
		if ownerSeen[ownerID] {
			continue
		}
		ownerSeen[ownerID] = true
		ownerIDs = append(ownerIDs, ownerID)
	}
	links := make(map[int64][]int64, len(ownerIDs))
	targetIDs := make([]int64, 0)
	if len(ownerIDs) > 0 {
		statement := &query.Select{
			Columns: []query.SelectColumn{
				{Expr: query.Column{Table: "j", Name: field.OwnerColumn}},
				{Expr: query.Column{Table: "j", Name: field.TargetColumn}},
			},
			From: query.Table{Name: field.Through, Alias: "j"},
			Where: query.In{
				Expr:   query.Column{Table: "j", Name: field.OwnerColumn},
				Values: exprsFromInt64(ownerIDs),
			},
		}
		rows, err := runSelect(ctx, connection, statement)
		if err != nil {
			return err
		}
		seenTarget := make(map[int64]bool)
		for rows.Next() {
			var ownerID, targetID int64
			if err := rows.Scan(&ownerID, &targetID); err != nil {
				rows.Close()
				return err
			}
			links[ownerID] = append(links[ownerID], targetID)
			if !seenTarget[targetID] {
				seenTarget[targetID] = true
				targetIDs = append(targetIDs, targetID)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	loaded := make(map[int64]reflect.Value, len(targetIDs))
	if len(targetIDs) > 0 {
		columns := make([]query.SelectColumn, 0, len(target.Fields))
		for _, targetField := range target.Fields {
			columns = append(columns, query.SelectColumn{
				Expr: query.Column{Table: "t", Name: targetField.Column},
			})
		}
		statement := &query.Select{
			Columns: columns,
			From:    query.Table{Name: target.Table, Alias: "t"},
			Where: query.In{
				Expr:   query.Column{Table: "t", Name: target.PK[0].Column},
				Values: exprsFromInt64(targetIDs),
			},
		}
		rows, err := runSelect(ctx, connection, statement)
		if err != nil {
			return err
		}
		for rows.Next() {
			item := reflect.New(target.GoType)
			if err := target.scanRow(rows, item.Elem()); err != nil {
				rows.Close()
				return err
			}
			loaded[target.pkValueInt64(item.Elem())] = item.Elem()
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	for i := range items {
		item := reflect.ValueOf(&items[i]).Elem()
		ownerID := qs.meta.pkValueInt64(item)
		ids := links[ownerID]
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		slice := reflect.MakeSlice(reflect.SliceOf(field.Target), 0, len(ids))
		for _, targetID := range ids {
			if value, ok := loaded[targetID]; ok {
				slice = reflect.Append(slice, value)
			}
		}
		fieldAt(item, field.Index).FieldByName("Values").Set(slice)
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

func exprsFromInt64(values []int64) []query.Expr {
	out := make([]query.Expr, len(values))
	for i, value := range values {
		out[i] = query.Value{V: value}
	}
	return out
}

// loadSelectRelated resolves relations that are not loaded by SQL joins,
// notably composite-key foreign keys.
func (qs *QuerySet[T]) loadSelectRelated(ctx context.Context, items []T) error {
	for i := range items {
		value := reflect.ValueOf(&items[i]).Elem()
		for _, path := range qs.selectRelated {
			if err := loadRelationPath(ctx, qs.meta, value, strings.Split(path, ".")); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadRelationPath(ctx context.Context, meta *ModelMeta, value reflect.Value, parts []string) error {
	if len(parts) == 0 {
		return nil
	}
	field := meta.FieldFor(parts[0])
	if field == nil || (field.Relation != ForeignKey && field.Relation != OneToOne) {
		return nil
	}
	fk := fieldAt(value, field.Index)
	targetMeta, err := metaForType(field.Target)
	if err != nil {
		return err
	}
	if fk.FieldByName("Value").IsNil() {
		if err := loadFKValue(ctx, fk); err != nil {
			return err
		}
	}
	loaded := fk.FieldByName("Value")
	if loaded.IsNil() || len(parts) == 1 {
		return nil
	}
	return loadRelationPath(ctx, targetMeta, loaded.Elem(), parts[1:])
}

func loadFKValue(ctx context.Context, fk reflect.Value) error {
	if !fk.IsValid() {
		return nil
	}
	if keysField := fk.FieldByName("Keys"); keysField.IsValid() && keysField.Kind() == reflect.Slice && !keysField.IsNil() && keysField.Len() > 0 {
		// continue
	} else if keyField := fk.FieldByName("Key"); keyField.IsValid() && keyField.Kind() == reflect.Interface && keyField.IsNil() {
		if idField := fk.FieldByName("ID"); !idField.IsValid() || idField.Int() == 0 {
			return nil
		}
	}
	if fk.CanAddr() {
		method := fk.Addr().MethodByName("Get")
		if method.IsValid() {
			result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
			if len(result) == 2 && !result[1].IsNil() {
				err, _ := result[1].Interface().(error)
				if errors.Is(err, errs.ErrDoesNotExist) {
					return nil
				}
				return err
			}
			return nil
		}
	}
	return nil
}
