package orm

import (
	"context"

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
