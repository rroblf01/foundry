package fixtures

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/internal/yamlio"
	"github.com/rroblf01/foundry/v3/orm"
)

// NormalizeFormat canonicalizes a fixture format name.
func NormalizeFormat(format string) (string, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "", "json":
		return "json", nil
	case "xml":
		return "xml", nil
	case "yaml", "yml":
		return "yaml", nil
	default:
		return "", fmt.Errorf("fixtures: unsupported format %q (use json, xml or yaml)", format)
	}
}

// DetectFormat guesses the fixture format from its content.
func DetectFormat(data []byte) string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "json"
	}
	switch trimmed[0] {
	case '<':
		return "xml"
	case '[', '{':
		return "json"
	default:
		return "yaml"
	}
}

// LoadFormat restores records from data in the explicit format.
func LoadFormat(ctx context.Context, data []byte, format string) error {
	normalized, err := NormalizeFormat(format)
	if err != nil {
		return err
	}
	if normalized == "json" {
		return loadJSON(ctx, data)
	}
	encoded, _, err := normalizeData(data, normalized)
	if err != nil {
		return err
	}
	return loadJSON(ctx, encoded)
}

// RecordCount returns the number of objects in a fixture in any supported
// format.
func RecordCount(data []byte, format string) (int, error) {
	if strings.TrimSpace(format) == "" {
		format = DetectFormat(data)
	}
	normalized, err := NormalizeFormat(format)
	if err != nil {
		return 0, err
	}
	if normalized == "json" {
		var records []json.RawMessage
		if err := json.Unmarshal(data, &records); err != nil {
			return 0, fmt.Errorf("fixtures: decode JSON: %w", err)
		}
		return len(records), nil
	}
	_, count, err := normalizeData(data, normalized)
	return count, err
}

func normalizeData(data []byte, normalized string) ([]byte, int, error) {
	var records []any
	var err error
	if normalized == "xml" {
		records, err = decodeXML(data)
	} else {
		decoded, decodeErr := yamlio.Unmarshal(data)
		if decodeErr != nil {
			return nil, 0, fmt.Errorf("fixtures: decode YAML: %w", decodeErr)
		}
		records, err = normalizeYAMLRecords(decoded)
	}
	if err != nil {
		return nil, 0, err
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return nil, 0, fmt.Errorf("fixtures: normalize %s: %w", normalized, err)
	}
	return encoded, len(records), nil
}

// ---- XML ----

type xmlFixture struct {
	XMLName xml.Name    `xml:"django-objects"`
	Version string      `xml:"version,attr"`
	Objects []xmlObject `xml:"object"`
}

type xmlObject struct {
	Model  string     `xml:"model,attr"`
	PK     string     `xml:"pk,attr"`
	Fields []xmlField `xml:"field"`
}

type xmlField struct {
	Name     string     `xml:"name,attr"`
	Type     string     `xml:"type,attr"`
	Rel      string     `xml:"rel,attr"`
	To       string     `xml:"to,attr"`
	Null     bool       `xml:"null,attr"`
	Value    string     `xml:",chardata"`
	Children []xmlChild `xml:"object"`
}

type xmlChild struct {
	PK string `xml:"pk,attr"`
}

func encodeXML(records []dumpRecord, indentSize int) ([]byte, error) {
	if indentSize <= 0 {
		indentSize = 2
	}
	indent := strings.Repeat(" ", indentSize)
	var builder strings.Builder
	builder.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	builder.WriteString(`<django-objects version="1.0">` + "\n")
	for _, record := range records {
		ops, _ := findOps(record.Model)
		pkText, err := xmlPK(ops, record.PK)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&builder, "%s<object model=\"%s\" pk=\"%s\">\n", indent, xmlAttr(record.Model), xmlAttr(pkText))
		fieldNames := xmlFieldOrder(ops, record.Fields)
		for _, name := range fieldNames {
			value := record.Fields[name]
			var field orm.SchemaField
			hasField := false
			if ops != nil {
				field, hasField = fieldByName(ops.Schema, name)
				if !hasField {
					for _, relation := range ops.Schema.ManyToMany {
						if relation.Name == name {
							field = orm.SchemaField{Name: relation.Name, Type: "ManyToMany", TargetTable: relation.TargetTable}
							hasField = true
							break
						}
					}
				}
			}
			fmt.Fprintf(&builder, "%s%s<field name=\"%s\"", indent, indent, xmlAttr(name))
			switch {
			case hasField && (field.Type == "ForeignKey" || field.Type == "OneToOne"):
				rel := "ManyToOneRel"
				if field.Type == "OneToOne" {
					rel = "OneToOneRel"
				}
				fmt.Fprintf(&builder, " rel=\"%s\" to=\"%s\"", rel, xmlAttr(tableLabel(field.TargetTable)))
				if value == nil {
					builder.WriteString(" null=\"true\"/>\n")
				} else {
					fmt.Fprintf(&builder, ">%s</field>\n", xmlText(fmt.Sprint(normalizeIDValue(value))))
				}
			case hasField && field.Type == "ManyToMany":
				fmt.Fprintf(&builder, " rel=\"ManyToManyRel\" to=\"%s\">", xmlAttr(tableLabel(field.TargetTable)))
				if items, ok := value.([]any); ok {
					for _, item := range items {
						fmt.Fprintf(&builder, `<object pk="%s"/>`, xmlAttr(fmt.Sprint(normalizeIDValue(item))))
					}
				} else if ints, ok := value.([]int64); ok {
					for _, item := range ints {
						fmt.Fprintf(&builder, `<object pk="%d"/>`, item)
					}
				}
				builder.WriteString("</field>\n")
			default:
				fieldType := "CharField"
				if hasField {
					fieldType = field.Type
				}
				fmt.Fprintf(&builder, " type=\"%s\"", xmlAttr(fieldType))
				if value == nil {
					builder.WriteString(" null=\"true\"/>\n")
				} else {
					fmt.Fprintf(&builder, ">%s</field>\n", xmlText(xmlScalarValue(value)))
				}
			}
		}
		builder.WriteString(indent + "</object>\n")
	}
	builder.WriteString("</django-objects>\n")
	return []byte(builder.String()), nil
}

