// Package fixtures implements Django-style dumpdata/loaddata: JSON fixtures
// with model labels, primary keys, scalar fields, foreign keys and many-to-many
// relations.
package fixtures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/orm"
)

// Record is one serialized model object.
type Record struct {
	Model  string                     `json:"model"`
	PK     json.RawMessage            `json:"pk"`
	Fields map[string]json.RawMessage `json:"fields"`
}

type dumpRecord struct {
	Model  string         `json:"model"`
	PK     any            `json:"pk"`
	Fields map[string]any `json:"fields"`
}

// DumpOptions filters the models included in a fixture.
type DumpOptions struct {
	// Filters accept an app label, an app.Model label or a short model name.
	Filters []string
	// Indent is passed to json.MarshalIndent when greater than zero.
	Indent int
}

// Dump serializes the registered models selected by options.
func Dump(ctx context.Context, options DumpOptions) ([]byte, error) {
	var records []dumpRecord
	for _, ops := range orm.Operations() {
		if !selected(ops, options.Filters) {
			continue
		}
		items, err := ops.NewQuery().All(ctx)
		if err != nil {
			return nil, fmt.Errorf("fixtures: dump %s: %w", ops.Name, err)
		}
		for _, item := range items {
			value := reflect.ValueOf(item)
			if value.Kind() == reflect.Pointer {
				value = value.Elem()
			}
			record, err := dumpObject(ctx, ops, value)
			if err != nil {
				return nil, err
			}
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Model != records[j].Model {
			return records[i].Model < records[j].Model
		}
		return fmt.Sprint(records[i].PK) < fmt.Sprint(records[j].PK)
	})
	indent := ""
	if options.Indent > 0 {
		indent = strings.Repeat(" ", options.Indent)
	}
	var data []byte
	var err error
	if indent == "" {
		data, err = json.Marshal(records)
	} else {
		data, err = json.MarshalIndent(records, "", indent)
	}
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func dumpObject(ctx context.Context, ops *orm.Ops, value reflect.Value) (dumpRecord, error) {
	record := dumpRecord{
		Model:  modelLabel(ops),
		Fields: make(map[string]any),
	}
	pkFields := primaryKeyFields(ops.Schema)
	for _, field := range ops.Schema.Fields {
		target := value.FieldByName(field.Name)
		if !target.IsValid() {
			continue
		}
		if isPrimaryKey(pkFields, field.Name) {
			continue
		}
		if field.Type == "ForeignKey" || field.Type == "OneToOne" {
			record.Fields[field.Name] = relationKey(target)
			continue
		}
		if target.Kind() == reflect.Pointer && target.IsNil() {
			record.Fields[field.Name] = nil
			continue
		}
		record.Fields[field.Name] = target.Interface()
	}
	pk := primaryKeyValue(value, pkFields)
	if len(pk) == 1 {
		record.PK = pk[0]
	} else {
		record.PK = pk
	}
	for _, field := range m2mFields(value.Type()) {
		ids, err := m2mIDs(ctx, value, field)
		if err != nil {
			return record, fmt.Errorf("fixtures: dump %s.%s: %w", ops.Name, field.Name, err)
		}
		record.Fields[field.Name] = ids
	}
	return record, nil
}

func selected(ops *orm.Ops, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		filter = strings.TrimSpace(filter)
		if filter == "" {
			continue
		}
		if strings.EqualFold(filter, ops.AppLabel) ||
			strings.EqualFold(filter, ops.AppLabel+"."+ops.Name) ||
			strings.EqualFold(filter, ops.Name) {
			return true
		}
	}
	return false
}

func modelLabel(ops *orm.Ops) string { return ops.AppLabel + "." + ops.Name }

func primaryKeyFields(schema orm.SchemaModel) []orm.SchemaField {
	if len(schema.PrimaryKey) > 0 {
		var out []orm.SchemaField
		for _, name := range schema.PrimaryKey {
			for _, field := range schema.Fields {
				if field.Column == name {
					out = append(out, field)
					break
				}
			}
		}
		return out
	}
	for _, field := range schema.Fields {
		if field.PrimaryKey {
			return []orm.SchemaField{field}
		}
	}
	return nil
}

func isPrimaryKey(fields []orm.SchemaField, name string) bool {
	for _, field := range fields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func primaryKeyValue(value reflect.Value, fields []orm.SchemaField) []any {
	out := make([]any, 0, len(fields))
	for _, field := range fields {
		target := value.FieldByName(field.Name)
		if target.IsValid() {
			out = append(out, target.Interface())
		}
	}
	return out
}

func relationKey(value reflect.Value) any {
	key := value.FieldByName("Key")
	if key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
		return key.Interface()
	}
	id := value.FieldByName("ID")
	if id.IsValid() {
		return id.Int()
	}
	return nil
}

