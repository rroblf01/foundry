package orm

import (
	"github.com/rroblf01/foundry/v2/db/postgres"
	"github.com/rroblf01/foundry/v2/errs"
	"github.com/rroblf01/foundry/v2/internal/query"
)

// VectorDistance builds a pgvector distance expression:
//
//	Objects[Doc]().OrderByExpr(orm.VectorDistance("Embedding", vector, "cosine"), false)
//
// The metric may be "l2" (default), "cosine" or "inner".
func VectorDistance(field string, vector []float64, metric string) Expr {
	return vectorExpr{field: field, vector: vector, metric: metric}
}

// NearestNeighbors orders by pgvector distance and limits the result.
func (qs *QuerySet[T]) NearestNeighbors(field string, vector []float64, metric string, limit int64) *QuerySet[T] {
	return qs.OrderByExpr(VectorDistance(field, vector, metric), false).Limit(limit)
}

type vectorExpr struct {
	field  string
	vector []float64
	metric string
}

func (v vectorExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	field := meta.FieldFor(v.field)
	if field == nil {
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", meta.GoType.Name(), v.field)
	}
	if field.Type != VectorField {
		return nil, errs.ImproperlyConfigured("foundry: %s.%s is not a VectorField", meta.GoType.Name(), v.field)
	}
	if len(v.vector) == 0 {
		return nil, errs.ImproperlyConfigured("foundry: vector distance needs a non-empty vector")
	}
	operator := "<->"
	switch v.metric {
	case "", "l2":
		operator = "<->"
	case "cosine":
		operator = "<=>"
	case "inner", "ip":
		operator = "<#>"
	default:
		return nil, errs.ImproperlyConfigured("foundry: unknown vector metric %q", v.metric)
	}
	return query.Bin{
		Op:    operator,
		Left:  query.Column{Name: field.Column},
		Right: query.Value{V: postgres.Vector(append([]float64(nil), v.vector...))},
	}, nil
}
