package sqlite

import "testing"

func TestRangeFrameIndices(t *testing.T) {
	ordered := []int{0, 1, 2}
	orderValues := [][]any{{int64(5)}, {int64(10)}, {int64(20)}}
	got := windowFrameIndices("RANGE BETWEEN 1 PRECEDING AND 1 FOLLOWING", 1, ordered, orderValues)
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("near = %v", got)
	}
	got = windowFrameIndices("RANGE BETWEEN 5 PRECEDING AND CURRENT ROW", 1, ordered, orderValues)
	if len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("previous = %v", got)
	}
}

func TestRangeBound(t *testing.T) {
	if got := rangeBound("1 PRECEDING", 10, true); got != 9 {
		t.Fatalf("preceding = %v", got)
	}
	if got := rangeBound("1 FOLLOWING", 10, false); got != 11 {
		t.Fatalf("following = %v", got)
	}
	mode, bounds, exclude := parseFrameSpec("RANGE BETWEEN 1 PRECEDING AND 1 FOLLOWING")
	if mode != "RANGE" || bounds != "BETWEEN 1 PRECEDING AND 1 FOLLOWING" || exclude != "" {
		t.Fatalf("spec = %q %q %q", mode, bounds, exclude)
	}
}

func TestRangeFrameDirect(t *testing.T) {
	got, ok := rangeFrameIndices("BETWEEN 1 PRECEDING AND 1 FOLLOWING", "", 1, []int{0, 1, 2}, [][]any{{int64(5)}, {int64(10)}, {int64(20)}})
	if !ok || len(got) != 1 || got[0] != 1 {
		t.Fatalf("direct = %v, %v", got, ok)
	}
}
