package orm

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// pathJoins collects the LEFT JOINs needed to project, order or aggregate
// columns of related models, such as "author__name". Equal prefixes share a
// join.
type pathJoins struct {
	joins   []query.Join
	aliases map[string]string
	prefix  string
}

func (p pathJoins) clone() pathJoins {
	return pathJoins{joins: slices.Clip(p.joins), aliases: maps.Clone(p.aliases), prefix: p.prefix}
}

// alias returns the alias joined for path, calling add once to create it.
func (p *pathJoins) alias(path string, add func(alias string)) string {
	if alias, ok := p.aliases[path]; ok {
		return alias
	}
	alias := fmt.Sprintf("%s%d", p.prefix, len(p.aliases))
	if p.aliases == nil {
		p.aliases = make(map[string]string)
	}
	p.aliases[path] = alias
	add(alias)
	return alias
}

func (p *pathJoins) leftJoin(table, alias, leftColumn, rightTable, rightColumn string) {
	p.joins = append(p.joins, query.Join{
		Type:  query.LeftJoin,
		Table: query.Table{Name: table, Alias: alias},
		On: query.Cmp{
			Op:    "=",
			Left:  query.Column{Table: alias, Name: leftColumn},
			Right: query.Column{Table: rightTable, Name: rightColumn},
		},
	})
}

// resolvePath resolves a "__" separated path through forward and reverse
// relations to a qualified column, registering the joins it needs. A path
// ending on a to-many relation resolves to the related primary key.
func (m *ModelMeta) resolvePath(path string, joins *pathJoins) (query.Column, *Field, error) {
	parts := strings.Split(path, "__")
	current, alias := m, ""
	fail := func(format string, args ...any) (query.Column, *Field, error) {
		return query.Column{}, nil, errs.ImproperlyConfigured("foundry: "+format, args...)
	}
	// source names the table of one of current's columns.
	source := func(field *Field) string {
		switch {
		case alias != "":
			return alias
		case field.Table != "":
			return field.Table
		}
		return current.Table
	}
	single := func(model *ModelMeta) error {
		if len(model.PK) != 1 {
			return errs.ImproperlyConfigured(
				"foundry: %q needs a single-column primary key on %s", path, model.GoType.Name())
		}
		if model != m && model.Parent != nil {
			return errs.ImproperlyConfigured(
				"foundry: %q cannot traverse the multi-table model %s", path, model.GoType.Name())
		}
		return nil
	}
	for i, part := range parts {
		last := i == len(parts)-1
		step := strings.Join(parts[:i+1], "__")
		field := current.FieldFor(part)
		if field == nil && part == "pk" && len(current.PK) == 1 {
			field = current.PK[0]
		}
		switch {
		case field != nil && (field.Relation == ForeignKey || field.Relation == OneToOne):
			if last {
				return query.Column{Table: source(field), Name: field.Column}, field, nil
			}
			target, err := metaForType(field.Target)
			if err != nil {
				return query.Column{}, nil, err
			}
			// "author__pk" reads the foreign key column without a join.
			if i == len(parts)-2 && len(target.PK) == 1 && (parts[i+1] == "pk" || target.FieldFor(parts[i+1]) == target.PK[0]) {
				return query.Column{Table: source(field), Name: field.Column}, field, nil
			}
			if err := single(target); err != nil {
				return query.Column{}, nil, err
			}
			from := source(field)
			alias = joins.alias(step, func(next string) {
				joins.leftJoin(target.Table, next, target.PK[0].Column, from, field.Column)
			})
			current = target
		case field != nil && field.Relation == ManyToMany:
			target, err := metaForType(field.Target)
			if err != nil {
				return query.Column{}, nil, err
			}
			if err := single(current); err != nil {
				return query.Column{}, nil, err
			}
			if err := single(target); err != nil {
				return query.Column{}, nil, err
			}
			from := source(current.PK[0])
			link := joins.alias(step+"~", func(next string) {
				joins.leftJoin(field.Through, next, field.OwnerColumn, from, current.PK[0].Column)
			})
			alias = joins.alias(step, func(next string) {
				joins.leftJoin(target.Table, next, target.PK[0].Column, link, field.TargetColumn)
			})
			current = target
			if last {
				return query.Column{Table: alias, Name: target.PK[0].Column}, target.PK[0], nil
			}
		case field != nil:
			if !last {
				return fail("%q: %s.%s is not a relation", path, current.GoType.Name(), field.GoName)
			}
			return query.Column{Table: source(field), Name: field.Column}, field, nil
		default:
			composite, err := current.compositeRelation(part)
			if err != nil {
				return query.Column{}, nil, err
			}
			if composite != nil {
				target := composite.target
				if target != m && target.Parent != nil {
					return fail("%q cannot traverse the multi-table model %s", path, target.GoType.Name())
				}
				alias = joins.alias(step, func(next string) {
					joins.joins = append(joins.joins, query.Join{
						Type:  query.LeftJoin,
						Table: query.Table{Name: target.Table, Alias: next},
						On:    composite.on(next, source),
					})
				})
				current = target
				if last {
					if len(target.PK) != 1 {
						return fail("%q ends on a relation with a composite key: name one of its fields", path)
					}
					return query.Column{Table: alias, Name: target.PK[0].Column}, target.PK[0], nil
				}
				continue
			}
			owner, reverse, err := current.reverseRelation(part)
			if err != nil {
				return query.Column{}, nil, err
			}
			if reverse == nil {
				return fail("%s has no field %q", current.GoType.Name(), part)
			}
			if err := single(current); err != nil {
				return query.Column{}, nil, err
			}
			if err := single(owner); err != nil {
				return query.Column{}, nil, err
			}
			from := source(current.PK[0])
			if reverse.Relation == ManyToMany {
				link := joins.alias(step+"~", func(next string) {
					joins.leftJoin(reverse.Through, next, reverse.TargetColumn, from, current.PK[0].Column)
				})
				alias = joins.alias(step, func(next string) {
					joins.leftJoin(owner.Table, next, owner.PK[0].Column, link, reverse.OwnerColumn)
				})
			} else {
				alias = joins.alias(step, func(next string) {
					joins.leftJoin(owner.Table, next, reverse.Column, from, current.PK[0].Column)
				})
			}
			current = owner
			if last {
				return query.Column{Table: alias, Name: owner.PK[0].Column}, owner.PK[0], nil
			}
		}
	}
	return fail("empty field path")
}

