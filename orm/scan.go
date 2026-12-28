package orm

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

var scanTimeType = reflect.TypeOf(time.Time{})

type rawValueRows interface {
	ScanValues() ([]any, bool)
}

type jsonScan struct {
	target reflect.Value
	buffer *[]byte
}

func (j jsonScan) apply() error {
	if j.buffer == nil || *j.buffer == nil {
		j.target.SetZero()
		return nil
	}
	holder := j.target
	if holder.Kind() == reflect.Pointer {
		if holder.IsNil() {
			holder.Set(reflect.New(holder.Type().Elem()))
		}
		holder = holder.Elem()
	}
	if err := json.Unmarshal(*j.buffer, holder.Addr().Interface()); err != nil {
		return fmt.Errorf("foundry: decode JSON column: %w", err)
	}
	return nil
}

// scanDestinations builds the pointer list for rows.Scan. JSON columns whose Go
// type is a struct or map are decoded into a temporary buffer and unmarshalled
// afterwards.
func (m *ModelMeta) scanDestinations(value reflect.Value, fields []*Field) ([]any, []jsonScan, error) {
	destinations := make([]any, 0, len(fields))
	var jsonTargets []jsonScan
	for _, field := range fields {
		target := fieldAt(value, field.Index)
		if !target.CanAddr() {
			return nil, nil, fmt.Errorf("foundry: %s.%s is not addressable", m.GoType.Name(), field.GoName)
		}
		if field.Relation == ForeignKey || field.Relation == OneToOne {
			targetMeta, err := metaForType(field.Target)
			if err != nil {
				return nil, nil, err
			}
			if len(targetMeta.PK) == 1 && isIntegerKind(targetMeta.PK[0].GoType.Kind()) {
				destinations = append(destinations, target.FieldByName("ID").Addr().Interface())
			} else {
				destinations = append(destinations, target.FieldByName("Key").Addr().Interface())
			}
			continue
		}
		if field.Type == JSONField && jsonNeedsDecode(target.Type()) {
			buffer := new([]byte)
			destinations = append(destinations, buffer)
			jsonTargets = append(jsonTargets, jsonScan{target: target, buffer: buffer})
			continue
		}
		destinations = append(destinations, target.Addr().Interface())
	}
	return destinations, jsonTargets, nil
}

func jsonNeedsDecode(t reflect.Type) bool {
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	if base.Kind() == reflect.String {
		return false
	}
	if base.Kind() == reflect.Slice && base.Elem().Kind() == reflect.Uint8 {
		return false
	}
	return true
}

type scanAssignFunc func(reflect.Value, any) (bool, error)

type scanFieldPlan struct {
	fieldIndex []int
	assign     scanAssignFunc // nil when the generic reflective path is required
}

type scanPlan struct {
	fields []*Field
	steps  []scanFieldPlan
	fast   bool
}

func scanPlanKey(fields []*Field) string {
	var builder strings.Builder
	for i, field := range fields {
		if i > 0 {
			builder.WriteByte(0)
		}
		builder.WriteString(field.Column)
	}
	return builder.String()
}

func (m *ModelMeta) scanPlanFor(fields []*Field) *scanPlan {
	if m == nil {
		return nil
	}
	if len(fields) == 0 {
		return &scanPlan{fast: true}
	}
	key := scanPlanKey(fields)
	if cached, ok := m.scanPlans.Load(key); ok {
		return cached.(*scanPlan)
	}
	plan := &scanPlan{fields: fields, steps: make([]scanFieldPlan, len(fields)), fast: true}
	for i, field := range fields {
		step := scanFieldPlan{fieldIndex: append([]int(nil), field.Index...)}
		var targetType reflect.Type
		if field.Relation == ForeignKey || field.Relation == OneToOne {
			targetMeta, err := metaForType(field.Target)
			if err != nil || len(targetMeta.PK) != 1 || !isIntegerKind(targetMeta.PK[0].GoType.Kind()) {
				plan.fast = false
				plan.steps[i] = step
				continue
			}
			idField, ok := field.GoType.FieldByName("ID")
			if !ok || len(idField.Index) != 1 {
				plan.fast = false
				plan.steps[i] = step
				continue
			}
			step.fieldIndex = append(step.fieldIndex, idField.Index...)
			targetType = idField.Type
		} else if field.Relation != "" || field.Type == JSONField {
			plan.fast = false
			plan.steps[i] = step
			continue
		} else {
			targetType = field.GoType
		}
		step.assign = buildScanAssign(targetType)
		if step.assign == nil {
			plan.fast = false
		}
		plan.steps[i] = step
	}
	actual, _ := m.scanPlans.LoadOrStore(key, plan)
	return actual.(*scanPlan)
}

