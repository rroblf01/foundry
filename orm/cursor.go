package orm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

const cursorVersion = 1

type cursorTerm struct {
	field  *Field
	column query.Column
	desc   bool
	key    string
}

type cursorCell struct {
	Kind  string    `json:"k"`
	Int   int64     `json:"i,omitempty"`
	Uint  uint64    `json:"u,omitempty"`
	Float float64   `json:"f,omitempty"`
	Text  string    `json:"s,omitempty"`
	Bool  bool      `json:"b,omitempty"`
	Time  time.Time `json:"t,omitempty"`
}

type cursorPayload struct {
	Version int          `json:"v"`
	Order   []string     `json:"o"`
	Values  []cursorCell `json:"a"`
}

// PageByCursor returns one page of results using keyset pagination. after is
// the opaque cursor returned by the previous page (empty for the first page).
// The returned nextCursor is empty on the final page.
//
// Cursor pagination requires a deterministic scalar ordering and is intended
// for non-null fields; the primary key is appended automatically when it is
// not already part of the ordering. Offset, distinct, grouping and set
// operations are not supported.
func (qs *QuerySet[T]) PageByCursor(ctx context.Context, limit int, after string) ([]T, string, error) {
	if qs == nil {
		return nil, "", fmt.Errorf("foundry: PageByCursor on nil queryset")
	}
	if qs.err != nil {
		return nil, "", qs.err
	}
	if limit <= 0 {
		return nil, "", errs.ImproperlyConfigured("foundry: PageByCursor limit must be positive")
	}
	if qs.offset != 0 || qs.distinct || len(qs.groupBy) > 0 || len(qs.groupingSets) > 0 || len(qs.setOps) > 0 {
		return nil, "", errs.ImproperlyConfigured("foundry: PageByCursor does not support offset, distinct, grouping or set operations")
	}
	terms, err := qs.cursorTerms()
	if err != nil {
		return nil, "", err
	}
	cells := make([]cursorCell, len(terms))
	afterPayload, err := decodeCursor(after)
	if err != nil {
		return nil, "", err
	}
	if afterPayload != nil {
		if afterPayload.Version != cursorVersion {
			return nil, "", fmt.Errorf("foundry: unsupported cursor version %d", afterPayload.Version)
		}
		if len(afterPayload.Order) != len(terms) || len(afterPayload.Values) != len(terms) {
			return nil, "", fmt.Errorf("foundry: cursor does not match the queryset ordering")
		}
		for i, term := range terms {
			if afterPayload.Order[i] != term.key {
				return nil, "", fmt.Errorf("foundry: cursor ordering mismatch at %s", term.key)
			}
			cells[i] = afterPayload.Values[i]
		}
	}
	next := qs.Clone()
	next.offset = 0
	next.ordering = make([]query.Order, len(terms))
	for i, term := range terms {
		next.ordering[i] = query.Order{Expr: term.column, Desc: term.desc}
	}
	next.orderingSet = true
	if afterPayload != nil {
		values, err := cursorDBValues(terms, cells)
		if err != nil {
			return nil, "", err
		}
		next.conditions = appendCopy(next.conditions, qs.cursorCondition(terms, values))
	}
	pageLimit := int64(limit + 1)
	next.limit = &pageLimit
	items, err := next.All(ctx)
	if err != nil {
		return nil, "", err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if !hasMore || len(items) == 0 {
		return items, "", nil
	}
	last := &items[len(items)-1]
	values := make([]cursorCell, len(terms))
	for i, term := range terms {
		value, err := cursorValueFromModel(last, term.field)
		if err != nil {
			return nil, "", err
		}
		values[i] = value
	}
	order := make([]string, len(terms))
	for i, term := range terms {
		order[i] = term.key
	}
	encoded, err := encodeCursor(cursorPayload{Version: cursorVersion, Order: order, Values: values})
	if err != nil {
		return nil, "", err
	}
	return items, encoded, nil
}

func (qs *QuerySet[T]) cursorTerms() ([]cursorTerm, error) {
	var orders []query.Order
	switch {
	case qs.orderingSet:
		orders = append([]query.Order(nil), qs.ordering...)
	case len(qs.meta.Ordering) > 0:
		resolved, err := qs.meta.OrderTerms(qs.meta.Ordering)
		if err != nil {
			return nil, err
		}
		orders = resolved
	default:
		orders = qs.meta.defaultPKOrder()
	}
	selected := make(map[string]bool)
	fields := qs.meta.Fields
	if len(qs.only) > 0 {
		fields = qs.only
	}
	for _, field := range fields {
		selected[field.Column] = true
	}
	terms := make([]cursorTerm, 0, len(orders)+len(qs.meta.PK))
	seen := make(map[string]bool)
	addTerm := func(field *Field, desc bool) error {
		if field == nil {
			return errs.ImproperlyConfigured("foundry: %s has an invalid cursor ordering", qs.meta.GoType.Name())
		}
		if field.Relation != "" || field.Type == JSONField || field.Type == RasterField {
			return errs.ImproperlyConfigured("foundry: %s.%s cannot be used for cursor pagination", qs.meta.GoType.Name(), field.GoName)
		}
		if field.Null || (field.GoType != nil && field.GoType.Kind() == reflect.Pointer) {
			return errs.ImproperlyConfigured("foundry: %s.%s is nullable and cannot be used for cursor pagination", qs.meta.GoType.Name(), field.GoName)
		}
		if !selected[field.Column] {
			return errs.ImproperlyConfigured("foundry: %s.%s must be selected for cursor pagination", qs.meta.GoType.Name(), field.GoName)
		}
		if seen[field.Column] {
			return nil
		}
		seen[field.Column] = true
		qualified, ok := qs.meta.qualify(query.Column{Name: field.Column}).(query.Column)
		if !ok {
			qualified = query.Column{Name: field.Column}
		}
		dir := "asc"
		if desc {
			dir = "desc"
		}
		table := qualified.Table
		if table == "" {
			table = qs.meta.Table
		}
		terms = append(terms, cursorTerm{
			field: field, column: qualified, desc: desc,
			key: table + "." + field.Column + ":" + dir,
		})
		return nil
	}
	for _, order := range orders {
		column, ok := order.Expr.(query.Column)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: cursor pagination requires column ordering terms")
		}
		field := qs.meta.FieldFor(column.Name)
		if field == nil {
			return nil, errs.ImproperlyConfigured("foundry: %s has no field for ordering column %q", qs.meta.GoType.Name(), column.Name)
		}
		if err := addTerm(field, order.Desc); err != nil {
			return nil, err
		}
	}
	for _, pk := range qs.meta.PK {
		if err := addTerm(pk, false); err != nil {
			return nil, err
		}
	}
	return terms, nil
}

