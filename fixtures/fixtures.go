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

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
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
	// Exclude drops models, with the same labels as Filters.
	Exclude []string
	// Format selects json (default), xml or yaml.
	Format string
	// Indent controls formatting for JSON/XML/YAML output when greater than
	// zero.
	Indent int

	// NaturalForeign serializes foreign keys and M2M targets as natural keys
	// when the target model declares Meta.NaturalKey.
	NaturalForeign bool

	// NaturalPrimary omits primary keys for models with Meta.NaturalKey.
	NaturalPrimary bool
}

// Dump serializes the registered models selected by options in the requested
// format (JSON by default, or XML/YAML).
func Dump(ctx context.Context, options DumpOptions) ([]byte, error) {
	records, err := dumpRecords(ctx, options)
	if err != nil {
		return nil, err
	}
	format, err := NormalizeFormat(options.Format)
	if err != nil {
		return nil, err
	}
	switch format {
	case "xml":
		return encodeXML(records, options.Indent)
	case "yaml":
		return encodeYAML(records)
	default:
		return encodeJSON(records, options.Indent)
	}
}

func dumpRecords(ctx context.Context, options DumpOptions) ([]dumpRecord, error) {
	state := &dumpState{ctx: ctx, options: options, opsByTable: make(map[string]*orm.Ops)}
	for _, ops := range orm.Operations() {
		state.opsByTable[ops.Schema.Table] = ops
	}
	var records []dumpRecord
	for _, ops := range orm.Operations() {
		if !selected(ops, options.Filters) || len(options.Exclude) > 0 && selected(ops, options.Exclude) {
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
			record, err := state.dumpObject(ops, value)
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
	return records, nil
}

func encodeJSON(records []dumpRecord, indentSize int) ([]byte, error) {
	indent := ""
	if indentSize > 0 {
		indent = strings.Repeat(" ", indentSize)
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

type dumpState struct {
	ctx        context.Context
	options    DumpOptions
	opsByTable map[string]*orm.Ops
}

func (s *dumpState) dumpObject(ops *orm.Ops, value reflect.Value) (dumpRecord, error) {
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
			if s.options.NaturalPrimary && containsString(ops.NaturalKey, field.Name) {
				record.Fields[field.Name] = target.Interface()
			}
			continue
		}
		if field.Type == "ForeignKey" || field.Type == "OneToOne" {
			if s.options.NaturalForeign {
				natural, ok, err := s.naturalReference(field, target)
				if err != nil {
					return record, err
				}
				if ok {
					record.Fields[field.Name] = natural
					continue
				}
			}
			record.Fields[field.Name] = relationKey(target)
			continue
		}
		if target.Kind() == reflect.Pointer && target.IsNil() {
			record.Fields[field.Name] = nil
			continue
		}
		record.Fields[field.Name] = target.Interface()
	}
	if s.options.NaturalPrimary && len(ops.NaturalKey) > 0 {
		record.PK = nil
	} else {
		pk := primaryKeyValue(value, pkFields)
		if len(pk) == 1 {
			record.PK = pk[0]
		} else {
			record.PK = pk
		}
	}
	for _, field := range m2mFields(value.Type()) {
		ids, err := s.m2mValues(value, field)
		if err != nil {
			return record, fmt.Errorf("fixtures: dump %s.%s: %w", ops.Name, field.Name, err)
		}
		record.Fields[field.Name] = ids
	}
	return record, nil
}

func (s *dumpState) naturalReference(field orm.SchemaField, value reflect.Value) (any, bool, error) {
	targetOps, ok := s.opsByTable[field.TargetTable]
	if !ok || len(targetOps.NaturalKey) == 0 {
		return nil, false, nil
	}
	pkFields := primaryKeyFields(targetOps.Schema)
	if len(pkFields) != 1 {
		return nil, false, nil
	}
	key := relationKey(value)
	if key == nil || key == int64(0) || key == "" {
		return nil, false, nil
	}
	object, err := targetOps.NewQuery().Filter(pkFields[0].Name, key).First(s.ctx)
	if err != nil {
		return nil, false, fmt.Errorf("fixtures: resolve %s natural key: %w", targetOps.Name, err)
	}
	return naturalValues(targetOps, reflect.ValueOf(object).Elem()), true, nil
}

func (s *dumpState) m2mValues(owner reflect.Value, field reflect.StructField) (any, error) {
	targetField := owner.FieldByName(field.Name)
	if !targetField.IsValid() || !targetField.CanAddr() {
		return []any{}, nil
	}
	method := targetField.Addr().MethodByName("All")
	if !method.IsValid() {
		return []any{}, nil
	}
	result := method.Call([]reflect.Value{reflect.ValueOf(s.ctx)})
	if len(result) != 2 {
		return []any{}, nil
	}
	if !result[1].IsNil() {
		return nil, result[1].Interface().(error)
	}
	if result[0].Kind() != reflect.Slice {
		return []any{}, nil
	}
	targetOps := opsForType(result[0].Type().Elem())
	if targetOps == nil {
		return nil, fmt.Errorf("fixtures: no metadata for %s", result[0].Type().Elem())
	}
	pkFields := primaryKeyFields(targetOps.Schema)
	if s.options.NaturalForeign && len(targetOps.NaturalKey) > 0 {
		out := make([][]any, 0, result[0].Len())
		for i := 0; i < result[0].Len(); i++ {
			out = append(out, naturalValues(targetOps, result[0].Index(i)))
		}
		return out, nil
	}
	var ids []any
	for i := 0; i < result[0].Len(); i++ {
		pk := primaryKeyValue(result[0].Index(i), pkFields)
		if len(pk) == 1 {
			ids = append(ids, pk[0])
		} else {
			ids = append(ids, pk)
		}
	}
	return ids, nil
}

func naturalValues(ops *orm.Ops, value reflect.Value) []any {
	out := make([]any, 0, len(ops.NaturalKey))
	for _, name := range ops.NaturalKey {
		target := value.FieldByName(name)
		if target.IsValid() {
			out = append(out, target.Interface())
		}
	}
	return out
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

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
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

// goFieldNames renames the fields of a record to the Go names. A fixture may
// also use column names or the names Django would give ("pub_date" for
// PubDate); a field the model does not have is an error, as in Django.
func goFieldNames(ops *orm.Ops, fields map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	simple := func(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "")) }
	exact := make(map[string]bool)
	aliases := make(map[string]string)
	add := func(name string, others ...string) {
		exact[name] = true
		for _, other := range append(others, name) {
			aliases[simple(other)] = name
		}
	}
	for _, field := range ops.Schema.Fields {
		add(field.Name, field.Column)
	}
	for _, field := range m2mFields(reflect.TypeOf(ops.NewModel()).Elem()) {
		add(field.Name)
	}
	out := make(map[string]json.RawMessage, len(fields))
	for key, value := range fields {
		name := key
		if !exact[name] {
			var ok bool
			if name, ok = aliases[simple(key)]; !ok {
				return nil, fmt.Errorf("unknown field %q", key)
			}
		}
		if _, repeated := out[name]; repeated {
			return nil, fmt.Errorf("field %s is given twice", name)
		}
		out[name] = value
	}
	return out, nil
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

// Load restores records from JSON, XML or YAML into the active database inside
// one transaction. The format is auto-detected when possible.
func Load(ctx context.Context, data []byte) error {
	return LoadFormat(ctx, data, DetectFormat(data))
}

func loadJSON(ctx context.Context, data []byte) error {
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		return fmt.Errorf("fixtures: decode JSON: %w", err)
	}
	if len(records) == 0 {
		return nil
	}
	for i, record := range records {
		ops, ok := findOps(record.Model)
		if !ok {
			return fmt.Errorf("fixtures: unknown model %q in record %d", record.Model, i+1)
		}
		fields, err := goFieldNames(ops, record.Fields)
		if err != nil {
			return fmt.Errorf("fixtures: %s in record %d: %w", record.Model, i+1, err)
		}
		records[i].Fields = fields
	}
	ordered := orderRecords(records)
	// As in Django, rows are stored as the fixture has them.
	ctx = orm.WithRawSave(ctx)
	err := orm.Atomic(ctx, func(ctx context.Context) error {
		type m2mWork struct {
			owner reflect.Value
			field reflect.StructField
			ids   []any
		}
		var m2m []m2mWork
		for _, record := range ordered {
			ops, _ := findOps(record.Model)
			naturalPrimary := isNullPK(record.PK) && len(ops.NaturalKey) > 0
			var model any
			var existing bool
			if naturalPrimary {
				values, err := naturalValuesFromRecord(ops, record.Fields)
				if err != nil {
					return fmt.Errorf("fixtures: %s natural key: %w", record.Model, err)
				}
				found, err := resolveNatural(ctx, ops, values)
				if err != nil {
					return fmt.Errorf("fixtures: %s natural key: %w", record.Model, err)
				}
				if found != nil {
					model = found
					existing = true
				} else {
					model = ops.NewModel()
				}
			} else {
				model = ops.NewModel()
			}
			value := reflect.ValueOf(model).Elem()
			if !naturalPrimary {
				if err := loadPrimaryKey(ops.Schema, value, record.PK); err != nil {
					return fmt.Errorf("fixtures: %s pk: %w", record.Model, err)
				}
				found, err := findByPK(ctx, ops, value)
				if err != nil {
					return fmt.Errorf("fixtures: %s pk lookup: %w", record.Model, err)
				}
				if found != nil {
					model = found
					value = reflect.ValueOf(model).Elem()
					existing = true
				}
			}
			if !existing {
				// For the fields the fixture leaves out.
				if err := orm.ApplyDefaults(model); err != nil {
					return fmt.Errorf("fixtures: %s: %w", record.Model, err)
				}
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
					if err := assignRelation(ctx, target, raw, field); err != nil {
						return fmt.Errorf("fixtures: %s.%s: %w", record.Model, field.Name, err)
					}
					continue
				}
				if err := json.Unmarshal(raw, target.Addr().Interface()); err != nil {
					return fmt.Errorf("fixtures: %s.%s: %w", record.Model, field.Name, err)
				}
			}
			if existing {
				if err := orm.SaveAny(ctx, model); err != nil {
					return fmt.Errorf("fixtures: update %s: %w", record.Model, err)
				}
			} else if err := orm.CreateAny(ctx, model); err != nil {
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
	if err != nil {
		return err
	}
	return resetPostgresSequences(ctx)
}

func isNullPK(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed == "" || trimmed == "null"
}

func naturalValuesFromRecord(ops *orm.Ops, fields map[string]json.RawMessage) ([]any, error) {
	values := make([]any, 0, len(ops.NaturalKey))
	for _, name := range ops.NaturalKey {
		raw, ok := fields[name]
		if !ok {
			return nil, fmt.Errorf("missing natural key field %q", name)
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		values = append(values, normalizeID(value))
	}
	return values, nil
}

func resolveNatural(ctx context.Context, ops *orm.Ops, values []any) (any, error) {
	if len(values) != len(ops.NaturalKey) {
		return nil, fmt.Errorf("natural key length mismatch for %s", ops.Name)
	}
	query := ops.NewQuery()
	for i, name := range ops.NaturalKey {
		query = query.Filter(name, values[i])
	}
	object, err := query.First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return object, nil
}

func assignRelation(ctx context.Context, target reflect.Value, raw json.RawMessage, field orm.SchemaField) error {
	var key any
	if err := json.Unmarshal(raw, &key); err != nil {
		return err
	}
	if key == nil {
		return nil
	}
	if values, ok := key.([]any); ok {
		targetOps := opsForTable(field.TargetTable)
		if targetOps == nil || len(targetOps.NaturalKey) == 0 {
			return fmt.Errorf("natural foreign key without a target natural key")
		}
		object, err := resolveNatural(ctx, targetOps, values)
		if err != nil {
			return err
		}
		if object == nil {
			return fmt.Errorf("natural key %v does not exist", values)
		}
		return setRelationKey(target, modelPK(object))
	}
	key = normalizeID(key)
	return setRelationKey(target, key)
}

func setRelationKey(target reflect.Value, key any) error {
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

func findByPK(ctx context.Context, ops *orm.Ops, value reflect.Value) (any, error) {
	fields := primaryKeyFields(ops.Schema)
	if len(fields) == 0 {
		return nil, nil
	}
	query := ops.NewQuery()
	allZero := true
	for _, field := range fields {
		target := value.FieldByName(field.Name)
		if !target.IsValid() {
			return nil, nil
		}
		raw := target.Interface()
		if !isZeroValue(raw) {
			allZero = false
		}
		query = query.Filter(field.Name, raw)
	}
	if allZero {
		return nil, nil
	}
	object, err := query.First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return object, nil
}

func isZeroValue(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.String:
		return rv.String() == ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	}
	return false
}

func modelPK(object any) any {
	value := reflect.ValueOf(object)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	ops := opsForType(value.Type())
	if ops == nil {
		return nil
	}
	pk := primaryKeyValue(value, primaryKeyFields(ops.Schema))
	if len(pk) == 1 {
		return pk[0]
	}
	return pk
}

func opsForTable(table string) *orm.Ops {
	for _, ops := range orm.Operations() {
		if ops.Schema.Table == table {
			return ops
		}
	}
	return nil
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
		var target any
		var err error
		if natural, ok := id.([]any); ok && len(ops.NaturalKey) > 0 {
			target, err = resolveNatural(ctx, ops, natural)
			if err != nil {
				return err
			}
			if target == nil {
				return fmt.Errorf("fixtures: natural key %v does not exist", natural)
			}
		} else {
			id = normalizeID(id)
			target, err = ops.NewQuery().Filter(pkName, id).First(ctx)
			if err != nil {
				return fmt.Errorf("fixtures: resolve %s %v: %w", targetType, id, err)
			}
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

func resetPostgresSequences(ctx context.Context) error {
	if orm.InAtomic(ctx) {
		return nil
	}
	connection, err := orm.Connection(ctx, "")
	if err != nil {
		return nil
	}
	if !strings.EqualFold(connection.Dialect().Name(), "postgres") {
		return nil
	}
	for _, ops := range orm.Operations() {
		pkFields := primaryKeyFields(ops.Schema)
		if len(pkFields) != 1 || !pkFields[0].Auto {
			continue
		}
		table := ops.Schema.Table
		column := pkFields[0].Column
		var existing *string
		rows, err := connection.Query(ctx, `SELECT to_regclass($1)::text`, table)
		if err != nil {
			return fmt.Errorf("fixtures: reset sequence for %s: %w", ops.Name, err)
		}
		if rows.Next() {
			if err := rows.Scan(&existing); err != nil {
				rows.Close()
				return err
			}
		}
		rows.Close()
		if existing == nil {
			continue
		}
		var sequence *string
		rows, err = connection.Query(ctx, `SELECT pg_get_serial_sequence($1, $2)`, table, column)
		if err != nil {
			return fmt.Errorf("fixtures: sequence lookup for %s: %w", ops.Name, err)
		}
		if rows.Next() {
			if err := rows.Scan(&sequence); err != nil {
				rows.Close()
				return err
			}
		}
		rows.Close()
		if sequence == nil {
			continue
		}
		quotedTable := connection.Dialect().QuoteIdent(table)
		quotedColumn := connection.Dialect().QuoteIdent(column)
		statement := fmt.Sprintf(
			`SELECT setval($1, COALESCE(MAX(%s), 1), MAX(%s) IS NOT NULL) FROM %s`,
			quotedColumn, quotedColumn, quotedTable)
		rows, err = connection.Query(ctx, statement, *sequence)
		if err != nil {
			return fmt.Errorf("fixtures: reset sequence for %s: %w", ops.Name, err)
		}
		rows.Close()
	}
	return nil
}