func buildScanAssign(t reflect.Type) scanAssignFunc {
	if t == nil {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		elem := t.Elem()
		inner := buildScanAssign(elem)
		if inner == nil {
			return nil
		}
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			if target.IsNil() {
				target.Set(reflect.New(elem))
			}
			return inner(target.Elem(), src)
		}
	}
	if t == scanTimeType {
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			switch typed := src.(type) {
			case time.Time:
				target.Set(reflect.ValueOf(typed))
				return true, nil
			case string:
				parsed, err := db.ParseTime(typed)
				if err != nil {
					return false, err
				}
				target.Set(reflect.ValueOf(parsed))
				return true, nil
			case []byte:
				parsed, err := db.ParseTime(string(typed))
				if err != nil {
					return false, err
				}
				target.Set(reflect.ValueOf(parsed))
				return true, nil
			}
			return false, nil
		}
	}
	if t.PkgPath() != "" {
		return nil
	}
	switch t.Kind() {
	case reflect.String:
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			switch typed := src.(type) {
			case string:
				target.SetString(typed)
				return true, nil
			case []byte:
				target.SetString(string(typed))
				return true, nil
			}
			return false, nil
		}
	case reflect.Bool:
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			switch typed := src.(type) {
			case bool:
				target.SetBool(typed)
				return true, nil
			case int64:
				target.SetBool(typed != 0)
				return true, nil
			}
			return false, nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			if typed, ok := src.(int64); ok {
				if target.OverflowInt(typed) {
					return false, nil
				}
				target.SetInt(typed)
				return true, nil
			}
			return false, nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			if typed, ok := src.(int64); ok && typed >= 0 {
				if target.OverflowUint(uint64(typed)) {
					return false, nil
				}
				target.SetUint(uint64(typed))
				return true, nil
			}
			return false, nil
		}
	case reflect.Float32, reflect.Float64:
		return func(target reflect.Value, src any) (bool, error) {
			if src == nil {
				target.SetZero()
				return true, nil
			}
			switch typed := src.(type) {
			case float64:
				if target.OverflowFloat(typed) {
					return false, nil
				}
				target.SetFloat(typed)
				return true, nil
			case int64:
				if !target.OverflowFloat(float64(typed)) {
					target.SetFloat(float64(typed))
					return true, nil
				}
			}
			return false, nil
		}
	}
	return nil
}

