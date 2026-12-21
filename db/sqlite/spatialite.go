package sqlite

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db/postgres"
)

// spatialiteFunction evaluates the built-in SpatiaLite-compatible scalar
// functions on SpatiaLite geometry blobs. It returns handled=false for names
// that are not spatial functions.
func spatialiteFunction(name string, args []any) (any, bool, error) {
	switch name {
	case "GEOMFROMTEXT", "ST_GEOMFROMTEXT", "GEOMETRYFROMTEXT", "ST_GEOMETRYFROMTEXT":
		if len(args) < 1 || len(args) > 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 or 2 arguments", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		text, ok := args[0].(string)
		if !ok {
			if blob, ok := args[0].([]byte); ok {
				text = string(blob)
			} else {
				return nil, true, fmt.Errorf("sqlite: %s expects WKT text", name)
			}
		}
		geometry, err := postgres.ParseWKT(text)
		if err != nil {
			return nil, true, err
		}
		if len(args) == 2 {
			if args[1] == nil {
				geometry.SRID = 0
			} else if srid, ok := numericValue(args[1]); ok {
				geometry.SRID = int32(srid)
			} else {
				return nil, true, fmt.Errorf("sqlite: %s expects a numeric SRID", name)
			}
		}
		blob, err := geometry.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "MAKEPOINT", "ST_MAKEPOINT":
		if len(args) < 2 || len(args) > 3 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 or 3 arguments", name)
		}
		x, ok1 := numericValue(args[0])
		y, ok2 := numericValue(args[1])
		if !ok1 || !ok2 {
			return nil, true, fmt.Errorf("sqlite: %s expects numeric coordinates", name)
		}
		geometry := postgres.Geometry{Kind: "Point", Points: [][]postgres.Point{{{X: x, Y: y}}}}
		if len(args) == 3 {
			if srid, ok := numericValue(args[2]); ok {
				geometry.SRID = int32(srid)
			}
		}
		blob, err := geometry.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ASTEXT", "ST_ASTEXT", "ASEWKT", "ST_ASEWKT":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		if strings.Contains(name, "EWKT") {
			return geometry.EWKT(), true, nil
		}
		return geometry.WKT(), true, nil
	case "ST_SRID", "SRID":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return int64(geometry.SRID), true, nil
	case "ST_GEOMETRYTYPE", "GEOMETRYTYPE":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return strings.ToUpper(geometry.Kind), true, nil
	case "ST_X", "X":
		return spatialiteCoordinate(name, args, true)
	case "ST_Y", "Y":
		return spatialiteCoordinate(name, args, false)
	case "ST_INTERSECTS", "INTERSECTS", "ST_CONTAINS", "CONTAINS", "ST_WITHIN", "WITHIN",
		"ST_DISJOINT", "DISJOINT", "ST_TOUCHES", "TOUCHES", "ST_EQUALS", "EQUALS",
		"ST_OVERLAPS", "OVERLAPS", "ST_CROSSES", "CROSSES", "ST_COVERS", "COVERS",
		"ST_COVEREDBY", "COVEREDBY":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 arguments", name)
		}
		if args[0] == nil || args[1] == nil {
			return nil, true, nil
		}
		left, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		right, err := spatialiteGeometry(args[1])
		if err != nil {
			return nil, true, err
		}
		var matched bool
		switch name {
		case "ST_INTERSECTS", "INTERSECTS":
			matched = left.Intersects(right)
		case "ST_CONTAINS", "CONTAINS", "ST_COVERS", "COVERS":
			matched = left.Contains(right)
		case "ST_WITHIN", "WITHIN", "ST_COVEREDBY", "COVEREDBY":
			matched = right.Contains(left)
		case "ST_DISJOINT", "DISJOINT":
			matched = !left.Intersects(right)
		case "ST_TOUCHES", "TOUCHES":
			matched = left.Intersects(right) && !left.Contains(right) && !right.Contains(left)
		case "ST_EQUALS", "EQUALS":
			matched = strings.EqualFold(left.WKT(), right.WKT())
		case "ST_OVERLAPS", "OVERLAPS", "ST_CROSSES", "CROSSES":
			matched = left.Intersects(right) && !left.Contains(right) && !right.Contains(left)
		}
		if matched {
			return int64(1), true, nil
		}
		return int64(0), true, nil
	case "ST_DWITHIN", "DWITHIN":
		if len(args) != 3 {
			return nil, true, fmt.Errorf("sqlite: %s expects 3 arguments", name)
		}
		if args[0] == nil || args[1] == nil || args[2] == nil {
			return nil, true, nil
		}
		left, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		right, err := spatialiteGeometry(args[1])
		if err != nil {
			return nil, true, err
		}
		distance, ok := numericValue(args[2])
		if !ok {
			return nil, true, fmt.Errorf("sqlite: %s expects numeric distance", name)
		}
		if left.Distance(right) <= distance {
			return int64(1), true, nil
		}
		return int64(0), true, nil
	case "ST_DISTANCE", "DISTANCE":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 arguments", name)
		}
		if args[0] == nil || args[1] == nil {
			return nil, true, nil
		}
		left, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		right, err := spatialiteGeometry(args[1])
		if err != nil {
			return nil, true, err
		}
		return left.Distance(right), true, nil
	case "ST_AREA", "AREA":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return geometry.Area(), true, nil
	case "ST_LENGTH", "ST_PERIMETER", "PERIMETER":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return geometry.Length(), true, nil
	case "ST_ISEMPTY":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return int64(1), true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		if geometry.IsEmpty() {
			return int64(1), true, nil
		}
		return int64(0), true, nil
	case "ST_NUMGEOMETRIES":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return int64(0), true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return int64(geometry.NumGeometries()), true, nil
	case "ST_TRANSFORM":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 arguments", name)
		}
		if args[0] == nil || args[1] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		srid, ok := numericValue(args[1])
		if !ok {
			return nil, true, fmt.Errorf("sqlite: %s expects a numeric SRID", name)
		}
		transformed, err := geometry.TransformSRID(int32(srid))
		if err != nil {
			return nil, true, err
		}
		blob, err := transformed.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_UNION":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 arguments", name)
		}
		if args[0] == nil || args[1] == nil {
			return nil, true, nil
		}
		left, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		right, err := spatialiteGeometry(args[1])
		if err != nil {
			return nil, true, err
		}
		merged, err := left.Union(right)
		if err != nil {
			return nil, true, err
		}
		blob, err := merged.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_INTERSECTION":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("sqlite: %s expects 2 arguments", name)
		}
		if args[0] == nil || args[1] == nil {
			return nil, true, nil
		}
		left, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		right, err := spatialiteGeometry(args[1])
		if err != nil {
			return nil, true, err
		}
		intersection, err := left.Intersection(right)
		if err != nil {
			return nil, true, err
		}
		blob, err := intersection.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_NUMPOINTS":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return int64(0), true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return int64(geometry.NumPoints()), true, nil
	case "ST_DIMENSION":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		return int64(geometry.Dimension()), true, nil
	case "ST_ENVELOPE":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		envelope, ok := geometry.Envelope()
		if !ok {
			return nil, true, nil
		}
		blob, err := envelope.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_CENTROID":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
		}
		if args[0] == nil {
			return nil, true, nil
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		centroid, ok := geometry.Centroid()
		if !ok {
			return nil, true, nil
		}
		result := postgres.Geometry{Kind: "Point", SRID: geometry.SRID, Points: [][]postgres.Point{{centroid}}}
		blob, err := result.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_MAKEENVELOPE":
		if len(args) < 4 || len(args) > 5 {
			return nil, true, fmt.Errorf("sqlite: %s expects 4 or 5 arguments", name)
		}
		coordinates := make([]float64, 4)
		for i := 0; i < 4; i++ {
			value, ok := numericValue(args[i])
			if !ok {
				return nil, true, fmt.Errorf("sqlite: %s expects numeric coordinates", name)
			}
			coordinates[i] = value
		}
		minX, minY, maxX, maxY := coordinates[0], coordinates[1], coordinates[2], coordinates[3]
		if minX > maxX {
			minX, maxX = maxX, minX
		}
		if minY > maxY {
			minY, maxY = maxY, minY
		}
		srid := int32(0)
		if len(args) == 5 {
			if value, ok := numericValue(args[4]); ok {
				srid = int32(value)
			}
		}
		ring := []postgres.Point{{X: minX, Y: minY}, {X: minX, Y: maxY}, {X: maxX, Y: maxY}, {X: maxX, Y: minY}, {X: minX, Y: minY}}
		geometry := postgres.Geometry{Kind: "Polygon", SRID: srid, Points: [][]postgres.Point{ring}}
		blob, err := geometry.SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_TRANSLATE":
		if len(args) != 3 {
			return nil, true, fmt.Errorf("sqlite: %s expects 3 arguments", name)
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		dx, ok1 := numericValue(args[1])
		dy, ok2 := numericValue(args[2])
		if !ok1 || !ok2 {
			return nil, true, fmt.Errorf("sqlite: %s expects numeric offsets", name)
		}
		blob, err := geometry.Translate(dx, dy).SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	case "ST_SCALE":
		if len(args) != 3 {
			return nil, true, fmt.Errorf("sqlite: %s expects 3 arguments", name)
		}
		geometry, err := spatialiteGeometry(args[0])
		if err != nil {
			return nil, true, err
		}
		sx, ok1 := numericValue(args[1])
		sy, ok2 := numericValue(args[2])
		if !ok1 || !ok2 {
			return nil, true, fmt.Errorf("sqlite: %s expects numeric factors", name)
		}
		blob, err := geometry.Scale(sx, sy).SpatiaLiteBlob()
		if err != nil {
			return nil, true, err
		}
		return blob, true, nil
	}
	return nil, false, nil
}

