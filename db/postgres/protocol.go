package postgres

import (
	"bytes"
	"encoding"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

// PostgreSQL type OIDs used when decoding text results.
const (
	oidBool        = 16
	oidBytea       = 17
	oidChar        = 18
	oidName        = 19
	oidInt8        = 20
	oidInt2        = 21
	oidInt4        = 23
	oidText        = 25
	oidOID         = 26
	oidJSON        = 114
	oidFloat4      = 700
	oidFloat8      = 701
	oidUnknown     = 705
	oidBPChar      = 1042
	oidVarchar     = 1043
	oidDate        = 1082
	oidTime        = 1083
	oidTimestamp   = 1114
	oidTimestamptz = 1184
	oidInterval    = 1186
	oidNumeric     = 1700
	oidUUID        = 2950
	oidJSONB       = 3802
	oidInet        = 869
	oidCIDR        = 650

	oidBoolArray        = 1000
	oidByteaArray       = 1001
	oidInt2Array        = 1005
	oidInt4Array        = 1007
	oidTextArray        = 1009
	oidVarcharArray     = 1015
	oidInt8Array        = 1016
	oidFloat4Array      = 1021
	oidFloat8Array      = 1022
	oidUUIDArray        = 2951
	oidJSONArray        = 199
	oidJSONBArray       = 3807
	oidDateArray        = 1182
	oidTimestampArray   = 1115
	oidTimestamptzArray = 1185
	oidNumericArray     = 1231
	oidInetArray        = 1041
	oidCIDRArray        = 651
)

// field is one entry of a RowDescription message.
type field struct {
	name     string
	tableOID uint32
	attr     int16
	typeOID  uint32
	typeSize int16
	typeMod  int32
	format   int16
}

func parseInt16(b []byte) int16 { return int16(binary.BigEndian.Uint16(b)) }
func parseInt32(b []byte) int32 { return int32(binary.BigEndian.Uint32(b)) }

func readCString(b []byte, off int) (string, int, error) {
	for i := off; i < len(b); i++ {
		if b[i] == 0 {
			return string(b[off:i]), i + 1, nil
		}
	}
	return "", 0, fmt.Errorf("postgres: unterminated string in message")
}

func parseRowDescription(body []byte) ([]field, error) {
	if len(body) < 2 {
		return nil, fmt.Errorf("postgres: short RowDescription")
	}
	count := int(parseInt16(body))
	off := 2
	fields := make([]field, 0, count)
	for i := 0; i < count; i++ {
		name, next, err := readCString(body, off)
		if err != nil {
			return nil, err
		}
		off = next
		if off+18 > len(body) {
			return nil, fmt.Errorf("postgres: truncated RowDescription")
		}
		f := field{
			name:     name,
			tableOID: binary.BigEndian.Uint32(body[off:]),
			attr:     parseInt16(body[off+4:]),
			typeOID:  binary.BigEndian.Uint32(body[off+6:]),
			typeSize: parseInt16(body[off+10:]),
			typeMod:  parseInt32(body[off+12:]),
			format:   parseInt16(body[off+16:]),
		}
		off += 18
		fields = append(fields, f)
	}
	return fields, nil
}

func columnNames(fields []field) []string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.name
	}
	return names
}

// parseDataRow splits a DataRow payload into raw column values. A nil entry
// represents SQL NULL.
func parseDataRow(body []byte) ([][]byte, error) {
	if len(body) < 2 {
		return nil, fmt.Errorf("postgres: short DataRow")
	}
	count := int(parseInt16(body))
	off := 2
	values := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		if off+4 > len(body) {
			return nil, fmt.Errorf("postgres: truncated DataRow")
		}
		length := parseInt32(body[off:])
		off += 4
		if length == -1 {
			values = append(values, nil)
			continue
		}
		if length < 0 || off+int(length) > len(body) {
			return nil, fmt.Errorf("postgres: invalid DataRow column length %d", length)
		}
		values = append(values, body[off:off+int(length)])
		off += int(length)
	}
	return values, nil
}

// decodeDataRow parses a DataRow body and decodes each column in one pass,
// avoiding the temporary [][]byte slice used by parseDataRow/decodeRow.
func decodeDataRow(fields []field, body []byte, types map[uint32]typeInfo, decoders map[string]TypeDecoder) ([]any, error) {
	if len(body) < 2 {
		return nil, fmt.Errorf("postgres: short DataRow")
	}
	count := int(parseInt16(body))
	if count != len(fields) {
		return nil, fmt.Errorf("postgres: row has %d columns, description has %d", count, len(fields))
	}
	values := make([]any, count)
	off := 2
	for i := 0; i < count; i++ {
		if off+4 > len(body) {
			return nil, fmt.Errorf("postgres: truncated DataRow")
		}
		length := parseInt32(body[off:])
		off += 4
		if length == -1 {
			values[i] = nil
			continue
		}
		if length < 0 || off+int(length) > len(body) {
			return nil, fmt.Errorf("postgres: invalid DataRow column length %d", length)
		}
		value, err := decodeColumn(fields[i], body[off:off+int(length)], types, decoders)
		if err != nil {
			return nil, fmt.Errorf("postgres: column %q: %w", fields[i].name, err)
		}
		values[i] = value
		off += int(length)
	}
	return values, nil
}

func decodeRow(fields []field, raw [][]byte) ([]any, error) {
	return decodeRowWithTypes(fields, raw, nil, nil)
}

