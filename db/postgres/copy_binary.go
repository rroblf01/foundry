package postgres

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"github.com/rroblf01/foundry/v2/db"
)

// CopyBinaryValue encodes one value in PostgreSQL binary COPY format. Integers
// are encoded as 8-byte BIGINT values, floats as 8-byte doubles, booleans as
// one byte and times as microseconds since 2000-01-01 UTC.
func CopyBinaryValue(value any) ([]byte, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case bool:
		if typed {
			return []byte{1}, nil
		}
		return []byte{0}, nil
	case int:
		return encodeCopyInt(int64(typed)), nil
	case int8:
		return encodeCopyInt(int64(typed)), nil
	case int16:
		return encodeCopyInt(int64(typed)), nil
	case int32:
		return encodeCopyInt(int64(typed)), nil
	case int64:
		return encodeCopyInt(typed), nil
	case uint:
		return encodeCopyInt(int64(typed)), nil
	case uint8:
		return encodeCopyInt(int64(typed)), nil
	case uint16:
		return encodeCopyInt(int64(typed)), nil
	case uint32:
		return encodeCopyInt(int64(typed)), nil
	case uint64:
		if typed > math.MaxInt64 {
			return nil, fmt.Errorf("postgres: integer %d overflows int64", typed)
		}
		return encodeCopyInt(int64(typed)), nil
	case float32:
		return encodeCopyFloat(float64(typed)), nil
	case float64:
		return encodeCopyFloat(typed), nil
	case string:
		return []byte(typed), nil
	case []byte:
		return append([]byte(nil), typed...), nil
	case time.Time:
		epoch := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		return encodeCopyInt(typed.UTC().Sub(epoch).Microseconds()), nil
	default:
		return nil, fmt.Errorf("postgres: cannot binary-copy %T", value)
	}
}

func encodeCopyInt(value int64) []byte {
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, uint64(value))
	return data
}

func encodeCopyFloat(value float64) []byte {
	data := make([]byte, 8)
	binary.BigEndian.PutUint64(data, math.Float64bits(value))
	return data
}

// EncodeCopyBinary builds the payload expected by COPY ... FROM STDIN WITH
// (FORMAT binary).
func EncodeCopyBinary(rows [][]any) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString("PGCOPY\n\xff\r\n\x00")
	writeInt32(&buffer, 0) // flags
	writeInt32(&buffer, 0) // header extension length
	for rowIndex, row := range rows {
		if len(row) > math.MaxInt16 {
			return nil, fmt.Errorf("postgres: row %d has too many columns", rowIndex)
		}
		writeInt16(&buffer, int16(len(row)))
		for columnIndex, value := range row {
			data, err := CopyBinaryValue(value)
			if err != nil {
				return nil, fmt.Errorf("postgres: row %d column %d: %w", rowIndex, columnIndex, err)
			}
			if data == nil {
				writeInt32(&buffer, -1)
				continue
			}
			writeInt32(&buffer, int32(len(data)))
			buffer.Write(data)
		}
	}
	writeInt16(&buffer, -1)
	return buffer.Bytes(), nil
}

func writeInt16(buffer *bytes.Buffer, value int16) {
	var data [2]byte
	binary.BigEndian.PutUint16(data[:], uint16(value))
	buffer.Write(data[:])
}

func writeInt32(buffer *bytes.Buffer, value int32) {
	var data [4]byte
	binary.BigEndian.PutUint32(data[:], uint32(value))
	buffer.Write(data[:])
}

// CopyFromBinary inserts rows through COPY ... FROM STDIN WITH (FORMAT
// binary).
func (p *Pool) CopyFromBinary(ctx context.Context, table string, columns []string, rows [][]any) (int64, error) {
	statement, err := copyBinaryStatement(p.Dialect(), table, columns)
	if err != nil {
		return 0, err
	}
	payload, err := EncodeCopyBinary(rows)
	if err != nil {
		return 0, err
	}
	return p.CopyFrom(ctx, statement, payload)
}

// CopyFromBinary is the transaction form of Pool.CopyFromBinary.
func (t *tx) CopyFromBinary(ctx context.Context, table string, columns []string, rows [][]any) (int64, error) {
	statement, err := copyBinaryStatement(t.Dialect(), table, columns)
	if err != nil {
		return 0, err
	}
	payload, err := EncodeCopyBinary(rows)
	if err != nil {
		return 0, err
	}
	return t.CopyFrom(ctx, statement, payload)
}

func copyBinaryStatement(dialect db.Dialect, table string, columns []string) (string, error) {
	if table == "" || len(columns) == 0 {
		return "", fmt.Errorf("postgres: binary COPY needs a table and columns")
	}
	var builder bytes.Buffer
	builder.WriteString("COPY ")
	builder.WriteString(dialect.QuoteIdent(table))
	builder.WriteString(" (")
	for i, column := range columns {
		if i > 0 {
			builder.WriteString(", ")
		}
		builder.WriteString(dialect.QuoteIdent(column))
	}
	builder.WriteString(") FROM STDIN WITH (FORMAT binary)")
	return builder.String(), nil
}
