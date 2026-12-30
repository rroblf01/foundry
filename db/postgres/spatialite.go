package postgres

import (
	"encoding/binary"
	"fmt"
	"math"
)

// SpatiaLiteEncode serialises a geometry in SpatiaLite BLOB-Geometry format.
// Supported classes are Point, LineString, Polygon, MultiPoint,
// MultiLineString, MultiPolygon and GeometryCollection (with optional Z/M
// dimensions). The blob includes the SpatiaLite start/end markers, SRID and
// MBR, and is compatible with the standard SpatiaLite readers for these
// geometry classes.
func SpatiaLiteEncode(g Geometry) ([]byte, error) {
	if g.Kind == "" && len(g.EWKB) > 0 {
		parsed, _, err := parseGeometryAt(g.EWKB, 0)
		if err != nil {
			return nil, err
		}
		parsed.SRID = g.SRID
		g = parsed
	}
	class, ok := spatialiteClass(g.Kind)
	if !ok {
		return nil, fmt.Errorf("postgres: unsupported geometry kind %q for SpatiaLite", g.Kind)
	}
	dimensionClass := class
	if g.HasZ || g.HasM {
		if g.HasZ && g.HasM {
			dimensionClass = class + 3000
		} else if g.HasM {
			dimensionClass = class + 2000
		} else {
			dimensionClass = class + 1000
		}
	}
	body, err := encodeSpatiaLiteBody(g, dimensionClass)
	if err != nil {
		return nil, err
	}
	minX, minY, maxX, maxY, ok := g.BoundingBox()
	if !ok {
		minX, minY, maxX, maxY = math.NaN(), math.NaN(), math.NaN(), math.NaN()
	}
	out := make([]byte, 0, 44+len(body))
	out = append(out, 0x00, 0x01) // start, little endian
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[:4], uint32(g.SRID))
	out = append(out, raw[:4]...)
	for _, value := range []float64{minX, minY, maxX, maxY} {
		binary.LittleEndian.PutUint64(raw[:8], math.Float64bits(value))
		out = append(out, raw[:8]...)
	}
	out = append(out, 0x7c)
	binary.LittleEndian.PutUint32(raw[:4], uint32(dimensionClass))
	out = append(out, raw[:4]...)
	out = append(out, body...)
	out = append(out, 0xfe)
	return out, nil
}

// SpatiaLiteDecode parses a SpatiaLite BLOB-Geometry value. Tiny-point blobs
// (endian marker 0x80/0x81) and compressed line/polygon classes are rejected.
func SpatiaLiteDecode(data []byte) (Geometry, error) {
	if len(data) < 44 {
		return Geometry{}, fmt.Errorf("postgres: SpatiaLite blob is too short")
	}
	if data[0] != 0x00 {
		return Geometry{}, fmt.Errorf("postgres: invalid SpatiaLite start marker")
	}
	endian := data[1]
	if endian != 0 && endian != 1 {
		return Geometry{}, fmt.Errorf("postgres: unsupported SpatiaLite endian marker 0x%02x", endian)
	}
	var order binary.ByteOrder = binary.LittleEndian
	if endian == 0 {
		order = binary.BigEndian
	}
	offset := 2
	srid := int32(order.Uint32(data[offset:]))
	offset += 4
	for i := 0; i < 4; i++ { // MBR
		offset += 8
	}
	if offset >= len(data) || data[offset] != 0x7c {
		return Geometry{}, fmt.Errorf("postgres: missing SpatiaLite MBR end marker")
	}
	offset++
	if offset+4 > len(data) {
		return Geometry{}, fmt.Errorf("postgres: truncated SpatiaLite class")
	}
	class := int(order.Uint32(data[offset:]))
	offset += 4
	if data[len(data)-1] != 0xfe {
		return Geometry{}, fmt.Errorf("postgres: missing SpatiaLite end marker")
	}
	end := len(data) - 1
	geometry, next, err := decodeSpatiaLiteClass(data, offset, end, order, class, 0)
	if err != nil {
		return Geometry{}, err
	}
	if next != end {
		return Geometry{}, fmt.Errorf("postgres: %d trailing bytes in SpatiaLite blob", end-next)
	}
	geometry.SRID = srid
	return geometry, nil
}

// SpatiaLiteBlob encodes the geometry as a SpatiaLite BLOB. It lets the ORM
// store GeometryField values as native SpatiaLite geometry blobs on SQLite.
func (g Geometry) SpatiaLiteBlob() ([]byte, error) { return SpatiaLiteEncode(g) }