func decodeRowWithTypes(fields []field, raw [][]byte, types map[uint32]typeInfo, decoders map[string]TypeDecoder) ([]any, error) {
	if len(raw) != len(fields) {
		return nil, fmt.Errorf("postgres: row has %d columns, description has %d", len(raw), len(fields))
	}
	values := make([]any, len(raw))
	for i := range raw {
		v, err := decodeColumn(fields[i], raw[i], types, decoders)
		if err != nil {
			return nil, fmt.Errorf("postgres: column %q: %w", fields[i].name, err)
		}
		values[i] = v
	}
	return values, nil
}

func decodeText(oid uint32, raw []byte) (any, error) {
	return decodeTextAs(oid, typeInfo{}, raw, nil, nil)
}

func decodeColumn(f field, raw []byte, types map[uint32]typeInfo, decoders map[string]TypeDecoder) (any, error) {
	if f.format == 1 {
		return decodeBinary(f.typeOID, raw)
	}
	return decodeTextAs(f.typeOID, types[f.typeOID], raw, types, decoders)
}

func binaryResultOID(oid uint32) bool {
	switch oid {
	case oidBool, oidBytea, oidChar, oidName, oidInt2, oidInt4, oidInt8, oidOID,
		oidText, oidFloat4, oidFloat8, oidBPChar, oidVarchar, oidDate,
		oidTimestamp, oidTimestamptz, oidUUID:
		return true
	}
	return false
}

// decodeBinary decodes common PostgreSQL binary-format scalar values. Other
// types are requested in text format by resultFormats.
func decodeBinary(oid uint32, raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	switch oid {
	case oidBool:
		if len(raw) != 1 {
			return nil, fmt.Errorf("postgres: invalid bool length %d", len(raw))
		}
		return raw[0] != 0, nil
	case oidInt2:
		if len(raw) != 2 {
			return nil, fmt.Errorf("postgres: invalid int2 length %d", len(raw))
		}
		return int64(int16(binary.BigEndian.Uint16(raw))), nil
	case oidInt4:
		if len(raw) != 4 {
			return nil, fmt.Errorf("postgres: invalid int4 length %d", len(raw))
		}
		return int64(int32(binary.BigEndian.Uint32(raw))), nil
	case oidInt8:
		if len(raw) != 8 {
			return nil, fmt.Errorf("postgres: invalid int8 length %d", len(raw))
		}
		return int64(binary.BigEndian.Uint64(raw)), nil
	case oidOID:
		if len(raw) != 4 {
			return nil, fmt.Errorf("postgres: invalid oid length %d", len(raw))
		}
		return int64(binary.BigEndian.Uint32(raw)), nil
	case oidFloat4:
		if len(raw) != 4 {
			return nil, fmt.Errorf("postgres: invalid float4 length %d", len(raw))
		}
		return float64(math.Float32frombits(binary.BigEndian.Uint32(raw))), nil
	case oidFloat8:
		if len(raw) != 8 {
			return nil, fmt.Errorf("postgres: invalid float8 length %d", len(raw))
		}
		return math.Float64frombits(binary.BigEndian.Uint64(raw)), nil
	case oidText, oidVarchar, oidBPChar, oidName, oidUnknown, oidChar:
		return string(raw), nil
	case oidBytea:
		return append([]byte(nil), raw...), nil
	case oidUUID:
		if len(raw) != 16 {
			return nil, fmt.Errorf("postgres: invalid uuid length %d", len(raw))
		}
		return formatUUID(raw), nil
	case oidDate:
		if len(raw) != 4 {
			return nil, fmt.Errorf("postgres: invalid date length %d", len(raw))
		}
		days := int32(binary.BigEndian.Uint32(raw))
		if days == math.MaxInt32 {
			return "infinity", nil
		}
		if days == math.MinInt32 {
			return "-infinity", nil
		}
		return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(days)), nil
	case oidTimestamp, oidTimestamptz:
		if len(raw) != 8 {
			return nil, fmt.Errorf("postgres: invalid timestamp length %d", len(raw))
		}
		micros := int64(binary.BigEndian.Uint64(raw))
		if micros == math.MaxInt64 {
			return "infinity", nil
		}
		if micros == math.MinInt64 {
			return "-infinity", nil
		}
		seconds := micros / 1_000_000
		remainder := micros % 1_000_000
		if remainder < 0 {
			seconds--
			remainder += 1_000_000
		}
		// PostgreSQL's timestamp epoch is 2000-01-01 UTC (946684800 Unix).
		return time.Unix(946684800+seconds, remainder*1000).UTC(), nil
	default:
		return nil, fmt.Errorf("postgres: binary decoding is not supported for OID %d", oid)
	}
}

func formatUUID(raw []byte) string {
	var out [36]byte
	hex.Encode(out[0:8], raw[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], raw[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], raw[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], raw[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], raw[10:16])
	return string(out[:])
}