func xmlFieldOrder(ops *orm.Ops, fields map[string]any) []string {
	if ops == nil {
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return keys
	}
	out := make([]string, 0, len(fields))
	for _, field := range ops.Schema.Fields {
		if _, ok := fields[field.Name]; ok {
			out = append(out, field.Name)
		}
	}
	for _, relation := range ops.Schema.ManyToMany {
		if _, ok := fields[relation.Name]; ok {
			out = append(out, relation.Name)
		}
	}
	return out
}

func xmlPK(ops *orm.Ops, pk any) (string, error) {
	if pk == nil {
		return "null", nil
	}
	if ops != nil {
		fields := primaryKeyFields(ops.Schema)
		if len(fields) > 1 {
			encoded, err := json.Marshal(pk)
			if err != nil {
				return "", err
			}
			return string(encoded), nil
		}
		if len(fields) == 1 {
			if field, ok := fieldByName(ops.Schema, fields[0].Name); ok && field.Type == "UUIDField" {
				return fmt.Sprint(pk), nil
			}
		}
	}
	return fmt.Sprint(normalizeIDValue(pk)), nil
}

func unwrapFixtureValue(value any) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	return rv.Interface()
}

func xmlScalarValue(value any) string {
	switch typed := unwrapFixtureValue(value).(type) {
	case nil:
		return ""
	case string:
		return typed
	case []byte:
		return base64.StdEncoding.EncodeToString(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case map[string]any, []any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(encoded)
	default:
		return fmt.Sprint(typed)
	}
}

func xmlText(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

func xmlAttr(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	value = strings.ReplaceAll(value, `"`, "&quot;")
	value = strings.ReplaceAll(value, "'", "&apos;")
	return value
}

func decodeXML(data []byte) ([]any, error) {
	var fixture xmlFixture
	if err := xml.Unmarshal(data, &fixture); err != nil {
		return nil, fmt.Errorf("fixtures: decode XML: %w", err)
	}
	records := make([]any, 0, len(fixture.Objects))
	for _, object := range fixture.Objects {
		ops, _ := findOps(object.Model)
		fields := make(map[string]any)
		for _, xf := range object.Fields {
			var raw any
			field, hasField := orm.SchemaField{}, false
			if ops != nil {
				field, hasField = fieldByName(ops.Schema, xf.Name)
				if !hasField {
					for _, relation := range ops.Schema.ManyToMany {
						if relation.Name == xf.Name {
							field = orm.SchemaField{Name: relation.Name, Type: "ManyToMany", TargetTable: relation.TargetTable}
							hasField = true
							break
						}
					}
				}
			}
			switch {
			case xf.Null:
				raw = nil
			case xf.Rel == "ManyToManyRel" || (hasField && field.Type == "ManyToMany"):
				values := make([]any, 0, len(xf.Children))
				for _, child := range xf.Children {
					values = append(values, parseXMLScalar(child.PK, "BigIntegerField"))
				}
				if len(values) == 0 && strings.TrimSpace(xf.Value) != "" {
					var parsed []any
					if err := json.Unmarshal([]byte(strings.TrimSpace(xf.Value)), &parsed); err == nil {
						values = parsed
					} else {
						for _, token := range strings.Split(xf.Value, ",") {
							if trimmed := strings.TrimSpace(token); trimmed != "" {
								values = append(values, parseXMLScalar(trimmed, "BigIntegerField"))
							}
						}
					}
				}
				raw = values
			case xf.Rel != "" || (hasField && (field.Type == "ForeignKey" || field.Type == "OneToOne")):
				raw = parseXMLRelation(xf.Value, field)
			default:
				fieldType := xf.Type
				if hasField && field.Type != "" {
					fieldType = field.Type
				}
				raw = parseXMLScalar(xf.Value, fieldType)
			}
			fields[xf.Name] = raw
		}
		var pk any
		if object.PK == "" || object.PK == "null" {
			pk = nil
		} else {
			fieldsMeta := primaryKeyFields(opsSchema(ops))
			pkType := "BigIntegerField"
			if len(fieldsMeta) == 1 {
				pkType = fieldsMeta[0].Type
			}
			pk = parseXMLScalar(object.PK, pkType)
		}
		records = append(records, map[string]any{
			"model":  object.Model,
			"pk":     pk,
			"fields": fields,
		})
	}
	return records, nil
}

func opsSchema(ops *orm.Ops) orm.SchemaModel {
	if ops == nil {
		return orm.SchemaModel{}
	}
	return ops.Schema
}

func parseXMLRelation(text string, field orm.SchemaField) any {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	typeName := "BigIntegerField"
	if target := opsForTable(field.TargetTable); target != nil {
		fields := primaryKeyFields(target.Schema)
		if len(fields) == 1 {
			typeName = fields[0].Type
		}
	}
	return parseXMLScalar(text, typeName)
}

func parseXMLScalar(text, fieldType string) any {
	text = strings.TrimSpace(text)
	switch fieldType {
	case "BooleanField":
		return strings.EqualFold(text, "true") || text == "1" || strings.EqualFold(text, "on")
	case "IntegerField", "BigIntegerField", "SmallIntegerField", "PositiveIntegerField",
		"PositiveBigIntegerField", "PositiveSmallIntegerField", "AutoField", "BigAutoField",
		"ForeignKey", "OneToOne", "ManyToMany":
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
		return text
	case "FloatField", "DecimalField":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
		return text
	case "JSONField", "ArrayField", "HStoreField", "RangeField":
		var parsed any
		if err := json.Unmarshal([]byte(text), &parsed); err == nil {
			return parsed
		}
		return text
	default:
		return text
	}
}

// ---- YAML ----

func encodeYAML(records []dumpRecord) ([]byte, error) {
	items := make([]any, 0, len(records))
	for _, record := range records {
		ops, _ := findOps(record.Model)
		fieldMap := yamlio.OrderedMap{}
		for _, name := range xmlFieldOrder(ops, record.Fields) {
			fieldMap = append(fieldMap, yamlio.Entry{Key: name, Value: yamlValue(record.Fields[name])})
		}
		items = append(items, yamlio.OrderedMap{
			{Key: "model", Value: record.Model},
			{Key: "pk", Value: yamlValue(record.PK)},
			{Key: "fields", Value: fieldMap},
		})
	}
	return yamlio.Marshal(items)
}

func yamlValue(value any) any {
	value = unwrapFixtureValue(value)
	switch typed := value.(type) {
	case nil:
		return nil
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case []byte:
		return base64.StdEncoding.EncodeToString(typed)
	case []string:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = typed[i]
		}
		return out
	case []int64:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = typed[i]
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = yamlValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = yamlValue(typed[i])
		}
		return out
	default:
		return typed
	}
}

