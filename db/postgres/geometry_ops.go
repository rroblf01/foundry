package postgres

import (
	"fmt"
	"math"
)

const earthRadius = 6378137.0

// TransformSRID reprojects between WGS84 (4326) and Web Mercator (3857).
func (g Geometry) TransformSRID(target int32) (Geometry, error) {
	source := g.SRID
	if source == 0 {
		source = 4326
	}
	if source == target {
		return g.clone(), nil
	}
	result := g.clone()
	result.EWKB = nil
	result.SRID = target
	switch {
	case source == 4326 && target == 3857:
		transformGeometryPoints(&result, func(point *Point) {
			latitude := math.Max(-85.05112878, math.Min(85.05112878, point.Y))
			point.X = point.X * earthRadius * math.Pi / 180
			point.Y = math.Log(math.Tan((90+latitude)*math.Pi/360)) * earthRadius
		})
	case source == 3857 && target == 4326:
		transformGeometryPoints(&result, func(point *Point) {
			point.X = point.X / earthRadius * 180 / math.Pi
			point.Y = (2*math.Atan(math.Exp(point.Y/earthRadius)) - math.Pi/2) * 180 / math.Pi
		})
	default:
		return Geometry{}, fmt.Errorf("postgres: unsupported SRID transform %d -> %d", source, target)
	}
	return result, nil
}

func transformGeometryPoints(g *Geometry, transform func(*Point)) {
	for i := range g.Points {
		for j := range g.Points[i] {
			transform(&g.Points[i][j])
		}
	}
	for i := range g.Parts {
		transformGeometryPoints(&g.Parts[i], transform)
	}
}

func (g Geometry) clone() Geometry {
	out := g
	out.EWKB = append([]byte(nil), g.EWKB...)
	out.Points = make([][]Point, len(g.Points))
	for i, ring := range g.Points {
		out.Points[i] = append([]Point(nil), ring...)
	}
	out.Parts = make([]Geometry, len(g.Parts))
	for i, part := range g.Parts {
		out.Parts[i] = part.clone()
	}
	return out
}

// Union returns the union of two geometries when it can be represented
// simply: containment, disjoint collections, or equal points. Partial polygon
// overlaps return an error.
func (g Geometry) Union(other Geometry) (Geometry, error) {
	if err := compatibleSRID(g, other); err != nil {
		return Geometry{}, err
	}
	if g.IsEmpty() {
		return other.clone(), nil
	}
	if other.IsEmpty() {
		return g.clone(), nil
	}
	if g.Contains(other) {
		return g.clone(), nil
	}
	if other.Contains(g) {
		return other.clone(), nil
	}
	if g.Kind == "Point" && other.Kind == "Point" {
		left := g.Points[0][0]
		right := other.Points[0][0]
		if left.X == right.X && left.Y == right.Y {
			return g.clone(), nil
		}
	}
	if g.Intersects(other) {
		return Geometry{}, fmt.Errorf("postgres: union of partially overlapping geometries is not supported")
	}
	parts := append(g.components(), other.components()...)
	kind := "GeometryCollection"
	allPolygons := true
	for _, part := range parts {
		if part.Kind != "Polygon" {
			allPolygons = false
			break
		}
	}
	if allPolygons {
		kind = "MultiPolygon"
	}
	return Geometry{Kind: kind, SRID: g.SRID, Parts: parts}, nil
}

// Intersection returns the shared geometry for simple cases and clips convex
// polygon overlaps.
func (g Geometry) Intersection(other Geometry) (Geometry, error) {
	if err := compatibleSRID(g, other); err != nil {
		return Geometry{}, err
	}
	if g.IsEmpty() || other.IsEmpty() {
		return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
	}
	if g.Contains(other) {
		return other.clone(), nil
	}
	if other.Contains(g) {
		return g.clone(), nil
	}
	if g.Kind == "Point" && other.Kind == "Point" {
		left := g.Points[0][0]
		right := other.Points[0][0]
		if left.X == right.X && left.Y == right.Y {
			return g.clone(), nil
		}
		return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
	}
	if g.Kind == "Polygon" && other.Kind == "Polygon" && g.Intersects(other) {
		if len(g.Points) == 0 || len(other.Points) == 0 {
			return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
		}
		clipped := clipPolygon(g.Points[0], other.Points[0])
		if len(clipped) < 3 {
			return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
		}
		clipped = append(clipped, clipped[0])
		return Geometry{Kind: "Polygon", SRID: g.SRID, Points: [][]Point{clipped}}, nil
	}
	return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
}

func compatibleSRID(first, second Geometry) error {
	if first.SRID != 0 && second.SRID != 0 && first.SRID != second.SRID {
		return fmt.Errorf("postgres: SRID mismatch %d and %d", first.SRID, second.SRID)
	}
	return nil
}

func (g Geometry) components() []Geometry {
	if len(g.Parts) > 0 {
		return append([]Geometry(nil), g.Parts...)
	}
	return []Geometry{g.clone()}
}

func clipPolygon(subject, clip []Point) []Point {
	if len(subject) < 3 || len(clip) < 3 {
		return nil
	}
	if signedArea(clip) < 0 {
		reversed := make([]Point, len(clip))
		for i := range clip {
			reversed[i] = clip[len(clip)-1-i]
		}
		clip = reversed
	}
	output := append([]Point(nil), subject...)
	for i := range clip {
		edgeStart := clip[i]
		edgeEnd := clip[(i+1)%len(clip)]
		input := output
		output = nil
		if len(input) == 0 {
			break
		}
		for j := range input {
			current := input[j]
			previous := input[(j+len(input)-1)%len(input)]
			currentInside := edgeInside(edgeStart, edgeEnd, current)
			previousInside := edgeInside(edgeStart, edgeEnd, previous)
			if currentInside {
				if !previousInside {
					if intersection, ok := segmentLineIntersection(previous, current, edgeStart, edgeEnd); ok {
						output = append(output, intersection)
					}
				}
				output = append(output, current)
			} else if previousInside {
				if intersection, ok := segmentLineIntersection(previous, current, edgeStart, edgeEnd); ok {
					output = append(output, intersection)
				}
			}
		}
	}
	return output
}

func edgeInside(start, end, point Point) bool {
	return (end.X-start.X)*(point.Y-start.Y)-(end.Y-start.Y)*(point.X-start.X) >= 0
}

func segmentLineIntersection(a, b, c, d Point) (Point, bool) {
	denominator := (b.X-a.X)*(d.Y-c.Y) - (b.Y-a.Y)*(d.X-c.X)
	if math.Abs(denominator) < 1e-12 {
		return Point{}, false
	}
	t := ((c.X-a.X)*(d.Y-c.Y) - (c.Y-a.Y)*(d.X-c.X)) / denominator
	return Point{X: a.X + t*(b.X-a.X), Y: a.Y + t*(b.Y-a.Y)}, true
}