func decodeTextAs(oid uint32, info typeInfo, raw []byte, types map[uint32]typeInfo, decoders map[string]TypeDecoder) (any, error) {
	if raw == nil {
		return nil, nil
	}
	// PostgreSQL sends everything in text format, which is universal and easy
	// to inspect. Numeric values keep their string form to avoid precision
	// loss.
	s := string(raw)
	if info.name != "" {
		if decoder, ok := decoders[info.name]; ok && decoder != nil {
			// The connection reuses its read buffer for subsequent messages.
			// Give custom decoders an owned copy so returning raw or a slice of
			// it remains valid after the next row is read.
			return decoder(bytes.Clone(raw))
		}
		switch info.name {
		case "hstore":
			return decodeHstore(s)
		case "citext", "ltree":
			return s, nil
		case "vector", "halfvec":
			return decodeVector(s)
		case "geometry", "geography":
			return decodeGeometry(s)
		case "raster":
			return decodeRaster(s)
		case "_hstore", "_citext", "_ltree":
			element := types[info.element]
			return decodeArrayAs(s, info.element, element.name, types, decoders)
		}
	}
	switch oid {
	case oidBool:
		return s == "t" || s == "true", nil
	case oidInt2, oidInt4, oidInt8, oidOID:
		return strconv.ParseInt(s, 10, 64)
	case oidFloat4, oidFloat8:
		return strconv.ParseFloat(s, 64)
	case oidNumeric:
		return s, nil
	case oidBytea:
		if strings.HasPrefix(s, `\x`) {
			return decodeHex(s[2:])
		}
		return []byte(s), nil
	case oidDate:
		if s == "infinity" || s == "-infinity" {
			return s, nil
		}
		return time.Parse("2006-01-02", s)
	case oidTimestamp, oidTimestamptz:
		if s == "infinity" || s == "-infinity" {
			return s, nil
		}
		return db.ParseTime(s)
	case oidTime, oidInterval:
		return s, nil
	case oidJSON, oidJSONB:
		return []byte(s), nil
	case oidUUID:
		return s, nil
	case oidInet, oidCIDR:
		return s, nil
	case oidBoolArray:
		return decodeArray(s, oidBool)
	case oidByteaArray:
		return decodeArray(s, oidBytea)
	case oidInt2Array:
		return decodeArray(s, oidInt2)
	case oidInt4Array:
		return decodeArray(s, oidInt4)
	case oidInt8Array:
		return decodeArray(s, oidInt8)
	case oidTextArray:
		return decodeArray(s, oidText)
	case oidVarcharArray:
		return decodeArray(s, oidVarchar)
	case oidFloat4Array:
		return decodeArray(s, oidFloat4)
	case oidFloat8Array:
		return decodeArray(s, oidFloat8)
	case oidUUIDArray:
		return decodeArray(s, oidUUID)
	case oidJSONArray:
		return decodeArray(s, oidJSON)
	case oidJSONBArray:
		return decodeArray(s, oidJSONB)
	case oidDateArray:
		return decodeArray(s, oidDate)
	case oidTimestampArray:
		return decodeArray(s, oidTimestamp)
	case oidTimestamptzArray:
		return decodeArray(s, oidTimestamptz)
	case oidNumericArray:
		return decodeArray(s, oidNumeric)
	case oidInetArray:
		return decodeArray(s, oidInet)
	case oidCIDRArray:
		return decodeArray(s, oidCIDR)
	default:
		// text, varchar, char, uuid, json/jsonb, name, unknown and everything
		// else are returned as strings.
		return s, nil
	}
}

func decodeArray(text string, elementOID uint32) ([]any, error) {
	return decodeArrayAs(text, elementOID, "", nil, nil)
}

func decodeArrayAs(text string, elementOID uint32, elementName string, types map[uint32]typeInfo, decoders map[string]TypeDecoder) ([]any, error) {
	text = strings.TrimSpace(text)
	if len(text) < 2 || text[0] != '{' || text[len(text)-1] != '}' {
		return nil, fmt.Errorf("postgres: invalid array literal")
	}
	body := text[1 : len(text)-1]
	if strings.TrimSpace(body) == "" {
		return []any{}, nil
	}
	var raw []any
	for len(body) > 0 {
		body = strings.TrimLeft(body, " ")
		if len(body) == 0 {
			break
		}
		if body[0] == '"' {
			body = body[1:]
			var builder strings.Builder
			closed := false
			for len(body) > 0 {
				c := body[0]
				body = body[1:]
				switch c {
				case '\\':
					if len(body) > 0 {
						builder.WriteByte(body[0])
						body = body[1:]
					}
				case '"':
					closed = true
				default:
					builder.WriteByte(c)
				}
				if closed {
					break
				}
			}
			if !closed {
				return nil, fmt.Errorf("postgres: unterminated array element")
			}
			raw = append(raw, builder.String())
		} else {
			end := 0
			for end < len(body) && body[end] != ',' {
				end++
			}
			value := strings.TrimSpace(body[:end])
			body = body[end:]
			if strings.EqualFold(value, "NULL") {
				raw = append(raw, nil)
			} else {
				raw = append(raw, value)
			}
		}
		if len(body) > 0 {
			if body[0] != ',' {
				return nil, fmt.Errorf("postgres: malformed array literal")
			}
			body = body[1:]
		}
	}
	out := make([]any, len(raw))
	for i, value := range raw {
		if value == nil {
			continue
		}
		decoded, err := decodeTextAs(elementOID, typeInfo{name: elementName}, []byte(value.(string)), types, decoders)
		if err != nil {
			return nil, err
		}
		out[i] = decoded
	}
	return out, nil
}

