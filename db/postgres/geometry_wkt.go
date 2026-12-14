package postgres

import (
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
		points, err := parseWKTGroup(text[len("POINT"):])
		if err != nil {
			return Geometry{}, err
		}
		if len(points) != 1 {
			return Geometry{}, fmt.Errorf("postgres: POINT needs one coordinate")
		}
		geometry.Kind = "Point"
		geometry.Points = [][]Point{{points[0]}}
	case strings.HasPrefix(upper, "LINESTRING"):
		points, err := parseWKTGroup(text[len("LINESTRING"):])
		if err != nil {
			return Geometry{}, err
		}
		geometry.Kind = "LineString"
		geometry.Points = [][]Point{points}
	case strings.HasPrefix(upper, "POLYGON"):
		rings, err := parseWKTRings(text[len("POLYGON"):])
		if err != nil {
			return Geometry{}, err
		}
		geometry.Kind = "Polygon"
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
		if len(fields) < 2 {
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
			point.Z, _ = strconv.ParseFloat(fields[2], 64)
			geometryHasZ = true
		}
		points = append(points, point)
	}
	return points, nil
}

// geometryHasZ is deliberately not used for parsing semantics; it keeps the
// helper signature stable if Z/M parsing is extended later.
var geometryHasZ bool

func parseWKTRings(text string) ([][]Point, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return nil, fmt.Errorf("postgres: malformed WKT polygon")
	}
	body := strings.TrimSpace(text[1 : len(text)-1])
	rings := strings.Split(body, "),")
	out := make([][]Point, 0, len(rings))
	for _, ring := range rings {
		ring = strings.TrimSpace(ring)
		if strings.HasPrefix(ring, "(") {
			ring = ring[1:]
		}
		if strings.HasSuffix(ring, ")") {
			ring = ring[:len(ring)-1]
		}
		points, err := parseWKTGroup("(" + ring + ")")
		if err != nil {
			return nil, err
		}
		out = append(out, points)
	}
	return out, nil
}

// SetDatabaseValue implements database scanning for geometry columns.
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
