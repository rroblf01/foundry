package orm

import (
	"context"
	"reflect"
	"slices"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// PrefetchSpec is one custom prefetch, built by Prefetch.
type PrefetchSpec struct {
	relation string
	toAttr   string
	run      func(ctx context.Context, alias string, meta *ModelMeta, parents []reflect.Value) error
}

// Prefetch loads a reverse or many-to-many relation with its own queryset into
// the slice field toAttr, like Django's Prefetch(relation, queryset, to_attr).
// Declare that field with `foundry:"-"`:
//
//	type Author struct {
//		orm.Model
//		Recent []Book `foundry:"-"`
//	}
//
//	orm.Objects[Author]().PrefetchWith(
//		orm.Prefetch("books", orm.Objects[Book]().OrderBy("-year"), "Recent"))
//
// A nil queryset loads every related row. The queryset may prefetch further
// relations of its own.
func Prefetch[R any](relation string, queryset *QuerySet[R], toAttr string) PrefetchSpec {
	if queryset == nil {
		queryset = Objects[R]()
	}
	spec := PrefetchSpec{relation: relation, toAttr: toAttr}
	spec.run = func(ctx context.Context, alias string, meta *ModelMeta, parents []reflect.Value) error {
		scoped := queryset
		// Related rows come from the parents' database unless told otherwise.
		if scoped.alias == "" && alias != "" {
			scoped = scoped.Using(alias)
		}
		return prefetchInto(ctx, meta, parents, relation, toAttr, scoped)
	}
	return spec
}

// PrefetchWith adds custom prefetches.
func (qs *QuerySet[T]) PrefetchWith(specs ...PrefetchSpec) *QuerySet[T] {
	next := qs.Clone()
	next.prefetches = appendCopy(next.prefetches, specs...)
	return next
}

func (qs *QuerySet[T]) runPrefetches(ctx context.Context, items []T) error {
	if len(items) == 0 {
		return nil
	}
	parents := make([]reflect.Value, len(items))
	for i := range items {
		parents[i] = reflect.ValueOf(&items[i]).Elem()
	}
	for _, spec := range qs.prefetches {
		if spec.run == nil {
			return errs.ImproperlyConfigured("foundry: build prefetches with orm.Prefetch")
		}
		if err := spec.run(ctx, qs.alias, qs.meta, parents); err != nil {
			return err
		}
	}
	return nil
}

func prefetchInto[R any](ctx context.Context, meta *ModelMeta, parents []reflect.Value, relation, toAttr string, queryset *QuerySet[R]) error {
	if queryset.err != nil {
		return queryset.err
	}
	if queryset.sliced() {
		return errs.ImproperlyConfigured("foundry: a prefetch queryset cannot be sliced")
	}
	if len(meta.PK) != 1 {
		return errs.ImproperlyConfigured("foundry: Prefetch needs a single-column primary key")
	}
	target := parents[0].FieldByName(toAttr)
	if !target.IsValid() || !target.CanSet() || target.Type() != reflect.TypeFor[[]R]() {
		return errs.ImproperlyConfigured("foundry: %s needs an exported field %s of type []%s",
			meta.GoType.Name(), toAttr, reflect.TypeFor[R]().Name())
	}
	related := queryset.meta

	// The relation is either a many-to-many field of this model or the reverse
	// side of a relation declared on the queryset's model.
	var through *Field
	var near, far string
	var link *Field
	if field := meta.FieldFor(relation); field != nil && field.Relation == ManyToMany {
		if field.Target != related.GoType {
			return errs.ImproperlyConfigured("foundry: relation %q does not point at %s", relation, related.GoType.Name())
		}
		through, near, far = field, field.OwnerColumn, field.TargetColumn
	} else {
		child, field, err := meta.reverseRelation(relation)
		if err != nil {
			return err
		}
		if field == nil || child != related {
			return errs.ImproperlyConfigured("foundry: %s has no relation %q to %s",
				meta.GoType.Name(), relation, related.GoType.Name())
		}
		if field.Relation == ManyToMany {
			through, near, far = field, field.TargetColumn, field.OwnerColumn
		} else {
			link = field
		}
	}

	key := func(value any) any { return normalizeKey(value) }
	parentKeys := make([]any, len(parents))
	seen := make(map[any]bool, len(parents))
	var ids []any
	for i, parent := range parents {
		parentKeys[i] = key(fieldAt(parent, meta.PK[0].Index).Interface())
		if !seen[parentKeys[i]] {
			seen[parentKeys[i]] = true
			ids = append(ids, parentKeys[i])
		}
	}

	// owners maps a related primary key to the parents linked to it.
	var owners map[any][]any
	scoped := queryset
	if through != nil {
		if len(related.PK) != 1 {
			return errs.ImproperlyConfigured("foundry: Prefetch needs a single-column primary key")
		}
		values := make([]query.Expr, len(ids))
		for i, id := range ids {
			values[i] = query.Value{V: id}
		}
		connection, err := database(ctx, queryset.alias)
		if err != nil {
			return err
		}
		rows, err := runSelect(ctx, connection, &query.Select{
			Columns: []query.SelectColumn{
				{Expr: query.Column{Table: through.Through, Name: near}},
				{Expr: query.Column{Table: through.Through, Name: far}},
			},
			From:  query.Table{Name: through.Through},
			Where: query.In{Expr: query.Column{Table: through.Through, Name: near}, Values: values},
		})
		if err != nil {
			return err
		}
		owners = make(map[any][]any)
		var targets []any
		for rows.Next() {
			var owner, other int64
			if err := rows.Scan(&owner, &other); err != nil {
				_ = rows.Close()
				return err
			}
			if _, ok := owners[key(other)]; !ok {
				targets = append(targets, other)
			}
			owners[key(other)] = append(owners[key(other)], key(owner))
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		scoped = queryset.Filter("pk__in", targets)
	} else {
		scoped = queryset.Filter(link.GoName+"__in", ids)
	}

	// Only() and Defer() must not drop the columns that link the rows back.
	if len(scoped.only) > 0 {
		needed := append([]*Field(nil), related.PK...)
		if link != nil {
			needed = append(needed, link)
		}
		fields := scoped.only
		for _, field := range needed {
			if !slices.Contains(fields, field) {
				fields = appendCopy(fields, field)
			}
		}
		scoped = scoped.Clone()
		scoped.only = fields
	}

	found, err := scoped.All(ctx)
	if err != nil {
		return err
	}
	grouped := make(map[any][]R, len(ids))
	for i := range found {
		child := reflect.ValueOf(&found[i]).Elem()
		if through != nil {
			for _, owner := range owners[key(fieldAt(child, related.PK[0].Index).Interface())] {
				grouped[owner] = append(grouped[owner], found[i])
			}
			continue
		}
		owner := key(fkFieldKey(fieldAt(child, link.Index)))
		grouped[owner] = append(grouped[owner], found[i])
	}
	for i, parent := range parents {
		items := grouped[parentKeys[i]]
		if items == nil {
			items = []R{}
		}
		parent.FieldByName(toAttr).Set(reflect.ValueOf(items))
	}
	return nil
}
