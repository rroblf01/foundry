package orm

import (
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// joinLookup rewrites a positive foreign-key chain such as
// "author__profile__city__name" into INNER JOINs. It returns joined=false when
// the lookup is not a chain that can be represented safely, in which case the
// caller keeps the existing correlated-subquery path.
func (qs *QuerySet[T]) joinLookup(lookup string, value any) (query.Expr, []query.Join, bool, error) {
	parts := strings.Split(lookup, "__")
	if len(parts) < 2 {
		return nil, nil, false, nil
	}
	current := qs.meta
	alias := ""
	index := 0
	// Validate the whole chain before mutating join state: nested lookups
	// through composite relations are not representable as simple joins.
	probe := qs.meta
	for i := 0; i < len(parts)-1; i++ {
		field := probe.FieldFor(parts[i])
		if field == nil || (field.Relation != ForeignKey && field.Relation != OneToOne) || isLookupOperator(parts[i+1]) {
			break
		}
		target, err := metaForType(field.Target)
		if err != nil {
			return nil, nil, false, err
		}
		if len(target.PK) > 1 {
			return nil, nil, false, nil
		}
		probe = target
	}
	var joins []query.Join
	for index < len(parts)-1 {
		field := current.FieldFor(parts[index])
		if field == nil {
			return nil, nil, false, nil
		}
		if field.Relation != ForeignKey && field.Relation != OneToOne {
			break
		}
		if isLookupOperator(parts[index+1]) {
			return nil, nil, false, nil
		}
		target, err := metaForType(field.Target)
		if err != nil {
			return nil, nil, false, err
		}
		path := strings.Join(parts[:index+1], "__")
		nextAlias, exists := qs.joinAliases[path]
		if !exists {
			nextAlias = fmt.Sprintf("fj%d", qs.joinSeq)
			qs.joinSeq++
			if qs.joinAliases == nil {
				qs.joinAliases = make(map[string]string)
			}
			qs.joinAliases[path] = nextAlias
			if len(target.PK) == 0 {
				return nil, nil, false, fmt.Errorf("foundry: %s has no primary key", target.GoType.Name())
			}
			joins = append(joins, query.Join{
				Type:  query.InnerJoin,
				Table: query.Table{Name: target.Table, Alias: nextAlias},
				On: query.Cmp{
					Op:    "=",
					Left:  query.Column{Table: nextAlias, Name: target.PK[0].Column},
					Right: query.Column{Table: alias, Name: field.Column},
				},
			})
		}
		current = target
		alias = nextAlias
		index++
	}
	if index == 0 || index >= len(parts) {
		return nil, nil, false, nil
	}
	condition, err := current.buildCondition(strings.Join(parts[index:], "__"), value)
	if err != nil {
		return nil, nil, false, err
	}
	return qualify(condition, alias), joins, true, nil
}
