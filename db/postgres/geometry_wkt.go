package postgres

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// EWKT renders the geometry in PostGIS extended well-known text.
func (g Geometry) EWKT() string {
	body := g.WKT()
	if g.SRID != 0 && body != "" {
		return fmt.Sprintf("SRID=%d;%s", g.SRID, body)
	}
	return body
}

// WKT renders the geometry in well-known text.
func (g Geometry) WKT() string {
	formatPoint := func(point Point) string {
		return formatCoordinate(point.X) + " " + formatCoordinate(point.Y)
	}
	formatPoints := func(points []Point) string {
		values := make([]string, len(points))
		for i, point := range points {
			values[i] = formatPoint(point)
		}
		return strings.Join(values, ", ")
	}
	switch g.Kind {
	case "Point":
		if len(g.Points) == 0 || len(g.Points[0]) == 0 {
			return "POINT EMPTY"
		}
		return "POINT(" + formatPoint(g.Points[0][0]) + ")"
	case "LineString":
		if len(g.Points) == 0 {
			return "LINESTRING EMPTY"
		}
		return "LINESTRING(" + formatPoints(g.Points[0]) + ")"
	case "Polygon":
		if len(g.Points) == 0 {
			return "POLYGON EMPTY"
		}
		rings := make([]string, len(g.Points))
		for i, ring := range g.Points {
			rings[i] = "(" + formatPoints(ring) + ")"
		}
		return "POLYGON(" + strings.Join(rings, ", ") + ")"
	case "MultiPoint", "MultiLineString", "MultiPolygon", "GeometryCollection":
		names := map[string]string{"MultiPoint": "MULTIPOINT", "MultiLineString": "MULTILINESTRING", "MultiPolygon": "MULTIPOLYGON", "GeometryCollection": "GEOMETRYCOLLECTION"}
		if len(g.Parts) == 0 {
			return names[g.Kind] + " EMPTY"
		}
		parts := make([]string, len(g.Parts))
		for i, part := range g.Parts {
			parts[i] = part.WKT()
		}
		return names[g.Kind] + "(" + strings.Join(parts, ", ") + ")"
	default:
		return ""
	}
}

func formatCoordinate(value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}

// ParseWKT parses EWKT/WKT and falls back to EWKB hex input.
func ParseWKT(text string) (Geometry, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Geometry{}, fmt.Errorf("postgres: empty geometry")
	}
	if data, err := hex.DecodeString(text); err == nil {
		if geometry, _, parseErr := parseGeometryAt(data, 0); parseErr == nil {
			geometry.EWKB = data
			return geometry, nil
		}
	}
	srid := int32(0)
	if strings.HasPrefix(strings.ToUpper(text), "SRID=") {
		index := strings.Index(text, ";")
		if index < 0 {
			return Geometry{}, fmt.Errorf("postgres: invalid EWKT SRID prefix")
		}
		parsed, err := strconv.ParseInt(text[5:index], 10, 32)
		if err != nil {
			return Geometry{}, fmt.Errorf("postgres: invalid SRID: %w", err)
		}
		srid = int32(parsed)
		text = strings.TrimSpace(text[index+1:])
	}
	upper := strings.ToUpper(text)
	geometry := Geometry{SRID: srid}
	switch {
	case strings.HasPrefix(upper, "POINT"):
		geometry.Kind = "Point"
		rest := strings.TrimSpace(text[len("POINT"):])
		if strings.EqualFold(rest, "EMPTY") {
			break
		}
		points, err := parseWKTGroup(rest)
		if err != nil {
			return Geometry{}, err
		}
		if len(points) != 1 {
			return Geometry{}, fmt.Errorf("postgres: POINT needs one coordinate")
		}
		geometry.Points = [][]Point{{points[0]}}
	case strings.HasPrefix(upper, "LINESTRING"):
		geometry.Kind = "LineString"
		rest := strings.TrimSpace(text[len("LINESTRING"):])
		if strings.EqualFold(rest, "EMPTY") {
			break
		}
		points, err := parseWKTGroup(rest)
		if err != nil {
			return Geometry{}, err
		}
		geometry.Points = [][]Point{points}
	case strings.HasPrefix(upper, "POLYGON"):
		geometry.Kind = "Polygon"
		rest := strings.TrimSpace(text[len("POLYGON"):])
		if strings.EqualFold(rest, "EMPTY") {
			break
		}
		rings, err := parseWKTRings(rest)
		if err != nil {
			return Geometry{}, err
		}
		geometry.Points = rings
	default:
		return Geometry{}, fmt.Errorf("postgres: unsupported WKT geometry %q", text)
	}
	return geometry, nil
}