func (qs *QuerySet[T]) cursorCondition(terms []cursorTerm, values []any) query.Expr {
	branches := make([]query.Expr, 0, len(terms))
	for i := range terms {
		parts := make([]query.Expr, 0, i+1)
		for j := 0; j < i; j++ {
			parts = append(parts, query.Cmp{Op: "=", Left: terms[j].column, Right: query.Value{V: values[j]}})
		}
		op := ">"
		if terms[i].desc {
			op = "<"
		}
		parts = append(parts, query.Cmp{Op: op, Left: terms[i].column, Right: query.Value{V: values[i]}})
		if len(parts) == 1 {
			branches = append(branches, parts[0])
		} else {
			branches = append(branches, query.And{Exprs: parts})
		}
	}
	if len(branches) == 1 {
		return branches[0]
	}
	return query.Or{Exprs: branches}
}

func cursorValueFromModel[T any](item *T, field *Field) (cursorCell, error) {
	if item == nil {
		return cursorCell{}, fmt.Errorf("foundry: nil cursor item")
	}
	value := fieldAt(reflect.ValueOf(item).Elem(), field.Index)
	if !value.IsValid() {
		return cursorCell{}, fmt.Errorf("foundry: cursor field %s is missing", field.Column)
	}
	return encodeCursorValue(value.Interface())
}

func encodeCursorValue(raw any) (cursorCell, error) {
	if raw == nil {
		return cursorCell{}, fmt.Errorf("foundry: cursor ordering field is NULL")
	}
	if typed, ok := raw.(time.Time); ok {
		return cursorCell{Kind: "t", Time: typed}, nil
	}
	value := reflect.ValueOf(raw)
	switch value.Kind() {
	case reflect.String:
		return cursorCell{Kind: "s", Text: value.String()}, nil
	case reflect.Bool:
		return cursorCell{Kind: "b", Bool: value.Bool()}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cursorCell{Kind: "i", Int: value.Int()}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return cursorCell{Kind: "u", Uint: value.Uint()}, nil
	case reflect.Float32, reflect.Float64:
		return cursorCell{Kind: "f", Float: value.Float()}, nil
	}
	return cursorCell{}, fmt.Errorf("foundry: unsupported cursor value type %T", raw)
}

func cursorDBValues(terms []cursorTerm, cells []cursorCell) ([]any, error) {
	values := make([]any, len(terms))
	for i := range terms {
		value, err := decodeCursorCell(terms[i].field, cells[i])
		if err != nil {
			return nil, fmt.Errorf("foundry: invalid cursor value for %s: %w", terms[i].key, err)
		}
		values[i] = value
	}
	return values, nil
}

func decodeCursorCell(field *Field, cell cursorCell) (any, error) {
	var raw any
	switch cell.Kind {
	case "s":
		raw = cell.Text
	case "i":
		raw = cell.Int
	case "u":
		raw = cell.Uint
	case "f":
		raw = cell.Float
	case "b":
		raw = cell.Bool
	case "t":
		raw = cell.Time
	default:
		return nil, fmt.Errorf("unknown value kind %q", cell.Kind)
	}
	target := reflect.New(field.GoType)
	if err := db.AssignOne(target.Interface(), raw); err != nil {
		return nil, err
	}
	return normalizeValue(field, target.Elem().Interface())
}

func encodeCursor(payload cursorPayload) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeCursor(token string) (*cursorPayload, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, fmt.Errorf("foundry: invalid cursor: %w", err)
	}
	var payload cursorPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("foundry: invalid cursor: %w", err)
	}
	return &payload, nil
}