func spatialiteClass(kind string) (int, bool) {
	switch kind {
	case "Point":
		return 1, true
	case "LineString":
		return 2, true
	case "Polygon":
		return 3, true
	case "MultiPoint":
		return 4, true
	case "MultiLineString":
		return 5, true
	case "MultiPolygon":
		return 6, true
	case "GeometryCollection":
		return 7, true
	default:
		return 0, false
	}
}

func spatialiteKind(base int) (string, bool) {
	switch base {
	case 1:
		return "Point", true
	case 2:
		return "LineString", true
	case 3:
		return "Polygon", true
	case 4:
		return "MultiPoint", true
	case 5:
		return "MultiLineString", true
	case 6:
		return "MultiPolygon", true
	case 7:
		return "GeometryCollection", true
	default:
		return "", false
	}
}

func splitSpatiaLiteClass(class int) (base int, hasZ, hasM bool, ok bool) {
	if class >= 3000 {
		base, hasZ, hasM = class-3000, true, true
	} else if class >= 2000 {
		base, hasM = class-2000, true
	} else if class >= 1000 {
		base, hasZ = class-1000, true
	} else {
		base = class
	}
	if base < 1 || base > 7 {
		// Compressed classes (1000002, ...) are not supported.
		return 0, false, false, false
	}
	return base, hasZ, hasM, true
}

func encodeSpatiaLiteBody(g Geometry, class int) ([]byte, error) {
	base := class % 1000
	if class >= 3000 {
		base = class - 3000
	} else if class >= 2000 {
		base = class - 2000
	} else if class >= 1000 {
		base = class - 1000
	}
	dims := 2
	if g.HasZ {
		dims++
	}
	if g.HasM {
		dims++
	}
	encodePoint := func(point Point) []byte {
		raw := make([]byte, 0, dims*8)
		var buffer [8]byte
		write := func(value float64) {
			binary.LittleEndian.PutUint64(buffer[:], math.Float64bits(value))
			raw = append(raw, buffer[:]...)
		}
		write(point.X)
		write(point.Y)
		if g.HasZ {
			write(point.Z)
		}
		if g.HasM {
			write(point.M)
		}
		return raw
	}
	switch base {
	case 1: // Point
		point := Point{X: math.NaN(), Y: math.NaN()}
		if len(g.Points) > 0 && len(g.Points[0]) > 0 {
			point = g.Points[0][0]
		}
		return encodePoint(point), nil
	case 2: // LineString
		if len(g.Points) == 0 {
			return nil, fmt.Errorf("postgres: SpatiaLite LineString has no points")
		}
		out := make([]byte, 4)
		binary.LittleEndian.PutUint32(out, uint32(len(g.Points[0])))
		for _, point := range g.Points[0] {
			out = append(out, encodePoint(point)...)
		}
		return out, nil
	case 3: // Polygon
		out := make([]byte, 4)
		binary.LittleEndian.PutUint32(out, uint32(len(g.Points)))
		for _, ring := range g.Points {
			header := make([]byte, 4)
			binary.LittleEndian.PutUint32(header, uint32(len(ring)))
			out = append(out, header...)
			for _, point := range ring {
				out = append(out, encodePoint(point)...)
			}
		}
		return out, nil
	case 4, 5, 6, 7:
		parts := g.Parts
		if len(parts) == 0 && base == 4 && len(g.Points) > 0 {
			for _, row := range g.Points {
				for _, point := range row {
					parts = append(parts, Geometry{Kind: "Point", SRID: g.SRID, HasZ: g.HasZ, HasM: g.HasM, Points: [][]Point{{point}}})
				}
			}
		}
		out := make([]byte, 4)
		binary.LittleEndian.PutUint32(out, uint32(len(parts)))
		expectedBase := map[int]int{4: 1, 5: 2, 6: 3}[base]
		for _, part := range parts {
			partBase, ok := spatialiteClass(part.Kind)
			if !ok {
				return nil, fmt.Errorf("postgres: SpatiaLite collection contains unsupported %q", part.Kind)
			}
			if base != 7 && expectedBase != 0 && partBase != expectedBase {
				return nil, fmt.Errorf("postgres: SpatiaLite collection class mismatch %q", part.Kind)
			}
			partClass := partBase
			if g.HasZ && g.HasM {
				partClass += 3000
			} else if g.HasM {
				partClass += 2000
			} else if g.HasZ {
				partClass += 1000
			}
			body, err := encodeSpatiaLiteBody(part, partClass)
			if err != nil {
				return nil, err
			}
			out = append(out, 0x69)
			classRaw := make([]byte, 4)
			binary.LittleEndian.PutUint32(classRaw, uint32(partClass))
			out = append(out, classRaw...)
			out = append(out, body...)
		}
		return out, nil
	}
	return nil, fmt.Errorf("postgres: unsupported SpatiaLite class %d", class)
}

