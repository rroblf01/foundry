package orm

import (
	"context"
	"github.com/rroblf01/foundry/errs"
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
		if len(keys) != 1 {
			return nil, errs.ImproperlyConfigured("foundry: reverse relations require a single primary key")
		}
		return Objects[T]().Filter(field.GoName, keys[0]), nil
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
