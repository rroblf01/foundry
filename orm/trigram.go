package orm

import (
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// TrigramSimilar matches a text field with PostgreSQL pg_trgm's % operator.
//
//	Objects[Post]().FilterQ(orm.TrigramSimilar("Title", "django"))
func TrigramSimilar(field, term string) *QExpr {
	return Q(field+"__trigram_similar", term)
}

// TrigramWordSimilar matches with pg_trgm's <% word-similarity operator.
func TrigramWordSimilar(field, term string) *QExpr {
	return Q(field+"__trigram_word_similar", term)
}

// TrigramStrictWordSimilar matches with pg_trgm's <<% operator.
func TrigramStrictWordSimilar(field, term string) *QExpr {
	return Q(field+"__trigram_strict_word_similar", term)
}

// TrigramDistance orders or annotates by pg_trgm's <-> distance.
func TrigramDistance(field, term string) Expr {
	return trigramExpr{field: field, term: term, kind: "distance"}
}

// Similarity builds the pg_trgm similarity(field, term) expression.
func Similarity(field, term string) Expr {
	return trigramExpr{field: field, term: term, kind: "similarity"}
}

// WordSimilarity builds the pg_trgm word_similarity(field, term) expression.
func WordSimilarity(field, term string) Expr {
	return trigramExpr{field: field, term: term, kind: "word_similarity"}
}

// StrictWordSimilarity builds the pg_trgm strict_word_similarity expression.
func StrictWordSimilarity(field, term string) Expr {
	return trigramExpr{field: field, term: term, kind: "strict_word_similarity"}
}

type trigramExpr struct {
	field string
	term  string
	kind  string
}

func (t trigramExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	field := meta.FieldFor(t.field)
	if field == nil {
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", meta.GoType.Name(), t.field)
	}
	column := query.Column{Name: field.Column}
	value := query.Value{V: t.term}
	switch t.kind {
	case "distance":
		return query.Bin{Op: "<->", Left: column, Right: value}, nil
	case "similarity":
		return query.Func{Name: "similarity", Args: []query.Expr{column, value}}, nil
	case "word_similarity":
		return query.Func{Name: "word_similarity", Args: []query.Expr{column, value}}, nil
	case "strict_word_similarity":
		return query.Func{Name: "strict_word_similarity", Args: []query.Expr{column, value}}, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: unknown trigram expression %q", t.kind)
}