func decodeSpatiaLiteClass(data []byte, offset, end int, order binary.ByteOrder, class, depth int) (Geometry, int, error) {
	if depth > maxGeometryDepth {
		return Geometry{}, offset, errGeometryTooDeep
	}
	base, hasZ, hasM, ok := splitSpatiaLiteClass(class)
	if !ok {
		return Geometry{}, offset, fmt.Errorf("postgres: unsupported SpatiaLite geometry class %d", class)
	}
	kind, _ := spatialiteKind(base)
	geometry := Geometry{Kind: kind, HasZ: hasZ, HasM: hasM}
	coordSize := 16
	if hasZ {
		coordSize += 8
	}
	if hasM {
		coordSize += 8
	}
	readPoint := func() (Point, error) {
		if offset+coordSize > end {
			return Point{}, fmt.Errorf("postgres: truncated SpatiaLite point")
		}
		read := func() float64 {
			value := math.Float64frombits(order.Uint64(data[offset:]))
			offset += 8
			return value
		}
		point := Point{X: read(), Y: read()}
		if hasZ {
			point.Z = read()
		}
		if hasM {
			point.M = read()
		}
		return point, nil
	}
	readCount := func() (int, error) {
		if offset+4 > end {
			return 0, fmt.Errorf("postgres: truncated SpatiaLite count")
		}
		count := int(order.Uint32(data[offset:]))
		offset += 4
		if count < 0 || count > (end-offset)/coordSize+1 {
			// Upper bound is conservative; the per-element bounds check remains.
			if count > end-offset && count != 0 {
				return 0, fmt.Errorf("postgres: invalid SpatiaLite element count %d", count)
			}
		}
		return count, nil
	}
	switch base {
	case 1: // Point
		point, err := readPoint()
		if err != nil {
			return Geometry{}, offset, err
		}
		geometry.Points = [][]Point{{point}}
		return geometry, offset, nil
	case 2: // LineString
		count, err := readCount()
		if err != nil {
			return Geometry{}, offset, err
		}
		if count > (end-offset)/coordSize {
			return Geometry{}, offset, fmt.Errorf("postgres: truncated SpatiaLite LineString")
		}
		points := make([]Point, count)
		for i := range points {
			points[i], err = readPoint()
			if err != nil {
				return Geometry{}, offset, err
			}
		}
		geometry.Points = [][]Point{points}
		return geometry, offset, nil
	case 3: // Polygon
		ringCount, err := readCount()
		if err != nil {
			return Geometry{}, offset, err
		}
		rings := make([][]Point, ringCount)
		for i := range rings {
			count, err := readCount()
			if err != nil {
				return Geometry{}, offset, err
			}
			if count > (end-offset)/coordSize {
				return Geometry{}, offset, fmt.Errorf("postgres: truncated SpatiaLite Polygon ring")
			}
			ring := make([]Point, count)
			for j := range ring {
				ring[j], err = readPoint()
				if err != nil {
					return Geometry{}, offset, err
				}
			}
			rings[i] = ring
		}
		geometry.Points = rings
		return geometry, offset, nil
	case 4, 5, 6, 7: // multi/collection
		count, err := readCount()
		if err != nil {
			return Geometry{}, offset, err
		}
		if count > end-offset {
			return Geometry{}, offset, fmt.Errorf("postgres: truncated SpatiaLite collection")
		}
		parts := make([]Geometry, 0, count)
		for i := 0; i < count; i++ {
			if offset >= end || data[offset] != 0x69 {
				return Geometry{}, offset, fmt.Errorf("postgres: missing SpatiaLite entity marker")
			}
			offset++
			if offset+4 > end {
				return Geometry{}, offset, fmt.Errorf("postgres: truncated SpatiaLite entity class")
			}
			partClass := int(order.Uint32(data[offset:]))
			offset += 4
			part, next, err := decodeSpatiaLiteClass(data, offset, end, order, partClass, depth+1)
			if err != nil {
				return Geometry{}, offset, err
			}
			offset = next
			parts = append(parts, part)
		}
		geometry.Parts = parts
		return geometry, offset, nil
	}
	return Geometry{}, offset, fmt.Errorf("postgres: unsupported SpatiaLite class %d", class)
}