func m2mFields(modelType reflect.Type) []reflect.StructField {
	var out []reflect.StructField
	for i := 0; i < modelType.NumField(); i++ {
		field := modelType.Field(i)
		if field.PkgPath != "" || field.Type.Kind() != reflect.Struct {
			continue
		}
		if strings.HasPrefix(field.Type.Name(), "M2M[") {
			out = append(out, field)
		}
	}
	return out
}

func m2mIDs(ctx context.Context, owner reflect.Value, field reflect.StructField) ([]any, error) {
	target := owner.FieldByName(field.Name)
	if !target.IsValid() || !target.CanAddr() {
		return nil, nil
	}
	method := target.Addr().MethodByName("All")
	if !method.IsValid() {
		return nil, nil
	}
	result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
	if len(result) != 2 {
		return nil, nil
	}
	if !result[1].IsNil() {
		return nil, result[1].Interface().(error)
	}
	if result[0].Kind() != reflect.Slice {
		return nil, nil
	}
	ops := opsForType(result[0].Type().Elem())
	if ops == nil {
		return nil, fmt.Errorf("fixtures: no metadata for %s", result[0].Type().Elem())
	}
	pkFields := primaryKeyFields(ops.Schema)
	var ids []any
	for i := 0; i < result[0].Len(); i++ {
		item := result[0].Index(i)
		pk := primaryKeyValue(item, pkFields)
		if len(pk) == 1 {
			ids = append(ids, pk[0])
		} else {
			ids = append(ids, pk)
		}
	}
	return ids, nil
}

func opsForType(modelType reflect.Type) *orm.Ops {
	for _, ops := range orm.Operations() {
		if reflect.TypeOf(ops.NewModel()).Elem() == modelType {
			return ops
		}
	}
	return nil
}