func spatialiteCoordinate(name string, args []any, xAxis bool) (any, bool, error) {
	if len(args) != 1 {
		return nil, true, fmt.Errorf("sqlite: %s expects 1 argument", name)
	}
	if args[0] == nil {
		return nil, true, nil
	}
	geometry, err := spatialiteGeometry(args[0])
	if err != nil {
		return nil, true, err
	}
	if geometry.Kind != "Point" || len(geometry.Points) == 0 || len(geometry.Points[0]) == 0 {
		return nil, true, nil
	}
	if xAxis {
		return geometry.Points[0][0].X, true, nil
	}
	return geometry.Points[0][0].Y, true, nil
}

func spatialiteGeometry(value any) (postgres.Geometry, error) {
	switch typed := value.(type) {
	case []byte:
		if len(typed) >= 44 && typed[0] == 0x00 && (typed[1] == 0x00 || typed[1] == 0x01) &&
			typed[38] == 0x7c && typed[len(typed)-1] == 0xfe {
			return postgres.SpatiaLiteDecode(typed)
		}
		return postgres.ParseWKT(string(bytes.TrimSpace(typed)))
	case string:
		return postgres.ParseWKT(typed)
	case postgres.Geometry:
		return typed, nil
	default:
		return postgres.Geometry{}, fmt.Errorf("sqlite: expected SpatiaLite geometry BLOB, got %T", value)
	}
}

// spatialiteParamValue converts ORM Geometry values implementing the
// SpatiaLite blob interface into SQLite BLOB parameters.
func spatialiteParamValue(value any) ([]byte, bool) {
	encoder, ok := value.(interface{ SpatiaLiteBlob() ([]byte, error) })
	if !ok {
		return nil, false
	}
	blob, err := encoder.SpatiaLiteBlob()
	if err != nil {
		return nil, false
	}
	return blob, true
}
