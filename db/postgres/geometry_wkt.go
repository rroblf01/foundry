package postgres

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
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

// maxGeometryDepth bounds the nesting of collections in every geometry
// decoder, which recurse and would otherwise overflow the stack.
const maxGeometryDepth = 32

var errGeometryTooDeep = errors.New("postgres: geometry collection nesting is too deep")

var wktNames = map[string]string{
	"Point": "POINT", "LineString": "LINESTRING", "Polygon": "POLYGON",
	"MultiPoint": "MULTIPOINT", "MultiLineString": "MULTILINESTRING",
	"MultiPolygon": "MULTIPOLYGON", "GeometryCollection": "GEOMETRYCOLLECTION",
}

// WKT renders the geometry in well-known text. Z and M coordinates follow the
// PostGIS extended form: POINT(x y z), POINTM(x y m) and POINT(x y z m).
func (g Geometry) WKT() string {
	name, ok := wktNames[g.Kind]
	if !ok {
		return ""
	}
	body := g.wktBody()
	if body == "" {
		return name + " EMPTY"
	}
	if g.HasM && !g.HasZ {
		name += "M"
	}
	return name + body
}

// wktBody renders the parenthesised part, or "" for an empty geometry.
func (g Geometry) wktBody() string {
	formatPoint := func(point Point) string {
		text := formatCoordinate(point.X) + " " + formatCoordinate(point.Y)
		if g.HasZ {
			text += " " + formatCoordinate(point.Z)
		}
		if g.HasM {
			text += " " + formatCoordinate(point.M)
		}
		return text
	}
	formatPoints := func(points []Point) string {
		values := make([]string, len(points))
		for i, point := range points {
			values[i] = formatPoint(point)
		}
		return "(" + strings.Join(values, ", ") + ")"
	}
	switch g.Kind {
	case "Point":
		if len(g.Points) == 0 || len(g.Points[0]) == 0 {
			return ""
		}
		return "(" + formatPoint(g.Points[0][0]) + ")"
	case "LineString":
		if len(g.Points) == 0 {
			return ""
		}
		return formatPoints(g.Points[0])
	case "Polygon":
		if len(g.Points) == 0 {
			return ""
		}
		rings := make([]string, len(g.Points))
		for i, ring := range g.Points {
			rings[i] = formatPoints(ring)
		}
		return "(" + strings.Join(rings, ", ") + ")"
	case "MultiPoint", "MultiLineString", "MultiPolygon", "GeometryCollection":
		if len(g.Parts) == 0 {
			return ""
		}
		parts := make([]string, len(g.Parts))
		for i, part := range g.Parts {
			// Only collections name the type of their members.
			if g.Kind == "GeometryCollection" {
				parts[i] = part.WKT()
			} else if parts[i] = part.wktBody(); parts[i] == "" {
				parts[i] = "EMPTY"
			}
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	return ""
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
		geometry, _, parseErr := parseGeometryAt(data, 0)
		if parseErr == nil {
			geometry.EWKB = data
			return geometry, nil
		}
		if errors.Is(parseErr, errGeometryTooDeep) {
			return Geometry{}, parseErr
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
	geometry, err := parseWKTGeometry(text, 0)
	if err != nil {
		return Geometry{}, err
	}
	geometry.SRID = srid
	return geometry, nil
}

// wktDimensions tracks the coordinates of one geometry, declared by a Z, M or
// ZM suffix or else taken from its first point.
type wktDimensions struct {
	count      int
	hasZ, hasM bool
}

func parseWKTGeometry(text string, depth int) (Geometry, error) {
	if depth > maxGeometryDepth {
		return Geometry{}, errGeometryTooDeep
	}
	text = strings.TrimSpace(text)
	upper := strings.ToUpper(text)
	var geometry Geometry
	var rest string
	for kind, name := range wktNames {
		if strings.HasPrefix(upper, name) {
			geometry.Kind = kind
			rest = strings.TrimSpace(text[len(name):])
			break
		}
	}
	if geometry.Kind == "" {
		if len(text) > 64 {
			text = text[:64] + "..."
		}
		return Geometry{}, fmt.Errorf("postgres: unsupported WKT geometry %q", text)
	}
	dims := &wktDimensions{}
	for _, suffix := range []string{"ZM", "Z", "M"} {
		if len(rest) >= len(suffix) && strings.EqualFold(rest[:len(suffix)], suffix) {
			dims.hasZ = strings.Contains(suffix, "Z")
			dims.hasM = strings.Contains(suffix, "M")
			dims.count = 2 + len(suffix)
			rest = strings.TrimSpace(rest[len(suffix):])
			break
		}
	}
	if !strings.EqualFold(rest, "EMPTY") {
		if err := parseWKTBody(&geometry, rest, dims, depth); err != nil {
			return Geometry{}, err
		}
	}
	geometry.HasZ, geometry.HasM = dims.hasZ, dims.hasM
	for i := range geometry.Parts {
		if geometry.Kind != "GeometryCollection" {
			geometry.Parts[i].HasZ, geometry.Parts[i].HasM = dims.hasZ, dims.hasM
		} else {
			geometry.HasZ = geometry.HasZ || geometry.Parts[i].HasZ
			geometry.HasM = geometry.HasM || geometry.Parts[i].HasM
		}
	}
	return geometry, nil
}

func parseWKTBody(geometry *Geometry, text string, dims *wktDimensions, depth int) error {
	switch geometry.Kind {
	case "Point":
		points, err := parseWKTGroup(text, dims)
		if err != nil {
			return err
		}
		if len(points) != 1 {
			return fmt.Errorf("postgres: POINT needs one coordinate")
		}
		geometry.Points = [][]Point{{points[0]}}
	case "LineString":
		points, err := parseWKTGroup(text, dims)
		if err != nil {
			return err
		}
		geometry.Points = [][]Point{points}
	case "Polygon":
		rings, err := parseWKTRings(text, dims)
		if err != nil {
			return err
		}
		geometry.Points = rings
	default:
		items, err := splitWKTList(text)
		if err != nil {
			return err
		}
		member := strings.TrimPrefix(geometry.Kind, "Multi")
		for _, item := range items {
			if geometry.Kind == "GeometryCollection" {
				part, err := parseWKTGeometry(item, depth+1)
				if err != nil {
					return err
				}
				geometry.Parts = append(geometry.Parts, part)
				continue
			}
			part := Geometry{Kind: member}
			if !strings.EqualFold(item, "EMPTY") {
				// MULTIPOINT members may omit their parentheses.
				if member == "Point" && !strings.HasPrefix(item, "(") {
					item = "(" + item + ")"
				}
				if err := parseWKTBody(&part, item, dims, depth+1); err != nil {
					return err
				}
			}
			geometry.Parts = append(geometry.Parts, part)
		}
	}
	return nil
}

// splitWKTList splits "(a, b)" at the commas outside nested parentheses.
func splitWKTList(text string) ([]string, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "(") || !strings.HasSuffix(text, ")") {
		return nil, fmt.Errorf("postgres: malformed WKT list")
	}
	body := text[1 : len(text)-1]
	var items []string
	level, start := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			level++
		case ')':
			level--
			if level < 0 {
				return nil, fmt.Errorf("postgres: unbalanced WKT parentheses")
			}
		case ',':
			if level == 0 {
				items = append(items, strings.TrimSpace(body[start:i]))
				start = i + 1
			}
		}
	}
	if level != 0 {
		return nil, fmt.Errorf("postgres: unbalanced WKT parentheses")
	}
	return append(items, strings.TrimSpace(body[start:])), nil
}