// refExpr resolves the name of an F reference. A column of the model is read
// directly; a path through forward relations, such as "author__name", becomes
// a correlated subquery, which is NULL when a key on the way is NULL.
func (m *ModelMeta) refExpr(name string) (query.Expr, error) {
	column, local := m.Column(name)
	if local == nil {
		return column, nil
	}
	parts := strings.Split(name, "__")
	if len(parts) < 2 {
		return nil, local
	}
	forward := func(model *ModelMeta, part string) (*Field, *ModelMeta) {
		field := model.FieldFor(part)
		if field == nil || (field.Relation != ForeignKey && field.Relation != OneToOne) {
			return nil, nil
		}
		target, err := metaForType(field.Target)
		if err != nil || len(target.PK) != 1 || target.Parent != nil {
			return nil, nil
		}
		return field, target
	}
	field, target := forward(m, parts[0])
	if field == nil {
		return nil, local
	}
	outer := field.Table
	if outer == "" {
		outer = m.Table
	}
	joins := pathJoins{prefix: "fref"}
	root := joins.alias(parts[0], func(string) {})
	correlation := query.Cmp{
		Op:    "=",
		Left:  query.Column{Table: root, Name: target.PK[0].Column},
		Right: query.Column{Table: outer, Name: field.Column},
	}
	current, alias, from := target, root, target.Table
	for i := 1; i < len(parts)-1; i++ {
		link, next := forward(current, parts[i])
		if link == nil {
			return nil, local
		}
		previous := alias
		alias = joins.alias(strings.Join(parts[:i+1], "__"), func(joined string) {
			joins.leftJoin(next.Table, joined, next.PK[0].Column, previous, link.Column)
		})
		current = next
	}
	last := current.FieldFor(parts[len(parts)-1])
	if last == nil && parts[len(parts)-1] == "pk" && len(current.PK) == 1 {
		last = current.PK[0]
	}
	if last == nil || last.Relation == ManyToMany {
		return nil, local
	}
	return query.ScalarSubquery{Query: &query.Select{
		From:    query.Table{Name: from, Alias: root},
		Joins:   joins.joins,
		Columns: []query.SelectColumn{{Expr: query.Column{Table: alias, Name: last.Column}}},
		Where:   correlation,
	}}, nil
}