// Load restores records into the active database inside one transaction.
func Load(ctx context.Context, data []byte) error {
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		return fmt.Errorf("fixtures: decode JSON: %w", err)
	}
	if len(records) == 0 {
		return nil
	}
	for i, record := range records {
		if _, ok := findOps(record.Model); !ok {
			return fmt.Errorf("fixtures: unknown model %q in record %d", record.Model, i+1)
		}
	}
	ordered := orderRecords(records)
	return orm.Atomic(ctx, func(ctx context.Context) error {
		type m2mWork struct {
			owner reflect.Value
			field reflect.StructField
			ids   []any
		}
		var m2m []m2mWork
		for _, record := range ordered {
			ops, _ := findOps(record.Model)
			model := ops.NewModel()
			value := reflect.ValueOf(model).Elem()
			if err := loadPrimaryKey(ops.Schema, value, record.PK); err != nil {
				return fmt.Errorf("fixtures: %s pk: %w", record.Model, err)
			}
			for _, field := range ops.Schema.Fields {
				raw, exists := record.Fields[field.Name]
				if !exists {
					continue
				}
				target := value.FieldByName(field.Name)
				if !target.IsValid() {
					continue
				}
				if isPrimaryKey(primaryKeyFields(ops.Schema), field.Name) {
					continue
				}
				if field.Type == "ForeignKey" || field.Type == "OneToOne" {
					if err := assignRelation(target, raw); err != nil {
						return fmt.Errorf("fixtures: %s.%s: %w", record.Model, field.Name, err)
					}
					continue
				}
				if err := json.Unmarshal(raw, target.Addr().Interface()); err != nil {
					return fmt.Errorf("fixtures: %s.%s: %w", record.Model, field.Name, err)
				}
			}
			if err := orm.CreateAny(ctx, model); err != nil {
				return fmt.Errorf("fixtures: create %s: %w", record.Model, err)
			}
			for _, field := range m2mFields(value.Type()) {
				raw, exists := record.Fields[field.Name]
				if !exists {
					continue
				}
				var ids []any
				if err := json.Unmarshal(raw, &ids); err != nil {
					return fmt.Errorf("fixtures: %s.%s: %w", record.Model, field.Name, err)
				}
				m2m = append(m2m, m2mWork{owner: value, field: field, ids: ids})
			}
		}
		for _, work := range m2m {
			if err := addM2M(ctx, work.owner, work.field, work.ids); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadPrimaryKey(schema orm.SchemaModel, value reflect.Value, raw json.RawMessage) error {
	fields := primaryKeyFields(schema)
	if len(fields) == 0 {
		return nil
	}
	if len(fields) == 1 {
		return json.Unmarshal(raw, value.FieldByName(fields[0].Name).Addr().Interface())
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if len(values) != len(fields) {
		return errors.New("composite primary key length mismatch")
	}
	for i, field := range fields {
		if err := json.Unmarshal(values[i], value.FieldByName(field.Name).Addr().Interface()); err != nil {
			return err
		}
	}
	return nil
}

func assignRelation(target reflect.Value, raw json.RawMessage) error {
	var key any
	if err := json.Unmarshal(raw, &key); err != nil {
		return err
	}
	if key == nil {
		return nil
	}
	if number, ok := key.(float64); ok {
		key = int64(number)
	}
	if id := target.FieldByName("ID"); id.IsValid() && id.CanSet() {
		if numeric, ok := key.(int64); ok {
			id.SetInt(numeric)
			return nil
		}
	}
	if stored := target.FieldByName("Key"); stored.IsValid() && stored.CanSet() {
		stored.Set(reflect.ValueOf(key))
	}
	return nil
}

func addM2M(ctx context.Context, owner reflect.Value, field reflect.StructField, ids []any) error {
	targetField := owner.FieldByName(field.Name)
	if !targetField.IsValid() || !targetField.CanAddr() {
		return nil
	}
	method := targetField.Addr().MethodByName("Add")
	if !method.IsValid() {
		return nil
	}
	valuesField, ok := field.Type.FieldByName("Values")
	if !ok {
		return nil
	}
	targetType := valuesField.Type.Elem()
	ops := opsForType(targetType)
	if ops == nil {
		return fmt.Errorf("fixtures: no metadata for %s", targetType)
	}
	pkFields := primaryKeyFields(ops.Schema)
	if len(pkFields) != 1 {
		return fmt.Errorf("fixtures: many-to-many target %s has a composite primary key", targetType)
	}
	pkName := pkFields[0].Name
	for _, id := range ids {
		id = normalizeID(id)
		target, err := ops.NewQuery().Filter(pkName, id).First(ctx)
		if err != nil {
			return fmt.Errorf("fixtures: resolve %s %v: %w", targetType, id, err)
		}
		result := method.Call([]reflect.Value{reflect.ValueOf(ctx), reflect.ValueOf(target)})
		if len(result) == 1 && !result[0].IsNil() {
			return result[0].Interface().(error)
		}
	}
	return nil
}

func normalizeID(value any) any {
	if number, ok := value.(float64); ok {
		return int64(number)
	}
	return value
}

func orderRecords(records []Record) []Record {
	models := make(map[string]bool, len(records))
	for _, record := range records {
		models[strings.ToLower(record.Model)] = true
	}
	deps := make(map[string][]string)
	for _, record := range records {
		ops, _ := findOps(record.Model)
		for _, field := range ops.Schema.Fields {
			if field.Type != "ForeignKey" && field.Type != "OneToOne" {
				continue
			}
			target := tableModel(field.TargetTable)
			if target == "" || strings.EqualFold(target, record.Model) {
				continue
			}
			if models[strings.ToLower(target)] {
				deps[record.Model] = append(deps[record.Model], target)
			}
		}
	}
	remaining := append([]Record(nil), records...)
	loaded := make(map[string]bool)
	out := make([]Record, 0, len(records))
	for len(remaining) > 0 {
		progress := false
		next := remaining[:0]
		for _, record := range remaining {
			ready := true
			for _, dependency := range deps[record.Model] {
				if !loaded[strings.ToLower(dependency)] {
					ready = false
					break
				}
			}
			if ready {
				out = append(out, record)
				loaded[strings.ToLower(record.Model)] = true
				progress = true
			} else {
				next = append(next, record)
			}
		}
		remaining = next
		if !progress {
			out = append(out, remaining...)
			break
		}
	}
	return out
}

func tableModel(table string) string {
	for _, ops := range orm.Operations() {
		if ops.Schema.Table == table {
			return ops.AppLabel + "." + ops.Name
		}
	}
	return ""
}

func findOps(label string) (*orm.Ops, bool) {
	if ops, ok := orm.OperationFor(label); ok {
		return ops, true
	}
	for _, ops := range orm.Operations() {
		if strings.EqualFold(label, ops.AppLabel+"."+ops.Name) || strings.EqualFold(label, ops.Name) {
			return ops, true
		}
	}
	return nil, false
}