func parseWKTGroup(text string, dims *wktDimensions) ([]Point, error) {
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
		if len(fields) < 2 || len(fields) > 4 || dims.count != 0 && len(fields) != dims.count {
			return nil, fmt.Errorf("postgres: malformed WKT point %q", part)
		}
		if dims.count == 0 {
			dims.count = len(fields)
			dims.hasZ, dims.hasM = len(fields) > 2, len(fields) > 3
		}
		var values [4]float64
		for i, field := range fields {
			value, err := strconv.ParseFloat(field, 64)
			if err != nil {
				return nil, fmt.Errorf("postgres: invalid WKT coordinate: %w", err)
			}
			values[i] = value
		}
		point := Point{X: values[0], Y: values[1]}
		next := 2
		if dims.hasZ {
			point.Z = values[next]
			next++
		}
		if dims.hasM {
			point.M = values[next]
		}
		points = append(points, point)
	}
	return points, nil
}

func parseWKTRings(text string, dims *wktDimensions) ([][]Point, error) {
	items, err := splitWKTList(text)
	if err != nil {
		return nil, fmt.Errorf("postgres: malformed WKT polygon: %w", err)
	}
	rings := make([][]Point, 0, len(items))
	for _, item := range items {
		points, err := parseWKTGroup(item, dims)
		if err != nil {
			return nil, err
		}
		rings = append(rings, points)
	}
	return rings, nil
}

// SQLGeometry returns WKT and SRID for SQL backends that construct geometry
// values with a function (MySQL ST_GeomFromText). Those functions take two
// dimensions only, so Z and M are left out.
func (g Geometry) SQLGeometry() (string, int32) {
	if g.Kind == "" && len(g.EWKB) > 0 {
		if parsed, _, err := parseGeometryAt(g.EWKB, 0); err == nil {
			return parsed.flatten().WKT(), g.SRID
		}
	}
	return g.flatten().WKT(), g.SRID
}

// flatten returns the geometry without Z and M.
func (g Geometry) flatten() Geometry {
	g.HasZ, g.HasM = false, false
	if len(g.Parts) > 0 {
		parts := make([]Geometry, len(g.Parts))
		for i, part := range g.Parts {
			parts[i] = part.flatten()
		}
		g.Parts = parts
	}
	return g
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