func scanFastPlan(value reflect.Value, plan *scanPlan, values []any) (bool, error) {
	if plan == nil || !plan.fast || len(plan.steps) != len(values) {
		return false, nil
	}
	for i, step := range plan.steps {
		if step.assign == nil {
			return false, nil
		}
		target := fieldAt(value, step.fieldIndex)
		if !target.IsValid() || !target.CanSet() {
			return false, nil
		}
		ok, err := step.assign(target, values[i])
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// scanFields scans the current row into value using exactly the given fields.
func (m *ModelMeta) scanFields(rows db.Rows, value reflect.Value, fields []*Field) error {
	if rawRows, ok := rows.(rawValueRows); ok {
		if values, ok := rawRows.ScanValues(); ok {
			if scanned, err := scanFastPlan(value, m.scanPlanFor(fields), values); err != nil {
				return err
			} else if scanned {
				m.attach(value)
				return nil
			}
		}
	}
	destinations, jsonTargets, err := m.scanDestinations(value, fields)
	if err != nil {
		return err
	}
	if err := rows.Scan(destinations...); err != nil {
		return err
	}
	for _, target := range jsonTargets {
		if err := target.apply(); err != nil {
			return err
		}
	}
	if err := m.hydrateCompositeRelations(value, fields); err != nil {
		return err
	}
	m.attach(value)
	return nil
}

func (m *ModelMeta) hydrateCompositeRelations(value reflect.Value, fields []*Field) error {
	for _, field := range fields {
		if field.Relation != ForeignKey && field.Relation != OneToOne {
			continue
		}
		targetMeta, err := metaForType(field.Target)
		if err != nil || len(targetMeta.PK) <= 1 {
			continue
		}
		fk := fieldAt(value, field.Index)
		keys, err := FKKeys(fk)
		if err != nil || len(keys) == 0 {
			continue
		}
		if err := coerceCompositeKeys(targetMeta, keys); err != nil {
			return err
		}
		if keysField := fk.FieldByName("Keys"); keysField.IsValid() && keysField.CanSet() {
			keysField.Set(reflect.ValueOf(keys))
		}
	}
	return nil
}

// scanFastValues scans common scalar fields directly from raw database values.
// Foreign keys with a single integer primary key are scanned directly into
// their ID field. It returns (false, nil) when a field needs the generic
// reflection path.
func (m *ModelMeta) scanFastValues(value reflect.Value, fields []*Field, values []any) (bool, error) {
	if plan := m.scanPlanFor(fields); plan != nil && plan.fast {
		return scanFastPlan(value, plan, values)
	}
	return scanFastFields(value, fields, values)
}

func scanFastFields(value reflect.Value, fields []*Field, values []any) (bool, error) {
	if len(fields) != len(values) {
		return false, nil
	}
	for i, field := range fields {
		target := fieldAt(value, field.Index)
		if !target.IsValid() || !target.CanSet() {
			return false, nil
		}
		if field.Relation == ForeignKey || field.Relation == OneToOne {
			targetMeta, err := metaForType(field.Target)
			if err != nil {
				return false, err
			}
			if len(targetMeta.PK) != 1 || !isIntegerKind(targetMeta.PK[0].GoType.Kind()) {
				return false, nil
			}
			target = target.FieldByName("ID")
			if !target.IsValid() || !target.CanSet() {
				return false, nil
			}
		} else if field.Relation != "" || field.Type == JSONField {
			return false, nil
		}
		ok, err := fastAssignValue(target, values[i])
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func fastAssignValue(target reflect.Value, src any) (bool, error) {
	if src == nil {
		target.SetZero()
		return true, nil
	}
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			target.Set(reflect.New(target.Type().Elem()))
		}
		return fastAssignValue(target.Elem(), src)
	}
	if target.Type() == scanTimeType {
		switch typed := src.(type) {
		case time.Time:
			target.Set(reflect.ValueOf(typed))
			return true, nil
		case string:
			parsed, err := db.ParseTime(typed)
			if err != nil {
				return false, err
			}
			target.Set(reflect.ValueOf(parsed))
			return true, nil
		case []byte:
			parsed, err := db.ParseTime(string(typed))
			if err != nil {
				return false, err
			}
			target.Set(reflect.ValueOf(parsed))
			return true, nil
		default:
			return false, nil
		}
	}
	// Keep custom named types (including ones implementing database scanners)
	// on the generic path.
	if target.Type().PkgPath() != "" {
		return false, nil
	}
	switch target.Kind() {
	case reflect.String:
		switch typed := src.(type) {
		case string:
			target.SetString(typed)
			return true, nil
		case []byte:
			target.SetString(string(typed))
			return true, nil
		}
	case reflect.Bool:
		switch typed := src.(type) {
		case bool:
			target.SetBool(typed)
			return true, nil
		case int64:
			target.SetBool(typed != 0)
			return true, nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if typed, ok := src.(int64); ok {
			if target.OverflowInt(typed) {
				return false, nil
			}
			target.SetInt(typed)
			return true, nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if typed, ok := src.(int64); ok && typed >= 0 {
			if target.OverflowUint(uint64(typed)) {
				return false, nil
			}
			target.SetUint(uint64(typed))
			return true, nil
		}
	case reflect.Float32, reflect.Float64:
		switch typed := src.(type) {
		case float64:
			if target.OverflowFloat(typed) {
				return false, nil
			}
			target.SetFloat(typed)
			return true, nil
		case int64:
			if !target.OverflowFloat(float64(typed)) {
				target.SetFloat(float64(typed))
				return true, nil
			}
		}
	}
	return false, nil
}

// scanRow scans the current row using every persisted field.
func (m *ModelMeta) scanRow(rows db.Rows, value reflect.Value) error {
	return m.scanFields(rows, value, m.Fields)
}

// scanRawRow scans a raw query row by matching returned column names to model
// columns. Unknown columns are read and discarded.
func (m *ModelMeta) scanRawRow(rows db.Rows, value reflect.Value, columns []string) error {
	destinations := make([]any, len(columns))
	var jsonTargets []jsonScan
	for i, column := range columns {
		field := m.FieldFor(column)
		if field == nil {
			var discard any
			destinations[i] = &discard
			continue
		}
		target := fieldAt(value, field.Index)
		if !target.CanAddr() {
			var discard any
			destinations[i] = &discard
			continue
		}
		if field.Type == JSONField && jsonNeedsDecode(target.Type()) {
			buffer := new([]byte)
			destinations[i] = buffer
			jsonTargets = append(jsonTargets, jsonScan{target: target, buffer: buffer})
			continue
		}
		destinations[i] = target.Addr().Interface()
	}
	if err := rows.Scan(destinations...); err != nil {
		return err
	}
	for _, target := range jsonTargets {
		if err := target.apply(); err != nil {
			return err
		}
	}
	m.attach(value)
	return nil
}