func parseWKTGroup(text string) ([]Point, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return nil, fmt.Errorf("postgres: malformed WKT coordinate group")
	}
	body := strings.TrimSpace(text[1 : len(text)-1])
	if body == "" {
		return nil, nil
	}
	parts := strings.Split(body, ",")
	points := make([]Point, 0, len(parts))
	for _, part := range parts {
		fields := strings.Fields(part)
		if len(fields) < 2 || len(fields) > 3 {
			return nil, fmt.Errorf("postgres: malformed WKT point %q", part)
		}
		x, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return nil, fmt.Errorf("postgres: invalid WKT x: %w", err)
		}
		y, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			return nil, fmt.Errorf("postgres: invalid WKT y: %w", err)
		}
		point := Point{X: x, Y: y}
		if len(fields) >= 3 {
			z, err := strconv.ParseFloat(fields[2], 64)
			if err != nil {
				return nil, fmt.Errorf("postgres: invalid WKT z: %w", err)
			}
			point.Z = z
		}
		points = append(points, point)
	}
	return points, nil
}

func parseWKTRings(text string) ([][]Point, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return nil, fmt.Errorf("postgres: malformed WKT polygon")
	}
	body := strings.TrimSpace(text[1 : len(text)-1])
	if body == "" {
		return nil, fmt.Errorf("postgres: malformed WKT polygon")
	}
	var rings [][]Point
	for i := 0; ; {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		if i >= len(body) || body[i] != '(' {
			return nil, fmt.Errorf("postgres: malformed WKT polygon ring")
		}
		start := i
		depth := 0
		for i < len(body) {
			switch body[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					i++
					goto ringDone
				}
			}
			i++
		}
	ringDone:
		if depth != 0 {
			return nil, fmt.Errorf("postgres: malformed WKT polygon ring")
		}
		points, err := parseWKTGroup(body[start:i])
		if err != nil {
			return nil, err
		}
		rings = append(rings, points)
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		if i >= len(body) {
			break
		}
		if body[i] != ',' {
			return nil, fmt.Errorf("postgres: malformed WKT polygon ring separator")
		}
		i++
	}
	return rings, nil
}

// SetDatabaseValue implements database scanning for geometry columns.
// SQLGeometry returns WKT and SRID for SQL backends that construct geometry
// values with a function (MySQL ST_GeomFromText).
func (g Geometry) SQLGeometry() (string, int32) {
	if g.Kind == "" && len(g.EWKB) > 0 {
		if parsed, _, err := parseGeometryAt(g.EWKB, 0); err == nil {
			return parsed.WKT(), g.SRID
		}
	}
	return g.WKT(), g.SRID
}

func (g *Geometry) SetDatabaseValue(src any) error {
	if g == nil {
		return fmt.Errorf("postgres: nil geometry destination")
	}
	switch typed := src.(type) {
	case nil:
		*g = Geometry{}
		return nil
	case Geometry:
		*g = typed
		return nil
	case string:
		parsed, err := ParseWKT(typed)
		if err != nil {
			return err
		}
		*g = parsed
		return nil
	case []byte:
		if len(typed) >= 44 && typed[0] == 0x00 && (typed[1] == 0x00 || typed[1] == 0x01) &&
			typed[38] == 0x7c && typed[len(typed)-1] == 0xfe {
			parsed, err := SpatiaLiteDecode(typed)
			if err != nil {
				return err
			}
			*g = parsed
			return nil
		}
		// MySQL/MariaDB geometry columns return a 4-byte little-endian SRID
		// followed by standard WKB.
		if len(typed) >= 9 && (typed[4] == 0x00 || typed[4] == 0x01) {
			if parsed, _, parseErr := parseGeometryAt(typed[4:], 0); parseErr == nil {
				parsed.SRID = int32(binary.LittleEndian.Uint32(typed[:4]))
				parsed.EWKB = append([]byte(nil), typed[4:]...)
				*g = parsed
				return nil
			}
		}
		parsed, err := ParseWKT(string(typed))
		if err != nil {
			return err
		}
		*g = parsed
		return nil
	default:
		return fmt.Errorf("postgres: cannot scan %T into Geometry", src)
	}
}
