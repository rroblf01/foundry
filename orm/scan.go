package orm

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v2/db"
)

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
		target := value.FieldByIndex(field.Index)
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

// scanFields scans the current row into value using exactly the given fields.
func (m *ModelMeta) scanFields(rows db.Rows, value reflect.Value, fields []*Field) error {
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
	m.attach(value)
	return nil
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
		target := value.FieldByIndex(field.Index)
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
