package postgres

import (
	"fmt"
	"math"
	"sort"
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
	// MultiPolygon and polygon-only GeometryCollection values are flattened and
	// merged part by part, so overlapping collections behave like their union.
	if merged, ok := unionPolygonCollections(g, other); ok {
		return merged, nil
	}
	if g.Intersects(other) {
		if g.Kind == "Polygon" && other.Kind == "Polygon" {
			if len(g.Points) == 1 && len(other.Points) == 1 {
				if merged, ok := unionPolygons(g, other); ok {
					return merged, nil
				}
				if merged, ok := unionRectangles(g, other); ok {
					return merged, nil
				}
			}
			if merged, ok := unionGeneralPolygons(g, other); ok {
				return merged, nil
			}
		}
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

// polygonParts flattens a Polygon, MultiPolygon or polygon-only
// GeometryCollection into individual Polygon components.
func polygonParts(g Geometry) ([]Geometry, bool) {
	switch g.Kind {
	case "Polygon":
		if len(g.Points) == 0 {
			return nil, false
		}
		return []Geometry{g.clone()}, true
	case "MultiPolygon", "GeometryCollection":
		var parts []Geometry
		for _, part := range g.Parts {
			sub, ok := polygonParts(part)
			if !ok {
				return nil, false
			}
			parts = append(parts, sub...)
		}
		return parts, len(parts) > 0
	default:
		return nil, false
	}
}

func unionPolygonCollections(first, second Geometry) (Geometry, bool) {
	left, ok := polygonParts(first)
	if !ok {
		return Geometry{}, false
	}
	right, ok := polygonParts(second)
	if !ok {
		return Geometry{}, false
	}
	parts, ok := mergePolygonParts(append(left, right...))
	if !ok {
		return Geometry{}, false
	}
	srid := first.SRID
	if srid == 0 {
		srid = second.SRID
	}
	if len(parts) == 1 {
		result := parts[0]
		result.SRID = srid
		return result, true
	}
	return Geometry{Kind: "MultiPolygon", SRID: srid, Parts: parts}, true
}

// mergePolygonParts repeatedly unions overlapping parts until the list is
// stable. Containment removes the covered part outright.
func mergePolygonParts(parts []Geometry) ([]Geometry, bool) {
	list := append([]Geometry(nil), parts...)
	guard := 0
	limit := len(parts)*8 + 16
	for {
		if guard > limit {
			return nil, false
		}
		guard++
		changed := false
		for i := 0; i < len(list) && !changed; i++ {
			for j := i + 1; j < len(list); j++ {
				switch {
				case list[i].Contains(list[j]):
					list = append(list[:j], list[j+1:]...)
					changed = true
				case list[j].Contains(list[i]):
					list = append(list[:i], list[i+1:]...)
					changed = true
				case list[i].Intersects(list[j]):
					merged, ok := unionTwoPolygons(list[i], list[j])
					if !ok {
						return nil, false
					}
					replacement := merged.Parts
					if merged.Kind != "MultiPolygon" {
						replacement = []Geometry{merged}
					}
					next := make([]Geometry, 0, len(list))
					next = append(next, list[:i]...)
					next = append(next, replacement...)
					next = append(next, list[i+1:j]...)
					next = append(next, list[j+1:]...)
					list = next
					changed = true
				}
				if changed {
					break
				}
			}
		}
		if !changed {
			return list, true
		}
	}
}

func unionTwoPolygons(first, second Geometry) (Geometry, bool) {
	if len(first.Points) == 1 && len(second.Points) == 1 {
		if merged, ok := unionPolygons(first, second); ok {
			return merged, true
		}
		if merged, ok := unionRectangles(first, second); ok {
			return merged, true
		}
	}
	return unionGeneralPolygons(first, second)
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
		rings := [][]Point{append(clipped, clipped[0])}
		for _, hole := range g.Points[1:] {
			clippedHole := clipPolygon(hole, other.Points[0])
			if len(clippedHole) >= 3 {
				rings = append(rings, append(clippedHole, clippedHole[0]))
			}
		}
		return Geometry{Kind: "Polygon", SRID: g.SRID, Points: rings}, nil
	}
	return Geometry{Kind: "GeometryCollection", SRID: g.SRID}, nil
}

func (g Geometry) hasHoles() bool { return g.Kind == "Polygon" && len(g.Points) > 1 }

func (g Geometry) overlapsHole(other Geometry) bool {
	for _, hole := range g.Points[1:] {
		for _, point := range other.allPoints() {
			if ringContains(hole, point) {
				return true
			}
		}
		for _, point := range hole {
			if other.containsPoint(point) {
				return true
			}
		}
	}
	return false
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

func unionPolygons(first, second Geometry) (Geometry, bool) {
	if len(first.Points) == 0 || len(second.Points) == 0 {
		return Geometry{}, false
	}
	ringA := clockwise(first.Points[0])
	ringB := clockwise(second.Points[0])
	var intersections []Point
	for i := 0; i < len(ringA); i++ {
		a1 := ringA[i]
		a2 := ringA[(i+1)%len(ringA)]
		for j := 0; j < len(ringB); j++ {
			b1 := ringB[j]
			b2 := ringB[(j+1)%len(ringB)]
			if point, ok := segmentIntersectionPoint(a1, a2, b1, b2); ok && !hasPoint(intersections, point) {
				intersections = append(intersections, point)
			}
		}
	}
	if len(intersections) != 2 {
		return Geometry{}, false
	}
	augmentedA := augmentRing(ringA, intersections)
	augmentedB := augmentRing(ringB, intersections)
	startA, endA := pointIndices(augmentedA, intersections[0], intersections[1])
	startB, endB := pointIndices(augmentedB, intersections[0], intersections[1])
	if startA < 0 || endA < 0 || startB < 0 || endB < 0 {
		return Geometry{}, false
	}
	arcA := arcBetween(augmentedA, startA, endA)
	arcAReverse := arcBetween(augmentedA, endA, startA)
	arcB := arcBetween(augmentedB, startB, endB)
	arcBReverse := arcBetween(augmentedB, endB, startB)
	otherB := second
	otherA := first
	var union []Point
	if arcOutside(arcA, otherB) && arcOutside(arcBReverse, otherA) {
		union = append(arcA[:len(arcA)-1], arcBReverse...)
	} else if arcOutside(arcAReverse, otherB) && arcOutside(arcB, otherA) {
		union = append(arcAReverse[:len(arcAReverse)-1], arcB...)
	} else {
		return Geometry{}, false
	}
	if len(union) > 1 && samePoint(union[0], union[len(union)-1]) {
		union = union[:len(union)-1]
	}
	union = dedupePoints(union)
	if len(union) < 3 {
		return Geometry{}, false
	}
	union = append(union, union[0])
	return Geometry{Kind: "Polygon", SRID: first.SRID, Points: [][]Point{union}}, true
}

// unionGeneralPolygons merges two polygons by splitting every boundary ring
// at the crossings with the other polygon and stitching the arcs that remain
// outside it. It accepts non-rectilinear outlines, concave shells and holes,
// and any number of crossings. The result keeps outer rings counter-clockwise
// and holes clockwise.
func unionGeneralPolygons(first, second Geometry) (Geometry, bool) {
	if first.Kind != "Polygon" || second.Kind != "Polygon" {
		return Geometry{}, false
	}
	ringsA := orientedRings(first)
	ringsB := orientedRings(second)
	if len(ringsA) == 0 || len(ringsB) == 0 {
		return Geometry{}, false
	}
	type cut struct {
		ring  int
		edge  int
		t     float64
		point Point
	}
	var cutsA, cutsB []cut
	for ringA := range ringsA {
		for i := range ringsA[ringA] {
			a1 := ringsA[ringA][i]
			a2 := ringsA[ringA][(i+1)%len(ringsA[ringA])]
			for ringB := range ringsB {
				for j := range ringsB[ringB] {
					b1 := ringsB[ringB][j]
					b2 := ringsB[ringB][(j+1)%len(ringsB[ringB])]
					point, ok := segmentIntersectionPoint(a1, a2, b1, b2)
					if !ok {
						continue
					}
					cutsA = append(cutsA, cut{ring: ringA, edge: i, t: segmentParameter(point, a1, a2), point: point})
					cutsB = append(cutsB, cut{ring: ringB, edge: j, t: segmentParameter(point, b1, b2), point: point})
				}
			}
		}
	}
	for ringA := range ringsA {
		for i := range ringsA[ringA] {
			a1 := ringsA[ringA][i]
			a2 := ringsA[ringA][(i+1)%len(ringsA[ringA])]
			for ringB := range ringsB {
				for _, vertex := range ringsB[ringB] {
					if samePoint(vertex, a1) || samePoint(vertex, a2) || !pointOnSegment(vertex, a1, a2) {
						continue
					}
					t := segmentParameter(vertex, a1, a2)
					if t <= 1e-9 || t >= 1-1e-9 {
						continue
					}
					cutsA = append(cutsA, cut{ring: ringA, edge: i, t: t, point: vertex})
				}
			}
		}
	}
	for ringB := range ringsB {
		for j := range ringsB[ringB] {
			b1 := ringsB[ringB][j]
			b2 := ringsB[ringB][(j+1)%len(ringsB[ringB])]
			for ringA := range ringsA {
				for _, vertex := range ringsA[ringA] {
					if samePoint(vertex, b1) || samePoint(vertex, b2) || !pointOnSegment(vertex, b1, b2) {
						continue
					}
					t := segmentParameter(vertex, b1, b2)
					if t <= 1e-9 || t >= 1-1e-9 {
						continue
					}
					cutsB = append(cutsB, cut{ring: ringB, edge: j, t: t, point: vertex})
				}
			}
		}
	}
	type segment struct{ start, end Point }
	split := func(rings [][]Point, cuts []cut) [][]segment {
		out := make([][]segment, len(rings))
		for ringIndex := range rings {
			ring := rings[ringIndex]
			for i := range ring {
				points := []Point{ring[i]}
				var edgeCuts []cut
				for _, candidate := range cuts {
					if candidate.ring == ringIndex && candidate.edge == i {
						edgeCuts = append(edgeCuts, candidate)
					}
				}
				sort.Slice(edgeCuts, func(x, y int) bool { return edgeCuts[x].t < edgeCuts[y].t })
				for _, candidate := range edgeCuts {
					if !samePoint(points[len(points)-1], candidate.point) {
						points = append(points, candidate.point)
					}
				}
				end := ring[(i+1)%len(ring)]
				if !samePoint(points[len(points)-1], end) {
					points = append(points, end)
				}
				for k := 0; k+1 < len(points); k++ {
					if !samePoint(points[k], points[k+1]) {
						out[ringIndex] = append(out[ringIndex], segment{start: points[k], end: points[k+1]})
					}
				}
			}
		}
		return out
	}
	type edge struct{ start, end Point }
	var edges []edge
	add := func(rings [][]segment, other Geometry) {
		for _, parts := range rings {
			for _, part := range parts {
				midpoint := Point{X: (part.start.X + part.end.X) / 2, Y: (part.start.Y + part.end.Y) / 2}
				if other.containsPoint(midpoint) && !pointOnBoundary(other, midpoint) {
					continue
				}
				if segmentOnBoundary(other, part.start, part.end) {
					continue
				}
				duplicate := false
				for _, existing := range edges {
					if (samePoint(existing.start, part.start) && samePoint(existing.end, part.end)) ||
						(samePoint(existing.start, part.end) && samePoint(existing.end, part.start)) {
						duplicate = true
						break
					}
				}
				if !duplicate {
					edges = append(edges, edge{start: part.start, end: part.end})
				}
			}
		}
	}
	add(split(ringsA, cutsA), second)
	add(split(ringsB, cutsB), first)
	if len(edges) < 3 {
		return Geometry{}, false
	}
	key := func(point Point) string {
		return fmt.Sprintf("%.9f,%.9f", point.X, point.Y)
	}
	outgoing := make(map[string][]int)
	for i, current := range edges {
		outgoing[key(current.start)] = append(outgoing[key(current.start)], i)
	}
	used := make([]bool, len(edges))
	var rings [][]Point
	for i := range edges {
		if used[i] {
			continue
		}
		startKey := key(edges[i].start)
		ring := []Point{edges[i].start}
		current := i
		closed := false
		for {
			if used[current] {
				break
			}
			used[current] = true
			ring = append(ring, edges[current].end)
			endKey := key(edges[current].end)
			if endKey == startKey {
				closed = true
				break
			}
			next := -1
			for _, candidate := range outgoing[endKey] {
				if !used[candidate] {
					next = candidate
					break
				}
			}
			if next < 0 {
				break
			}
			current = next
		}
		if closed {
			ring = dedupePoints(ring)
		}
		if closed && len(ring) >= 4 {
			rings = append(rings, ring)
		}
	}
	if len(rings) == 0 {
		return Geometry{}, false
	}
	var outers, holes [][]Point
	for _, ring := range rings {
		if signedArea(ring) >= 0 {
			outers = append(outers, ring)
		} else {
			holes = append(holes, ring)
		}
	}
	if len(outers) == 0 {
		return Geometry{}, false
	}
	parts := make([]Geometry, 0, len(outers))
	for _, outer := range outers {
		rings := [][]Point{outer}
		for _, hole := range holes {
			if ringContains(outer, hole[0]) {
				rings = append(rings, hole)
			}
		}
		parts = append(parts, Geometry{Kind: "Polygon", SRID: first.SRID, Points: rings})
	}
	if len(parts) == 1 {
		return parts[0], true
	}
	return Geometry{Kind: "MultiPolygon", SRID: first.SRID, Parts: parts}, true
}

func orientedRings(geometry Geometry) [][]Point {
	rings := make([][]Point, 0, len(geometry.Points))
	for i, ring := range geometry.Points {
		points := append([]Point(nil), ring...)
		if len(points) > 1 && samePoint(points[0], points[len(points)-1]) {
			points = points[:len(points)-1]
		}
		if len(points) < 3 {
			continue
		}
		counterClockwise := signedArea(points) >= 0
		if (i == 0) != counterClockwise {
			for left, right := 0, len(points)-1; left < right; left, right = left+1, right-1 {
				points[left], points[right] = points[right], points[left]
			}
		}
		rings = append(rings, points)
	}
	return rings
}

func dedupePoints(points []Point) []Point {
	out := points[:0]
	for _, point := range points {
		if len(out) == 0 || !samePoint(out[len(out)-1], point) {
			out = append(out, point)
		}
	}
	return out
}

func clockwise(ring []Point) []Point {
	out := append([]Point(nil), ring...)
	if len(out) > 1 && samePoint(out[0], out[len(out)-1]) {
		out = out[:len(out)-1]
	}
	if signedArea(out) < 0 {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func augmentRing(ring []Point, intersections []Point) []Point {
	var out []Point
	for i := 0; i < len(ring); i++ {
		current := ring[i]
		next := ring[(i+1)%len(ring)]
		if len(out) == 0 || !samePoint(out[len(out)-1], current) {
			out = append(out, current)
		}
		type insertion struct {
			t     float64
			point Point
		}
		var inserts []insertion
		for _, candidate := range intersections {
			if !pointOnSegment(candidate, current, next) {
				continue
			}
			t := segmentParameter(candidate, current, next)
			inserts = append(inserts, insertion{t: t, point: candidate})
		}
		for i := 0; i < len(inserts); i++ {
			for j := i + 1; j < len(inserts); j++ {
				if inserts[j].t < inserts[i].t {
					inserts[i], inserts[j] = inserts[j], inserts[i]
				}
			}
		}
		for _, insert := range inserts {
			if !samePoint(out[len(out)-1], insert.point) {
				out = append(out, insert.point)
			}
		}
	}
	return out
}

func pointIndices(ring []Point, first, second Point) (int, int) {
	firstIndex, secondIndex := -1, -1
	for i, point := range ring {
		if samePoint(point, first) {
			firstIndex = i
		}
		if samePoint(point, second) {
			secondIndex = i
		}
	}
	return firstIndex, secondIndex
}

func arcBetween(ring []Point, start, end int) []Point {
	if start == end || start < 0 || end < 0 || len(ring) == 0 {
		return nil
	}
	out := []Point{ring[start]}
	for i := start; i != end; {
		i = (i + 1) % len(ring)
		out = append(out, ring[i])
	}
	return out
}

func arcOutside(arc []Point, other Geometry) bool {
	for _, point := range arc {
		if other.containsPoint(point) || pointOnBoundary(other, point) {
			continue
		}
		return true
	}
	return false
}

// segmentOnBoundary reports whether a whole segment lies on the boundary of
// geometry and geometry covers the side opposite to the segment's interior.
// Shared edges with both polygons on the same side stay on the union boundary;
// shared edges with the other polygon on the opposite side are interior.
func segmentOnBoundary(geometry Geometry, start, end Point) bool {
	if !pointOnBoundary(geometry, start) || !pointOnBoundary(geometry, end) {
		return false
	}
	midpoint := Point{X: (start.X + end.X) / 2, Y: (start.Y + end.Y) / 2}
	if !pointOnBoundary(geometry, midpoint) {
		return false
	}
	dx := end.X - start.X
	dy := end.Y - start.Y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return false
	}
	epsilon := 1e-6 * math.Max(1, length)
	right := Point{
		X: midpoint.X + dy/length*epsilon,
		Y: midpoint.Y - dx/length*epsilon,
	}
	return geometry.containsPoint(right)
}

func pointOnBoundary(geometry Geometry, point Point) bool {
	for _, segment := range geometry.segments() {
		if pointOnSegment(point, segment[0], segment[1]) {
			return true
		}
	}
	return false
}

func pointOnSegment(point, start, end Point) bool {
	cross := (end.X-start.X)*(point.Y-start.Y) - (end.Y-start.Y)*(point.X-start.X)
	if math.Abs(cross) > 1e-9 {
		return false
	}
	return point.X >= math.Min(start.X, end.X)-1e-9 && point.X <= math.Max(start.X, end.X)+1e-9 &&
		point.Y >= math.Min(start.Y, end.Y)-1e-9 && point.Y <= math.Max(start.Y, end.Y)+1e-9
}

func segmentParameter(point, start, end Point) float64 {
	dx := end.X - start.X
	dy := end.Y - start.Y
	if math.Abs(dx) > math.Abs(dy) {
		if dx == 0 {
			return 0
		}
		return (point.X - start.X) / dx
	}
	if dy == 0 {
		return 0
	}
	return (point.Y - start.Y) / dy
}

func segmentIntersectionPoint(a, b, c, d Point) (Point, bool) {
	denominator := (b.X-a.X)*(d.Y-c.Y) - (b.Y-a.Y)*(d.X-c.X)
	if math.Abs(denominator) < 1e-12 {
		return Point{}, false
	}
	t := ((c.X-a.X)*(d.Y-c.Y) - (c.Y-a.Y)*(d.X-c.X)) / denominator
	u := ((c.X-a.X)*(b.Y-a.Y) - (c.Y-a.Y)*(b.X-a.X)) / denominator
	const epsilon = 1e-9
	if t <= epsilon || t >= 1-epsilon || u <= epsilon || u >= 1-epsilon {
		return Point{}, false
	}
	return Point{X: a.X + t*(b.X-a.X), Y: a.Y + t*(b.Y-a.Y)}, true
}

func hasPoint(points []Point, candidate Point) bool {
	for _, point := range points {
		if samePoint(point, candidate) {
			return true
		}
	}
	return false
}

func samePoint(first, second Point) bool {
	return math.Abs(first.X-second.X) < 1e-9 && math.Abs(first.Y-second.Y) < 1e-9
}

type rectangle struct {
	minX float64
	minY float64
	maxX float64
	maxY float64
}

func rectangleOf(geometry Geometry) (rectangle, bool) {
	if geometry.Kind != "Polygon" || len(geometry.Points) != 1 {
		return rectangle{}, false
	}
	points := geometry.Points[0]
	if len(points) == 5 && samePoint(points[0], points[4]) {
		points = points[:4]
	}
	if len(points) != 4 {
		return rectangle{}, false
	}
	rect := rectangle{minX: points[0].X, minY: points[0].Y, maxX: points[0].X, maxY: points[0].Y}
	for _, point := range points[1:] {
		if point.X < rect.minX {
			rect.minX = point.X
		}
		if point.X > rect.maxX {
			rect.maxX = point.X
		}
		if point.Y < rect.minY {
			rect.minY = point.Y
		}
		if point.Y > rect.maxY {
			rect.maxY = point.Y
		}
	}
	for i := range points {
		next := points[(i+1)%len(points)]
		if points[i].X != next.X && points[i].Y != next.Y {
			return rectangle{}, false
		}
	}
	return rect, true
}

func insideRectangle(rect rectangle, x, y float64) bool {
	return x >= rect.minX-1e-9 && x <= rect.maxX+1e-9 && y >= rect.minY-1e-9 && y <= rect.maxY+1e-9
}

func unionRectangles(first, second Geometry) (Geometry, bool) {
	left, ok := rectangleOf(first)
	if !ok {
		return Geometry{}, false
	}
	right, ok := rectangleOf(second)
	if !ok {
		return Geometry{}, false
	}
	xs := uniqueSorted([]float64{left.minX, left.maxX, right.minX, right.maxX})
	ys := uniqueSorted([]float64{left.minY, left.maxY, right.minY, right.maxY})
	inside := make(map[string]bool)
	for i := 0; i+1 < len(xs); i++ {
		for j := 0; j+1 < len(ys); j++ {
			centerX := (xs[i] + xs[i+1]) / 2
			centerY := (ys[j] + ys[j+1]) / 2
			if insideRectangle(left, centerX, centerY) || insideRectangle(right, centerX, centerY) {
				inside[fmt.Sprintf("%d,%d", i, j)] = true
			}
		}
	}
	points := make(map[string]Point)
	edges := make(map[string]string)
	addEdge := func(a, b Point) {
		aKey := pointKey(a)
		points[aKey] = a
		points[pointKey(b)] = b
		edges[aKey] = pointKey(b)
	}
	for i := 0; i+1 < len(xs); i++ {
		for j := 0; j+1 < len(ys); j++ {
			if !inside[fmt.Sprintf("%d,%d", i, j)] {
				continue
			}
			x0, x1 := xs[i], xs[i+1]
			y0, y1 := ys[j], ys[j+1]
			if !inside[fmt.Sprintf("%d,%d", i, j-1)] {
				addEdge(Point{X: x0, Y: y0}, Point{X: x1, Y: y0})
			}
			if !inside[fmt.Sprintf("%d,%d", i+1, j)] {
				addEdge(Point{X: x1, Y: y0}, Point{X: x1, Y: y1})
			}
			if !inside[fmt.Sprintf("%d,%d", i, j+1)] {
				addEdge(Point{X: x1, Y: y1}, Point{X: x0, Y: y1})
			}
			if !inside[fmt.Sprintf("%d,%d", i-1, j)] {
				addEdge(Point{X: x0, Y: y1}, Point{X: x0, Y: y0})
			}
		}
	}
	var loops [][]Point
	for len(edges) > 0 {
		var start string
		for key := range edges {
			start = key
			break
		}
		loop := []Point{points[start]}
		current := start
		for {
			next, ok := edges[current]
			if !ok {
				break
			}
			delete(edges, current)
			current = next
			loop = append(loop, points[current])
			if current == start {
				break
			}
		}
		if len(loop) >= 4 {
			loops = append(loops, loop)
		}
	}
	if len(loops) == 0 {
		return Geometry{}, false
	}
	if len(loops) == 1 {
		return Geometry{Kind: "Polygon", SRID: first.SRID, Points: loops}, true
	}
	parts := make([]Geometry, len(loops))
	for i, loop := range loops {
		parts[i] = Geometry{Kind: "Polygon", SRID: first.SRID, Points: [][]Point{loop}}
	}
	return Geometry{Kind: "MultiPolygon", SRID: first.SRID, Parts: parts}, true
}

func uniqueSorted(values []float64) []float64 {
	sort.Float64s(values)
	out := values[:0]
	for _, value := range values {
		if len(out) == 0 || math.Abs(out[len(out)-1]-value) > 1e-9 {
			out = append(out, value)
		}
	}
	return out
}

func pointKey(point Point) string {
	return fmt.Sprintf("%.9f,%.9f", point.X, point.Y)
}

// Dimension returns the topological dimension: 0 for points, 1 for lines, 2
// for polygons and the maximum component dimension for collections.
func (g Geometry) Dimension() int {
	switch g.Kind {
	case "Point", "MultiPoint":
		return 0
	case "LineString", "MultiLineString":
		return 1
	case "Polygon", "MultiPolygon":
		return 2
	case "GeometryCollection":
		dimension := 0
		for _, part := range g.Parts {
			if partDimension := part.Dimension(); partDimension > dimension {
				dimension = partDimension
			}
		}
		return dimension
	}
	if len(g.Parts) > 0 {
		dimension := 0
		for _, part := range g.Parts {
			if partDimension := part.Dimension(); partDimension > dimension {
				dimension = partDimension
			}
		}
		return dimension
	}
	if len(g.Points) > 0 {
		return 1
	}
	return 0
}

// Envelope returns the bounding-box polygon of the geometry.
func (g Geometry) Envelope() (Geometry, bool) {
	minX, minY, maxX, maxY, ok := g.BoundingBox()
	if !ok {
		return Geometry{}, false
	}
	ring := []Point{
		{X: minX, Y: minY},
		{X: minX, Y: maxY},
		{X: maxX, Y: maxY},
		{X: maxX, Y: minY},
		{X: minX, Y: minY},
	}
	return Geometry{Kind: "Polygon", SRID: g.SRID, Points: [][]Point{ring}}, true
}

// Centroid returns a representative point for the geometry. Polygon rings use
// the signed-area centroid of the exterior ring; lines and points average
// their coordinates.
func (g Geometry) Centroid() (Point, bool) {
	if g.Kind == "Polygon" && len(g.Points) > 0 && len(g.Points[0]) >= 3 {
		ring := g.Points[0]
		var twiceArea, cx, cy float64
		for i := 0; i < len(ring)-1; i++ {
			a, b := ring[i], ring[i+1]
			cross := a.X*b.Y - b.X*a.Y
			twiceArea += cross
			cx += (a.X + b.X) * cross
			cy += (a.Y + b.Y) * cross
		}
		if twiceArea != 0 {
			return Point{X: cx / (3 * twiceArea), Y: cy / (3 * twiceArea)}, true
		}
	}
	points := g.allPoints()
	if len(points) == 0 {
		return Point{}, false
	}
	var x, y float64
	for _, point := range points {
		x += point.X
		y += point.Y
	}
	return Point{X: x / float64(len(points)), Y: y / float64(len(points))}, true
}

// Translate returns a copy shifted by dx and dy.
func (g Geometry) Translate(dx, dy float64) Geometry {
	out := g.clone()
	out.EWKB = nil
	translateGeometryPoints(&out, dx, dy)
	return out
}

func translateGeometryPoints(g *Geometry, dx, dy float64) {
	for i := range g.Points {
		for j := range g.Points[i] {
			g.Points[i][j].X += dx
			g.Points[i][j].Y += dy
		}
	}
	for i := range g.Parts {
		translateGeometryPoints(&g.Parts[i], dx, dy)
	}
}

// Scale returns a copy scaled around the origin by sx and sy.
func (g Geometry) Scale(sx, sy float64) Geometry {
	out := g.clone()
	out.EWKB = nil
	scaleGeometryPoints(&out, sx, sy)
	return out
}

func scaleGeometryPoints(g *Geometry, sx, sy float64) {
	for i := range g.Points {
		for j := range g.Points[i] {
			g.Points[i][j].X *= sx
			g.Points[i][j].Y *= sy
		}
	}
	for i := range g.Parts {
		scaleGeometryPoints(&g.Parts[i], sx, sy)
	}
}