func decodeHstore(text string) (map[string]*string, error) {
	out := make(map[string]*string)
	offset := 0
	for offset < len(text) {
		for offset < len(text) && (text[offset] == ' ' || text[offset] == ',') {
			offset++
		}
		if offset >= len(text) {
			break
		}
		key, next, err := hstoreString(text, offset)
		if err != nil {
			return nil, err
		}
		offset = next
		if !strings.HasPrefix(text[offset:], "=>") {
			return nil, fmt.Errorf("postgres: invalid hstore literal")
		}
		offset += 2
		if strings.HasPrefix(text[offset:], "NULL") {
			out[key] = nil
			offset += 4
			continue
		}
		value, next, err := hstoreString(text, offset)
		if err != nil {
			return nil, err
		}
		out[key] = &value
		offset = next
	}
	return out, nil
}

func hstoreString(text string, offset int) (string, int, error) {
	if offset >= len(text) || text[offset] != '"' {
		return "", 0, fmt.Errorf("postgres: invalid hstore string")
	}
	offset++
	var builder strings.Builder
	for offset < len(text) {
		c := text[offset]
		offset++
		switch c {
		case '\\':
			if offset < len(text) {
				builder.WriteByte(text[offset])
				offset++
			}
		case '"':
			return builder.String(), offset, nil
		default:
			builder.WriteByte(c)
		}
	}
	return "", 0, fmt.Errorf("postgres: unterminated hstore string")
}

// Point is a PostGIS coordinate. Z and M are meaningful when the owning
// Geometry reports HasZ or HasM.
type Point struct {
	X float64
	Y float64
	Z float64
	M float64
}

// Geometry stores PostGIS EWKB, its optional SRID and a simple structural
// view for Point, LineString and Polygon values.
type Geometry struct {
	EWKB   []byte
	SRID   int32
	Code   uint32
	Kind   string
	HasZ   bool
	HasM   bool
	Points [][]Point
	Parts  []Geometry
}

// String renders the hex EWKB expected by PostGIS.
func (g Geometry) String() string { return hex.EncodeToString(g.EWKB) }

// Area returns the polygon area in coordinate units. Lines and points return
// zero; multipolygons and collections sum their parts.
func (g Geometry) Area() float64 {
	switch g.Kind {
	case "Polygon":
		return polygonArea(g.Points)
	case "MultiPolygon", "GeometryCollection":
		area := 0.0
		for _, part := range g.Parts {
			area += part.Area()
		}
		return area
	}
	return 0
}

// Length returns the line length or polygon perimeter. Points return zero.
func (g Geometry) Length() float64 {
	switch g.Kind {
	case "LineString":
		if len(g.Points) == 1 {
			return lineLength(g.Points[0])
		}
	case "Polygon":
		length := 0.0
		for _, ring := range g.Points {
			length += ringLength(ring)
		}
		return length
	case "MultiLineString", "MultiPolygon", "GeometryCollection":
		length := 0.0
		for _, part := range g.Parts {
			length += part.Length()
		}
		return length
	}
	return 0
}