func normalizeYAMLRecords(decoded any) ([]any, error) {
	switch typed := decoded.(type) {
	case nil:
		return []any{}, nil
	case []any:
		records := make([]any, 0, len(typed))
		for _, item := range typed {
			mapping, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("fixtures: YAML fixture entry must be a mapping")
			}
			record, err := normalizeYAMLRecord(mapping)
			if err != nil {
				return nil, err
			}
			records = append(records, record)
		}
		return records, nil
	case map[string]any:
		record, err := normalizeYAMLRecord(typed)
		if err != nil {
			return nil, err
		}
		return []any{record}, nil
	default:
		return nil, fmt.Errorf("fixtures: unexpected YAML root %T", decoded)
	}
}

func normalizeYAMLRecord(mapping map[string]any) (map[string]any, error) {
	modelValue, ok := mapping["model"]
	if !ok {
		return nil, fmt.Errorf("fixtures: YAML fixture entry missing model")
	}
	fields, _ := mapping["fields"].(map[string]any)
	if fields == nil {
		fields = map[string]any{}
	}
	return map[string]any{
		"model":  fmt.Sprint(modelValue),
		"pk":     normalizeYAMLValue(mapping["pk"]),
		"fields": normalizeYAMLValue(fields),
	}, nil
}

func normalizeYAMLValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = normalizeYAMLValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = normalizeYAMLValue(typed[i])
		}
		return out
	default:
		return typed
	}
}

func fieldByName(schema orm.SchemaModel, name string) (orm.SchemaField, bool) {
	for _, field := range schema.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return orm.SchemaField{}, false
}

func tableLabel(table string) string {
	if ops := opsForTable(table); ops != nil {
		return modelLabel(ops)
	}
	return table
}

func normalizeIDValue(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed)
		}
	}
	return value
}
