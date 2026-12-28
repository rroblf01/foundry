package orm

import (
	"context"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Related returns the queryset of T rows whose foreign key points at parent.
// relatedName selects a specific relation; empty accepts the first relation
// targeting the parent type.
func Related[T any](ctx context.Context, parent any, relatedName string) (*QuerySet[T], error) {
	parentValue, parentMeta, err := valueAndMeta(parent)
	if err != nil {
		return nil, err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	for _, field := range targetMeta.Fields {
		if field.Relation != ForeignKey && field.Relation != OneToOne {
			continue
		}
		if field.Target != parentMeta.GoType {
			continue
		}
		if relatedName != "" && field.RelatedName != relatedName {
			continue
		}
		keys := parentMeta.pkValues(parentValue)
		if len(keys) == 0 {
			return nil, errs.ImproperlyConfigured("foundry: reverse relations require a primary key")
		}
		if len(keys) == 1 {
			return Objects[T]().Filter(field.GoName, keys[0]), nil
		}
		return Objects[T]().Filter(field.GoName, keys), nil
	}
	return nil, errs.ImproperlyConfigured(
		"foundry: %s has no reverse relation %q to %s",
		targetMeta.GoType.Name(), relatedName, parentMeta.GoType.Name())
}

// RelatedAll is Related followed by All.
func RelatedAll[T any](ctx context.Context, parent any, relatedName string) ([]T, error) {
	qs, err := Related[T](ctx, parent, relatedName)
	if err != nil {
		return nil, err
	}
	return qs.All(ctx)
}

// RelatedM2M returns the queryset of T rows linked to parent through a
// many-to-many relation defined on T. relatedName matches the relation's
// related_name or Go field name; empty accepts the first relation targeting
// the parent type.
func RelatedM2M[T any](ctx context.Context, parent any, relatedName string) (*QuerySet[T], error) {
	parentValue, parentMeta, err := valueAndMeta(parent)
	if err != nil {
		return nil, err
	}
	targetMeta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	if err := targetMeta.requireSingleIntPK("many-to-many reverse relations"); err != nil {
		return nil, err
	}
	if err := parentMeta.requireSingleIntPK("many-to-many reverse relations"); err != nil {
		return nil, err
	}
	for _, field := range targetMeta.M2M {
		if field.Target != parentMeta.GoType {
			continue
		}
		if relatedName != "" && field.RelatedName != relatedName && field.GoName != relatedName {
			continue
		}
		if field.Through == "" || field.OwnerColumn == "" || field.TargetColumn == "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: many-to-many relation %s.%s has no join table metadata",
				targetMeta.GoType.Name(), field.GoName)
		}
		keys := parentMeta.pkValues(parentValue)
		connection, err := database(ctx, "")
		if err != nil {
			return nil, err
		}
		statement := &query.Select{
			Columns: []query.SelectColumn{{Expr: query.Column{Name: field.OwnerColumn}}},
			From:    query.Table{Name: field.Through},
			Where: query.Cmp{
				Op:    "=",
				Left:  query.Column{Name: field.TargetColumn},
				Right: query.Value{V: keys[0]},
			},
		}
		rows, err := runSelect(ctx, connection, statement)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return Objects[T]().Filter(targetMeta.PK[0].GoName+"__in", ids), nil
	}
	return nil, errs.ImproperlyConfigured(
		"foundry: %s has no many-to-many reverse relation %q to %s",
		targetMeta.GoType.Name(), relatedName, parentMeta.GoType.Name())
}

// RelatedM2MAll is RelatedM2M followed by All.
func RelatedM2MAll[T any](ctx context.Context, parent any, relatedName string) ([]T, error) {
	qs, err := RelatedM2M[T](ctx, parent, relatedName)
	if err != nil {
		return nil, err
	}
	return qs.All(ctx)
}

// PrefetchReverse loads reverse foreign-key children for a batch of parents in
// one query and groups them by parent primary key. relatedName may be the
// ForeignKey's related_name, its Go field name, or empty to pick the first
// relation targeting the parent type. Parents must have a single integer
// primary key.
func PrefetchReverse[Child any](ctx context.Context, parents any, relatedName string) (map[int64][]Child, error) {
	parentSlice := reflect.ValueOf(parents)
	for parentSlice.Kind() == reflect.Pointer {
		if parentSlice.IsNil() {
			return nil, errs.ImproperlyConfigured("foundry: PrefetchReverse needs a parent slice")
		}
		parentSlice = parentSlice.Elem()
	}
	if parentSlice.Kind() != reflect.Slice && parentSlice.Kind() != reflect.Array {
		return nil, errs.ImproperlyConfigured("foundry: PrefetchReverse needs a parent slice")
	}
	elementType := parentSlice.Type().Elem()
	for elementType.Kind() == reflect.Pointer {
		elementType = elementType.Elem()
	}
	parentMeta, err := metaForType(elementType)
	if err != nil {
		return nil, err
	}
	if err := parentMeta.requireSingleIntPK("reverse prefetching"); err != nil {
		return nil, err
	}
	childMeta, err := metaFor[Child]()
	if err != nil {
		return nil, err
	}
	var relation *Field
	for _, field := range childMeta.Fields {
		if field.Relation != ForeignKey && field.Relation != OneToOne {
			continue
		}
		if field.Target != parentMeta.GoType {
			continue
		}
		if relatedName != "" && field.RelatedName != relatedName && !strings.EqualFold(field.GoName, relatedName) {
			continue
		}
		relation = field
		break
	}
	if relation == nil {
		return nil, errs.ImproperlyConfigured(
			"foundry: %s has no reverse relation %q to %s",
			childMeta.GoType.Name(), relatedName, parentMeta.GoType.Name())
	}
	result := make(map[int64][]Child, parentSlice.Len())
	parentIDs := make([]any, 0, parentSlice.Len())
	seen := make(map[int64]bool, parentSlice.Len())
	for i := 0; i < parentSlice.Len(); i++ {
		value := parentSlice.Index(i)
		for value.Kind() == reflect.Pointer {
			if value.IsNil() {
				value = reflect.Value{}
				break
			}
			value = value.Elem()
		}
		if !value.IsValid() {
			continue
		}
		id := parentMeta.pkValueInt64(value)
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		parentIDs = append(parentIDs, id)
		result[id] = nil
	}
	if len(parentIDs) == 0 {
		return result, nil
	}
	children, err := Objects[Child]().Filter(relation.GoName+"__in", parentIDs).All(ctx)
	if err != nil {
		return nil, err
	}
	for i := range children {
		childValue := reflect.ValueOf(&children[i]).Elem()
		fk := fieldAt(childValue, relation.Index)
		idField := fk.FieldByName("ID")
		if !idField.IsValid() {
			continue
		}
		id := idField.Int()
		if seen[id] {
			result[id] = append(result[id], children[i])
		}
	}
	return result, nil
}
