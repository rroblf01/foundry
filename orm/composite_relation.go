package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// compositeRelation is a multi-column foreign key reachable by name, declared
// as a Constraint with To and Accessor.
type compositeRelation struct {
	target *ModelMeta
	// local[i] references remote[i].
	local, remote []*Field
}

// compositeRelation returns the relation called name, or nil when the model
// declares none.
func (m *ModelMeta) compositeRelation(name string) (*compositeRelation, error) {
	for _, constraint := range m.Constraints {
		if constraint.To == "" || constraint.Accessor != name {
			continue
		}
		label, model, qualified := strings.Cut(constraint.To, ".")
		if !qualified {
			label, model = "", constraint.To
		}
		target := modelMetaByName(model)
		if target == nil || qualified && target.AppLabel != label {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s: relation %q needs the model %q to be registered", m.GoType.Name(), name, constraint.To)
		}
		referenced := constraint.ToFields
		if len(referenced) == 0 {
			referenced = target.pkColumns()
		}
		if len(referenced) != len(constraint.Fields) {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s: relation %q has %d fields for %d referenced ones",
				m.GoType.Name(), name, len(constraint.Fields), len(referenced))
		}
		relation := &compositeRelation{target: target}
		for i, column := range constraint.Fields {
			local, remote := m.FieldFor(column), target.FieldFor(referenced[i])
			if local == nil || remote == nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s: relation %q references the unknown field %q", m.GoType.Name(), name, referenced[i])
			}
			relation.local = append(relation.local, local)
			relation.remote = append(relation.remote, remote)
		}
		return relation, nil
	}
	return nil, nil
}

// on links the local columns, qualified by source, with those of the target
// under alias.
func (r *compositeRelation) on(alias string, source func(*Field) string) query.Expr {
	conditions := make([]query.Expr, len(r.local))
	for i := range r.local {
		conditions[i] = query.Cmp{Op: "=",
			Left:  query.Column{Table: alias, Name: r.remote[i].Column},
			Right: query.Column{Table: source(r.local[i]), Name: r.local[i].Column},
		}
	}
	return andAll(conditions)
}

// compositeCondition filters m across a composite relation: by the related
// object, by its absence ("isnull") or by one of its lookups.
func (m *ModelMeta) compositeCondition(relation *compositeRelation, rest []string, value any) (query.Expr, error) {
	table := func(field *Field) string {
		if field.Table != "" {
			return field.Table
		}
		return m.Table
	}
	exists := func(conditions []query.Expr, not bool) (query.Expr, error) {
		alias := relation.target.Table
		from := query.Table{Name: alias}
		if alias == m.Table {
			alias = "cr_self"
			from.Alias = alias
		}
		all := []query.Expr{relation.on(alias, table)}
		for _, condition := range conditions {
			all = append(all, qualify(condition, alias))
		}
		one := int64(1)
		found := query.IsNull{Not: true, Expr: query.ScalarSubquery{Query: &query.Select{
			Columns: []query.SelectColumn{{Expr: query.Value{V: 1}}},
			From:    from, Where: andAll(all), Limit: &one,
		}}}
		if not {
			return query.Not{Expr: found}, nil
		}
		return found, nil
	}
	switch {
	case len(rest) == 0 || len(rest) == 1 && rest[0] == "exact":
		if value == nil {
			return exists(nil, true)
		}
		object := reflect.Indirect(reflect.ValueOf(value))
		if !object.IsValid() || object.Type() != relation.target.GoType {
			return nil, errs.ImproperlyConfigured("foundry: the relation compares with a %s, got %T", relation.target.GoType.Name(), value)
		}
		conditions := make([]query.Expr, len(relation.local))
		for i, local := range relation.local {
			raw, err := relation.target.fieldValue(object, relation.remote[i])
			if err != nil {
				return nil, err
			}
			conditions[i] = query.Cmp{Op: "=", Left: query.Column{Name: local.Column}, Right: query.Value{V: raw}}
		}
		return andAll(conditions), nil
	case len(rest) == 1 && rest[0] == "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		return exists(nil, flag)
	}
	condition, err := relation.target.buildCondition(strings.Join(rest, "__"), value)
	if err != nil {
		return nil, err
	}
	return exists([]query.Expr{condition}, false)
}

// LoadRelated loads the object instance references through the composite
// foreign key named accessor, and ErrDoesNotExist when one of its columns is
// NULL or no row matches.
//
//	order, err := orm.LoadRelated[Order](ctx, &shipment, "order")
func LoadRelated[T any](ctx context.Context, instance any, accessor string) (*T, error) {
	value := reflect.ValueOf(instance)
	if value.Kind() != reflect.Pointer || value.IsNil() || value.Elem().Kind() != reflect.Struct {
		return nil, errs.ImproperlyConfigured("foundry: LoadRelated needs a pointer to a model, got %T", instance)
	}
	meta, err := metaForType(value.Elem().Type())
	if err != nil {
		return nil, err
	}
	relation, err := meta.compositeRelation(accessor)
	if err != nil {
		return nil, err
	}
	target, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	if relation == nil || relation.target != target {
		return nil, errs.ImproperlyConfigured(
			"foundry: %s has no relation %q to %s", meta.GoType.Name(), accessor, target.GoType.Name())
	}
	pairs := make([]any, 0, len(relation.local)*2)
	for i, local := range relation.local {
		raw, err := meta.fieldValue(value.Elem(), local)
		if err != nil {
			return nil, err
		}
		if raw == nil {
			return nil, fmt.Errorf("%w: %s.%s is not set", errs.ErrDoesNotExist, meta.GoType.Name(), accessor)
		}
		pairs = append(pairs, relation.remote[i].GoName, raw)
	}
	return Objects[T]().Get(ctx, pairs...)
}