// Contains reports whether every coordinate of other lies inside g. It is
// exact for points inside polygons and vertex-based for larger geometries.
func (g Geometry) Contains(other Geometry) bool {
	if g.IsEmpty() || other.IsEmpty() {
		return false
	}
	points := other.allPoints()
	if len(points) == 0 {
		return false
	}
	switch g.Kind {
	case "Point":
		if other.Kind != "Point" || len(points) != 1 {
			return false
		}
		origin := g.Points[0][0]
		return points[0].X == origin.X && points[0].Y == origin.Y
	case "Polygon":
		for _, point := range points {
			if !g.containsPoint(point) {
				return false
			}
		}
		return true
	case "MultiPolygon", "GeometryCollection":
		for _, point := range points {
			found := false
			for _, part := range g.Parts {
				if part.containsPoint(point) || part.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	return false
}

func (g Geometry) allPoints() []Point {
	var points []Point
	for _, ring := range g.Points {
		points = append(points, ring...)
	}
	for _, part := range g.Parts {
		points = append(points, part.allPoints()...)
	}
	return points
}

func (g Geometry) containsPoint(point Point) bool {
	if g.Kind != "Polygon" || len(g.Points) == 0 {
		return false
	}
	if !ringContains(g.Points[0], point) {
		return false
	}
	for _, hole := range g.Points[1:] {
		if ringContains(hole, point) {
			return false
		}
	}
	return true
}

func ringContains(ring []Point, point Point) bool {
	inside := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		xi, yi := ring[i].X, ring[i].Y
		xj, yj := ring[j].X, ring[j].Y
		if (yi > point.Y) != (yj > point.Y) &&
			point.X < (xj-xi)*(point.Y-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

func polygonArea(rings [][]Point) float64 {
	if len(rings) == 0 {
		return 0
	}
	area := math.Abs(signedArea(rings[0]))
	for _, hole := range rings[1:] {
		area -= math.Abs(signedArea(hole))
	}
	if area < 0 {
		return 0
	}
	return area
}

func signedArea(ring []Point) float64 {
	if len(ring) < 3 {
		return 0
	}
	sum := 0.0
	for i := range ring {
		next := (i + 1) % len(ring)
		sum += ring[i].X*ring[next].Y - ring[next].X*ring[i].Y
	}
	return sum / 2
}

func lineLength(line []Point) float64 {
	length := 0.0
	for i := 0; i+1 < len(line); i++ {
		length += math.Hypot(line[i+1].X-line[i].X, line[i+1].Y-line[i].Y)
	}
	return length
}

func ringLength(ring []Point) float64 {
	length := 0.0
	for i := 0; i+1 < len(ring); i++ {
		dx := ring[i+1].X - ring[i].X
		dy := ring[i+1].Y - ring[i].Y
		length += math.Hypot(dx, dy)
	}
	if len(ring) > 2 {
		dx := ring[0].X - ring[len(ring)-1].X
		dy := ring[0].Y - ring[len(ring)-1].Y
		length += math.Hypot(dx, dy)
	}
	return length
}

// Distance returns the minimum 2D distance between two geometries. Empty
// geometries return +Inf.
func (g Geometry) Distance(other Geometry) float64 {
	if g.IsEmpty() || other.IsEmpty() {
		return math.Inf(1)
	}
	if g.Intersects(other) {
		return 0
	}
	minimum := math.Inf(1)
	for _, left := range g.allPoints() {
		for _, right := range other.allPoints() {
			if distance := math.Hypot(left.X-right.X, left.Y-right.Y); distance < minimum {
				minimum = distance
			}
		}
	}
	for _, left := range g.segments() {
		for _, right := range other.segments() {
			if distance := segmentDistance(left[0], left[1], right[0], right[1]); distance < minimum {
				minimum = distance
			}
		}
	}
	for _, point := range g.allPoints() {
		for _, segment := range other.segments() {
			if distance := pointSegmentDistance(point, segment[0], segment[1]); distance < minimum {
				minimum = distance
			}
		}
	}
	for _, point := range other.allPoints() {
		for _, segment := range g.segments() {
			if distance := pointSegmentDistance(point, segment[0], segment[1]); distance < minimum {
				minimum = distance
			}
		}
	}
	return minimum
}

func segmentDistance(a, b, c, d Point) float64 {
	if segmentsIntersect(a, b, c, d) {
		return 0
	}
	distance := pointSegmentDistance(a, c, d)
	if value := pointSegmentDistance(b, c, d); value < distance {
		distance = value
	}
	if value := pointSegmentDistance(c, a, b); value < distance {
		distance = value
	}
	if value := pointSegmentDistance(d, a, b); value < distance {
		distance = value
	}
	return distance
}

func pointSegmentDistance(point, start, end Point) float64 {
	dx := end.X - start.X
	dy := end.Y - start.Y
	lengthSquared := dx*dx + dy*dy
	if lengthSquared == 0 {
		return math.Hypot(point.X-start.X, point.Y-start.Y)
	}
	t := ((point.X-start.X)*dx + (point.Y-start.Y)*dy) / lengthSquared
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	x := start.X + t*dx
	y := start.Y + t*dy
	return math.Hypot(point.X-x, point.Y-y)
}

// Intersects reports whether two geometries overlap or touch.
func (g Geometry) Intersects(other Geometry) bool {
	if g.IsEmpty() || other.IsEmpty() {
		return false
	}
	minX, minY, maxX, maxY, ok := g.BoundingBox()
	if !ok {
		return false
	}
	otherMinX, otherMinY, otherMaxX, otherMaxY, otherOK := other.BoundingBox()
	if !otherOK || maxX < otherMinX || otherMaxX < minX || maxY < otherMinY || otherMaxY < minY {
		return false
	}
	if g.Contains(other) || other.Contains(g) {
		return true
	}
	for _, point := range g.allPoints() {
		if other.containsPointOrPoint(point) {
			return true
		}
	}
	for _, point := range other.allPoints() {
		if g.containsPointOrPoint(point) {
			return true
		}
	}
	for _, left := range g.segments() {
		for _, right := range other.segments() {
			if segmentsIntersect(left[0], left[1], right[0], right[1]) {
				return true
			}
		}
	}
	return false
}

func (g Geometry) containsPointOrPoint(point Point) bool {
	if g.Kind == "Point" {
		if len(g.Points) != 1 || len(g.Points[0]) != 1 {
			return false
		}
		origin := g.Points[0][0]
		return origin.X == point.X && origin.Y == point.Y
	}
	if g.containsPoint(point) {
		return true
	}
	for _, part := range g.Parts {
		if part.containsPointOrPoint(point) {
			return true
		}
	}
	return false
}

func (g Geometry) segments() [][2]Point {
	var segments [][2]Point
	closeRings := g.Kind == "Polygon"
	for _, ring := range g.Points {
		for i := 0; i+1 < len(ring); i++ {
			segments = append(segments, [2]Point{ring[i], ring[i+1]})
		}
		if closeRings && len(ring) > 1 {
			segments = append(segments, [2]Point{ring[len(ring)-1], ring[0]})
		}
	}
	for _, part := range g.Parts {
		segments = append(segments, part.segments()...)
	}
	return segments
}

func segmentsIntersect(a, b, c, d Point) bool {
	orientation := func(p, q, r Point) float64 {
		return (q.Y-p.Y)*(r.X-q.X) - (q.X-p.X)*(r.Y-q.Y)
	}
	o1 := orientation(a, b, c)
	o2 := orientation(a, b, d)
	o3 := orientation(c, d, a)
	o4 := orientation(c, d, b)
	const epsilon = 1e-9
	if (o1 > epsilon && o2 < -epsilon || o1 < -epsilon && o2 > epsilon) &&
		(o3 > epsilon && o4 < -epsilon || o3 < -epsilon && o4 > epsilon) {
		return true
	}
	onSegment := func(p, q, r Point) bool {
		return q.X >= math.Min(p.X, r.X)-epsilon && q.X <= math.Max(p.X, r.X)+epsilon &&
			q.Y >= math.Min(p.Y, r.Y)-epsilon && q.Y <= math.Max(p.Y, r.Y)+epsilon
	}
	if math.Abs(o1) <= epsilon && onSegment(a, c, b) {
		return true
	}
	if math.Abs(o2) <= epsilon && onSegment(a, d, b) {
		return true
	}
	if math.Abs(o3) <= epsilon && onSegment(c, a, d) {
		return true
	}
	if math.Abs(o4) <= epsilon && onSegment(c, b, d) {
		return true
	}
	return false
}

// IsEmpty reports whether the geometry has no parsed coordinates.
func (g Geometry) IsEmpty() bool {
	if len(g.Parts) > 0 {
		for _, part := range g.Parts {
			if !part.IsEmpty() {
				return false
			}
		}
		return true
	}
	if len(g.Points) == 0 {
		return true
	}
	for _, ring := range g.Points {
		for _, point := range ring {
			if !math.IsNaN(point.X) && !math.IsNaN(point.Y) {
				return false
			}
		}
	}
	return true
}

// IsCollection reports whether the geometry is a Multi* or GeometryCollection.
func (g Geometry) IsCollection() bool {
	switch g.Kind {
	case "MultiPoint", "MultiLineString", "MultiPolygon", "GeometryCollection":
		return true
	}
	return false
}

// Is3D reports whether the geometry carries Z coordinates.
func (g Geometry) Is3D() bool { return g.HasZ }

// NumGeometries returns the number of components in a collection, or one for
// a simple geometry.
func (g Geometry) NumGeometries() int {
	if len(g.Parts) > 0 {
		return len(g.Parts)
	}
	if g.Kind == "" || g.IsEmpty() {
		return 0
	}
	return 1
}

// NumPoints returns the total number of coordinates.
func (g Geometry) NumPoints() int {
	count := 0
	for _, ring := range g.Points {
		count += len(ring)
	}
	for _, part := range g.Parts {
		count += part.NumPoints()
	}
	return count
}

// BoundingBox returns the 2D bounding box of every parsed coordinate.
func (g Geometry) BoundingBox() (minX, minY, maxX, maxY float64, ok bool) {
	apply := func(point Point) {
		if !ok {
			minX, minY, maxX, maxY = point.X, point.Y, point.X, point.Y
			ok = true
			return
		}
		if point.X < minX {
			minX = point.X
		}
		if point.Y < minY {
			minY = point.Y
		}
		if point.X > maxX {
			maxX = point.X
		}
		if point.Y > maxY {
			maxY = point.Y
		}
	}
	for _, ring := range g.Points {
		for _, point := range ring {
			apply(point)
		}
	}
	for _, part := range g.Parts {
		partMinX, partMinY, partMaxX, partMaxY, partOK := part.BoundingBox()
		if !partOK {
			continue
		}
		apply(Point{X: partMinX, Y: partMinY})
		apply(Point{X: partMaxX, Y: partMaxY})
	}
	return minX, minY, maxX, maxY, ok
}

// Dimensions returns 2, 3 or 4 depending on the Z and M flags.
func (g Geometry) Dimensions() int {
	dimensions := 2
	if g.HasZ {
		dimensions++
	}
	if g.HasM {
		dimensions++
	}
	return dimensions
}

// MarshalText implements encoding.TextMarshaler for query parameters. A
// structured geometry without EWKB is sent as EWKT, which PostGIS accepts.
func (g Geometry) MarshalText() ([]byte, error) {
	if len(g.EWKB) == 0 && g.Kind != "" {
		return []byte(g.EWKT()), nil
	}
	return []byte(g.String()), nil
}

func decodeGeometry(text string) (Geometry, error) {
	text = strings.TrimSpace(text)
	data, err := hex.DecodeString(text)
	if err != nil {
		return Geometry{}, fmt.Errorf("postgres: invalid geometry hex: %w", err)
	}
	geometry, _, err := parseGeometryAt(data, 0)
	if err != nil {
		return Geometry{}, err
	}
	geometry.EWKB = data
	return geometry, nil
}

func parseGeometryAt(data []byte, offset int) (Geometry, int, error) {
	return parseNestedGeometry(data, offset, 0)
}

func parseNestedGeometry(data []byte, offset, depth int) (Geometry, int, error) {
	if depth > maxGeometryDepth {
		return Geometry{}, 0, errGeometryTooDeep
	}
	start := offset
	if len(data) < offset+5 {
		return Geometry{}, 0, fmt.Errorf("postgres: geometry is too short")
	}
	geometry := Geometry{}
	get32 := binary.LittleEndian.Uint32
	get64 := binary.LittleEndian.Uint64
	if data[offset] == 0 {
		get32 = binary.BigEndian.Uint32
		get64 = binary.BigEndian.Uint64
	}
	offset++
	rawKind := get32(data[offset : offset+4])
	offset += 4
	hasSRID := rawKind&0x20000000 != 0
	hasZ := rawKind&0x80000000 != 0
	hasM := rawKind&0x40000000 != 0
	kind := rawKind &^ uint32(0x20000000|0x80000000|0x40000000)
	geometry.Code = kind
	geometry.HasZ = hasZ
	geometry.HasM = hasM
	if hasSRID {
		if len(data) < offset+4 {
			return Geometry{}, 0, fmt.Errorf("postgres: truncated geometry SRID")
		}
		geometry.SRID = int32(get32(data[offset : offset+4]))
		offset += 4
	}
	dimensions := 2
	if hasZ {
		dimensions++
	}
	if hasM {
		dimensions++
	}
	readPoint := func() (Point, bool) {
		if len(data) < offset+dimensions*8 {
			return Point{}, false
		}
		point := Point{
			X: math.Float64frombits(get64(data[offset:])),
			Y: math.Float64frombits(get64(data[offset+8:])),
		}
		cursor := offset + 16
		if hasZ {
			point.Z = math.Float64frombits(get64(data[cursor:]))
			cursor += 8
		}
		if hasM {
			point.M = math.Float64frombits(get64(data[cursor:]))
		}
		offset += dimensions * 8
		return point, true
	}
	switch kind {
	case 1:
		point, ok := readPoint()
		if !ok {
			return Geometry{}, 0, fmt.Errorf("postgres: truncated point geometry")
		}
		geometry.Kind = "Point"
		geometry.Points = [][]Point{{point}}
	case 2:
		if len(data) < offset+4 {
			return Geometry{}, 0, fmt.Errorf("postgres: truncated linestring geometry")
		}
		count := int(get32(data[offset : offset+4]))
		offset += 4
		if count < 0 || count > len(data)/8 {
			return Geometry{}, 0, fmt.Errorf("postgres: invalid linestring point count")
		}
		line := make([]Point, 0, count)
		for i := 0; i < count; i++ {
			point, ok := readPoint()
			if !ok {
				return Geometry{}, 0, fmt.Errorf("postgres: truncated linestring point")
			}
			line = append(line, point)
		}
		geometry.Kind = "LineString"
		geometry.Points = [][]Point{line}
	case 3:
		if len(data) < offset+4 {
			return Geometry{}, 0, fmt.Errorf("postgres: truncated polygon geometry")
		}
		rings := int(get32(data[offset : offset+4]))
		offset += 4
		if rings < 0 || rings > len(data)/4 {
			return Geometry{}, 0, fmt.Errorf("postgres: invalid polygon ring count")
		}
		geometry.Kind = "Polygon"
		for r := 0; r < rings; r++ {
			if len(data) < offset+4 {
				return Geometry{}, 0, fmt.Errorf("postgres: truncated polygon ring")
			}
			count := int(get32(data[offset : offset+4]))
			offset += 4
			if count < 0 || count > len(data)/8 {
				return Geometry{}, 0, fmt.Errorf("postgres: invalid polygon point count")
			}
			ring := make([]Point, 0, count)
			for i := 0; i < count; i++ {
				point, ok := readPoint()
				if !ok {
					return Geometry{}, 0, fmt.Errorf("postgres: truncated polygon point")
				}
				ring = append(ring, point)
			}
			geometry.Points = append(geometry.Points, ring)
		}
	case 4, 5, 6, 7:
		if len(data) < offset+4 {
			return Geometry{}, 0, fmt.Errorf("postgres: truncated multi-geometry")
		}
		count := int(get32(data[offset : offset+4]))
		offset += 4
		if count < 0 || count > len(data)/5 {
			return Geometry{}, 0, fmt.Errorf("postgres: invalid multi-geometry count")
		}
		switch kind {
		case 4:
			geometry.Kind = "MultiPoint"
		case 5:
			geometry.Kind = "MultiLineString"
		case 6:
			geometry.Kind = "MultiPolygon"
		default:
			geometry.Kind = "GeometryCollection"
		}
		for i := 0; i < count; i++ {
			part, next, err := parseNestedGeometry(data, offset, depth+1)
			if err != nil {
				return Geometry{}, 0, err
			}
			offset = next
			geometry.Parts = append(geometry.Parts, part)
		}
	default:
		geometry.Kind = "Unknown"
		offset = len(data)
	}
	geometry.EWKB = data[start:offset]
	return geometry, offset, nil
}

// Vector is the pgvector text representation.
type Vector []float64

// String renders the pgvector literal form.
func (v Vector) String() string {
	parts := make([]string, len(v))
	for i, value := range v {
		parts[i] = strconv.FormatFloat(value, 'g', -1, 64)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// MarshalText implements encoding.TextMarshaler for query parameters.
func (v Vector) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

func decodeVector(text string) (Vector, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "[") || !strings.HasSuffix(text, "]") {
		return nil, fmt.Errorf("postgres: invalid vector literal %q", text)
	}
	text = strings.TrimSpace(text[1 : len(text)-1])
	if text == "" {
		return Vector{}, nil
	}
	parts := strings.Split(text, ",")
	vector := make(Vector, len(parts))
	for i, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return nil, fmt.Errorf("postgres: invalid vector component %q", part)
		}
		vector[i] = value
	}
	return vector, nil
}

func decodeHex(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("postgres: invalid bytea hex length")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		hi, ok := hexValue(s[i*2])
		if !ok {
			return nil, fmt.Errorf("postgres: invalid bytea hex digit")
		}
		lo, ok := hexValue(s[i*2+1])
		if !ok {
			return nil, fmt.Errorf("postgres: invalid bytea hex digit")
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// parseErrorResponse converts an ErrorResponse payload into a *db.Error.
func parseErrorResponse(body []byte) *db.Error {
	e := &db.Error{}
	off := 0
	for off < len(body) && body[off] != 0 {
		fieldType := body[off]
		value, next, err := readCString(body, off+1)
		if err != nil {
			break
		}
		off = next
		switch fieldType {
		case 'S':
			e.Severity = value
		case 'V':
			if e.Severity == "" {
				e.Severity = value
			}
		case 'C':
			e.Code = value
		case 'M':
			e.Message = value
		case 'D':
			e.Detail = value
		case 'H':
			e.Hint = value
		case 'P':
			e.Position = value
		case 's':
			e.Schema = value
		case 't':
			e.Table = value
		case 'c':
			e.Column = value
		case 'd':
			e.DataType = value
		case 'n':
			e.Constraint = value
		}
	}
	if e.Message == "" {
		e.Message = "unknown error"
	}
	return e
}

// parseCommandTag extracts the number of affected rows from a CommandComplete
// tag such as "INSERT 0 5", "UPDATE 3", "DELETE 2" or "SELECT 10".
func parseCommandTag(tag string) int64 {
	fields := strings.Fields(tag)
	if len(fields) < 2 {
		return 0
	}
	n, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// encodeText renders a query argument in PostgreSQL's text format.
func encodeText(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(x), nil
	case []byte:
		return x, nil
	case bool:
		if x {
			return []byte("t"), nil
		}
		return []byte("f"), nil
	case time.Time:
		return []byte(x.Format("2006-01-02 15:04:05.999999999Z07:00")), nil
	case [16]byte:
		return []byte(fmt.Sprintf("%x-%x-%x-%x-%x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16])), nil
	case int:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int8:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int16:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int32:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int64:
		return []byte(strconv.FormatInt(x, 10)), nil
	case uint:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint8:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint16:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint32:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint64:
		return []byte(strconv.FormatUint(x, 10)), nil
	case float32:
		return []byte(strconv.FormatFloat(float64(x), 'g', -1, 32)), nil
	case float64:
		return []byte(strconv.FormatFloat(x, 'g', -1, 64)), nil
	}

	switch typed := v.(type) {
	case map[string]string:
		return encodeHstore(typed), nil
	case map[string]*string:
		return encodeHstorePointers(typed), nil
	}

	if marshaler, ok := v.(encoding.TextMarshaler); ok {
		text, err := marshaler.MarshalText()
		if err != nil {
			return nil, fmt.Errorf("postgres: marshal query parameter: %w", err)
		}
		return text, nil
	}

	// Named types (type Status string, custom ids, ...) are handled by kind.
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return []byte(rv.String()), nil
	case reflect.Bool:
		if rv.Bool() {
			return []byte("t"), nil
		}
		return []byte("f"), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return []byte(strconv.FormatInt(rv.Int(), 10)), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return []byte(strconv.FormatUint(rv.Uint(), 10)), nil
	case reflect.Float32:
		return []byte(strconv.FormatFloat(rv.Float(), 'g', -1, 32)), nil
	case reflect.Float64:
		return []byte(strconv.FormatFloat(rv.Float(), 'g', -1, 64)), nil
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return rv.Bytes(), nil
		}
		return encodeArray(rv)
	}
	return nil, fmt.Errorf("postgres: cannot encode %T as a query parameter", v)
}

func encodeHstore(values map[string]string) []byte {
	parts := make([]string, 0, len(values))
	for key, value := range values {
		parts = append(parts, hstoreQuote(key)+"=>"+hstoreQuote(value))
	}
	return []byte(strings.Join(parts, ", "))
}

func encodeHstorePointers(values map[string]*string) []byte {
	parts := make([]string, 0, len(values))
	for key, value := range values {
		right := "NULL"
		if value != nil {
			right = hstoreQuote(*value)
		}
		parts = append(parts, hstoreQuote(key)+"=>"+right)
	}
	return []byte(strings.Join(parts, ", "))
}

func hstoreQuote(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return `"` + value + `"`
}

func encodeArray(rv reflect.Value) ([]byte, error) {
	parts := make([]string, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		element := rv.Index(i)
		if element.Kind() == reflect.Interface && element.IsNil() {
			parts = append(parts, "NULL")
			continue
		}
		if element.Kind() == reflect.Pointer && element.IsNil() {
			parts = append(parts, "NULL")
			continue
		}
		if element.Kind() == reflect.Pointer {
			element = element.Elem()
		}
		encoded, err := encodeText(element.Interface())
		if err != nil {
			return nil, err
		}
		parts = append(parts, quoteArrayElement(string(encoded)))
	}
	return []byte("{" + strings.Join(parts, ",") + "}"), nil
}

func quoteArrayElement(value string) string {
	if value == "" || strings.EqualFold(value, "NULL") || strings.ContainsAny(value, ",\"{} \t\r\n") {
		value = strings.ReplaceAll(value, "\\", "\\\\")
		value = strings.ReplaceAll(value, "\"", "\\\"")
		return `"` + value + `"`
	}
	return value
}

// extractCommandTag strips the trailing NUL from a CommandComplete payload.
func extractCommandTag(body []byte) string {
	if n := len(body); n > 0 && body[n-1] == 0 {
		body = body[:n-1]
	}
	return string(body)
}
