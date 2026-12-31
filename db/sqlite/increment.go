package sqlite

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// errIncrementalFallback asks the caller to use the full table/index rebuild
// path. The incremental path handles common rowid-table inserts, updates and
// deletes; rare shapes (overflow cells, empty non-root leaves, key changes at
// an interior index entry) fall back to the verified rebuild implementation.
var errIncrementalFallback = errors.New("sqlite: incremental write fallback")

func pageBase(pageNum uint32) int {
	if pageNum == 1 {
		return headerSize
	}
	return 0
}

func (db *DB) buildTableCellPage(pageNum uint32, pageType byte, cells [][]byte, rightMost uint32) ([]byte, bool) {
	base := pageBase(pageNum)
	builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, base, pageType)
	for _, cell := range cells {
		if !builder.addCell(cell) {
			return nil, false
		}
	}
	return builder.finish(rightMost), true
}

// ---- Rowid table parsing and mutation ----

type tableLeafEntry struct {
	raw         []byte
	rowid       int64
	hasOverflow bool
}

type tableInteriorEntry struct {
	raw      []byte
	child    uint32
	maxRowid int64
}

func (db *DB) tableLeafEntries(pageNum uint32, page []byte) ([]tableLeafEntry, error) {
	base := pageBase(pageNum)
	if len(page) < base+8 || page[base] != pageLeafTable {
		return nil, fmt.Errorf("%w: page %d is not a table leaf", ErrCorrupt, pageNum)
	}
	cells := int(be16(page[base+3 : base+5]))
	if base+8+2*cells > len(page) {
		return nil, fmt.Errorf("%w: cell array overflows leaf page %d", ErrCorrupt, pageNum)
	}
	entries := make([]tableLeafEntry, 0, cells)
	for i := 0; i < cells; i++ {
		offset := int(be16(page[base+8+2*i:]))
		if offset <= 0 || offset >= len(page) {
			return nil, fmt.Errorf("%w: invalid table cell offset %d", ErrCorrupt, offset)
		}
		payloadLength, n := readVarint(page[offset:])
		if n == 0 {
			return nil, fmt.Errorf("%w: truncated table payload length", ErrCorrupt)
		}
		rowidValue, m := readVarint(page[offset+n:])
		if m == 0 {
			return nil, fmt.Errorf("%w: truncated table rowid", ErrCorrupt)
		}
		local := db.localPayloadSize(int(payloadLength))
		size := n + m + local
		hasOverflow := local < int(payloadLength)
		if hasOverflow {
			size += 4
		}
		if offset+size > len(page) {
			return nil, fmt.Errorf("%w: table cell overflows page %d", ErrCorrupt, pageNum)
		}
		entries = append(entries, tableLeafEntry{
			raw:         append([]byte(nil), page[offset:offset+size]...),
			rowid:       int64(rowidValue),
			hasOverflow: hasOverflow,
		})
	}
	return entries, nil
}

func (db *DB) tableInteriorEntries(pageNum uint32, page []byte) ([]tableInteriorEntry, uint32, error) {
	base := pageBase(pageNum)
	if len(page) < base+12 || page[base] != pageInteriorTable {
		return nil, 0, fmt.Errorf("%w: page %d is not a table interior page", ErrCorrupt, pageNum)
	}
	cells := int(be16(page[base+3 : base+5]))
	if base+12+2*cells > len(page) {
		return nil, 0, fmt.Errorf("%w: cell array overflows interior page %d", ErrCorrupt, pageNum)
	}
	entries := make([]tableInteriorEntry, 0, cells)
	for i := 0; i < cells; i++ {
		offset := int(be16(page[base+12+2*i:]))
		if offset+4 > len(page) {
			return nil, 0, fmt.Errorf("%w: invalid table interior cell offset %d", ErrCorrupt, offset)
		}
		value, n := readVarint(page[offset+4:])
		if n == 0 {
			return nil, 0, fmt.Errorf("%w: truncated table interior key", ErrCorrupt)
		}
		entries = append(entries, tableInteriorEntry{
			raw:      append([]byte(nil), page[offset:offset+4+n]...),
			child:    be32(page[offset:]),
			maxRowid: int64(value),
		})
	}
	rightMost := be32(page[base+8 : base+12])
	return entries, rightMost, nil
}

func (db *DB) tableMaxRowid(root uint32) (int64, error) {
	pageNum := root
	for {
		page, err := db.p.page(pageNum)
		if err != nil {
			return 0, err
		}
		base := pageBase(pageNum)
		if len(page) < base+8 {
			return 0, fmt.Errorf("%w: short table page %d", ErrCorrupt, pageNum)
		}
		switch page[base] {
		case pageLeafTable:
			entries, err := db.tableLeafEntries(pageNum, page)
			if err != nil {
				return 0, err
			}
			if len(entries) == 0 {
				return 0, nil
			}
			return entries[len(entries)-1].rowid, nil
		case pageInteriorTable:
			if len(page) < base+12 {
				return 0, fmt.Errorf("%w: short table interior page %d", ErrCorrupt, pageNum)
			}
			pageNum = be32(page[base+8 : base+12])
		default:
			return 0, fmt.Errorf("%w: page %d is not a table page", ErrCorrupt, pageNum)
		}
	}
}

type tablePathStep struct {
	page       uint32
	childIndex int // 0..len(entries)-1 for a cell child, len(entries) for rightmost
	cells      int
}

type tableLeafLocation struct {
	path       []tablePathStep
	pageNum    uint32
	entries    []tableLeafEntry
	entryIndex int
	maxRowid   int64
}

// locateTableRow finds the leaf page containing rowid (or the insertion leaf
// when exact is false). The returned path records each parent page and the
// child position chosen.
func (db *DB) locateTableRow(root uint32, rowid int64) (*tableLeafLocation, error) {
	var path []tablePathStep
	pageNum := root
	for {
		page, err := db.pageCopy(pageNum)
		if err != nil {
			return nil, err
		}
		base := pageBase(pageNum)
		if len(page) < base+8 {
			return nil, fmt.Errorf("%w: short table page %d", ErrCorrupt, pageNum)
		}
		switch page[base] {
		case pageLeafTable:
			entries, err := db.tableLeafEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].rowid >= rowid })
			if idx < len(entries) && entries[idx].rowid != rowid {
				return nil, errIncrementalFallback
			}
			if idx >= len(entries) {
				return nil, errIncrementalFallback
			}
			return &tableLeafLocation{path: path, pageNum: pageNum, entries: entries, entryIndex: idx, maxRowid: entries[len(entries)-1].rowid}, nil
		case pageInteriorTable:
			entries, _, err := db.tableInteriorEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].maxRowid >= rowid })
			var child uint32
			if idx < len(entries) {
				child = entries[idx].child
			} else {
				child = be32(page[base+8 : base+12])
			}
			path = append(path, tablePathStep{page: pageNum, childIndex: idx, cells: len(entries)})
			pageNum = child
		default:
			return nil, fmt.Errorf("%w: page %d is not a table page", ErrCorrupt, pageNum)
		}
	}
}

// locateTableInsertLeaf finds the leaf where rowid would be inserted in sorted
// order. The caller separately verifies rowid is greater than the current max.
func (db *DB) locateTableInsertLeaf(root uint32, rowid int64) (*tableLeafLocation, error) {
	var path []tablePathStep
	pageNum := root
	for {
		page, err := db.pageCopy(pageNum)
		if err != nil {
			return nil, err
		}
		base := pageBase(pageNum)
		if len(page) < base+8 {
			return nil, fmt.Errorf("%w: short table page %d", ErrCorrupt, pageNum)
		}
		switch page[base] {
		case pageLeafTable:
			entries, err := db.tableLeafEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].rowid >= rowid })
			if idx < len(entries) {
				return nil, fmt.Errorf("%w: duplicate rowid %d", ErrConstraint, rowid)
			}
			var max int64
			if len(entries) > 0 {
				max = entries[len(entries)-1].rowid
			}
			return &tableLeafLocation{path: path, pageNum: pageNum, entries: entries, entryIndex: len(entries), maxRowid: max}, nil
		case pageInteriorTable:
			entries, _, err := db.tableInteriorEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].maxRowid >= rowid })
			var child uint32
			if idx < len(entries) {
				child = entries[idx].child
			} else {
				child = be32(page[base+8 : base+12])
			}
			path = append(path, tablePathStep{page: pageNum, childIndex: idx, cells: len(entries)})
			pageNum = child
		default:
			return nil, fmt.Errorf("%w: page %d is not a table page", ErrCorrupt, pageNum)
		}
	}
}

type tableInsertResult struct {
	maxRowid  int64
	split     bool
	rightPage uint32
	leftMax   int64
	rightMax  int64
}

func splitTableLeafEntries(entries []tableLeafEntry, pageNum uint32, db *DB) (left, right [][]byte, leftMax, rightMax int64, err error) {
	// Try split points near the middle first so both siblings stay balanced.
	mid := len(entries) / 2
	if mid < 1 {
		mid = 1
	}
	for delta := 0; delta < len(entries); delta++ {
		for _, candidate := range []int{mid + delta, mid - delta} {
			if candidate <= 0 || candidate >= len(entries) {
				continue
			}
			leftRaws := make([][]byte, candidate)
			for i := 0; i < candidate; i++ {
				leftRaws[i] = entries[i].raw
			}
			rightRaws := make([][]byte, len(entries)-candidate)
			for i := candidate; i < len(entries); i++ {
				rightRaws[i-candidate] = entries[i].raw
			}
			if _, ok := db.buildTableCellPage(pageNum, pageLeafTable, leftRaws, 0); !ok {
				continue
			}
			if _, ok := db.buildTableCellPage(2, pageLeafTable, rightRaws, 0); !ok {
				continue
			}
			return leftRaws, rightRaws, entries[candidate-1].rowid, entries[len(entries)-1].rowid, nil
		}
	}
	return nil, nil, 0, 0, errIncrementalFallback
}

func (db *DB) insertTableRightmost(pageNum uint32, isRoot bool, rowid int64, cell []byte) (tableInsertResult, error) {
	page, err := db.pageCopy(pageNum)
	if err != nil {
		return tableInsertResult{}, err
	}
	base := pageBase(pageNum)
	if len(page) < base+8 {
		return tableInsertResult{}, fmt.Errorf("%w: short table page %d", ErrCorrupt, pageNum)
	}
	switch page[base] {
	case pageLeafTable:
		entries, err := db.tableLeafEntries(pageNum, page)
		if err != nil {
			return tableInsertResult{}, err
		}
		entries = append(entries, tableLeafEntry{raw: cell, rowid: rowid})
		raws := make([][]byte, len(entries))
		for i := range entries {
			raws[i] = entries[i].raw
		}
		if data, ok := db.buildTableCellPage(pageNum, pageLeafTable, raws, 0); ok {
			if err := db.writePage(pageNum, data); err != nil {
				return tableInsertResult{}, err
			}
			return tableInsertResult{maxRowid: rowid}, nil
		}
		leftRaw, rightRaw, leftMax, rightMax, err := splitTableLeafEntries(entries, pageNum, db)
		if err != nil {
			return tableInsertResult{}, err
		}
		if isRoot {
			leftPage, err := db.allocatePage()
			if err != nil {
				return tableInsertResult{}, err
			}
			rightPage, err := db.allocatePage()
			if err != nil {
				return tableInsertResult{}, err
			}
			leftData, ok := db.buildTableCellPage(leftPage, pageLeafTable, leftRaw, 0)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			rightData, ok := db.buildTableCellPage(rightPage, pageLeafTable, rightRaw, 0)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			if err := db.writePage(leftPage, leftData); err != nil {
				return tableInsertResult{}, err
			}
			if err := db.writePage(rightPage, rightData); err != nil {
				return tableInsertResult{}, err
			}
			rootCell := interiorCell(leftPage, leftMax)
			rootData, ok := db.buildTableCellPage(pageNum, pageInteriorTable, [][]byte{rootCell}, rightPage)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			if err := db.writePage(pageNum, rootData); err != nil {
				return tableInsertResult{}, err
			}
			return tableInsertResult{maxRowid: rightMax}, nil
		}
		rightPage, err := db.allocatePage()
		if err != nil {
			return tableInsertResult{}, err
		}
		leftData, ok := db.buildTableCellPage(pageNum, pageLeafTable, leftRaw, 0)
		if !ok {
			return tableInsertResult{}, errIncrementalFallback
		}
		rightData, ok := db.buildTableCellPage(rightPage, pageLeafTable, rightRaw, 0)
		if !ok {
			return tableInsertResult{}, errIncrementalFallback
		}
		if err := db.writePage(pageNum, leftData); err != nil {
			return tableInsertResult{}, err
		}
		if err := db.writePage(rightPage, rightData); err != nil {
			return tableInsertResult{}, err
		}
		return tableInsertResult{maxRowid: rightMax, split: true, rightPage: rightPage, leftMax: leftMax, rightMax: rightMax}, nil

	case pageInteriorTable:
		entries, rightMost, err := db.tableInteriorEntries(pageNum, page)
		if err != nil {
			return tableInsertResult{}, err
		}
		childRes, err := db.insertTableRightmost(rightMost, false, rowid, cell)
		if err != nil {
			return tableInsertResult{}, err
		}
		if !childRes.split {
			// The rightmost child's maximum changed, but it is not stored in
			// this node's cells; propagate the new subtree maximum upward.
			return tableInsertResult{maxRowid: childRes.maxRowid}, nil
		}
		newCell := interiorCell(rightMost, childRes.leftMax)
		entries = append(entries, tableInteriorEntry{raw: newCell, child: rightMost, maxRowid: childRes.leftMax})
		rightMost = childRes.rightPage
		overallMax := childRes.rightMax
		raws := make([][]byte, len(entries))
		for i := range entries {
			raws[i] = entries[i].raw
		}
		if data, ok := db.buildTableCellPage(pageNum, pageInteriorTable, raws, rightMost); ok {
			if err := db.writePage(pageNum, data); err != nil {
				return tableInsertResult{}, err
			}
			return tableInsertResult{maxRowid: overallMax}, nil
		}
		// Split the interior page. Choose a split between children so both
		// sides keep at least one child.
		n := len(entries)
		if n < 2 {
			return tableInsertResult{}, errIncrementalFallback
		}
		m := n / 2
		leftEntries := entries[:m]
		leftRightMost := entries[m].child
		rightEntries := entries[m+1:]
		rightRightMost := rightMost
		leftMax := entries[m].maxRowid
		leftRaws := make([][]byte, len(leftEntries))
		for i := range leftEntries {
			leftRaws[i] = leftEntries[i].raw
		}
		rightRaws := make([][]byte, len(rightEntries))
		for i := range rightEntries {
			rightRaws[i] = rightEntries[i].raw
		}
		if isRoot {
			leftPage, err := db.allocatePage()
			if err != nil {
				return tableInsertResult{}, err
			}
			rightPage, err := db.allocatePage()
			if err != nil {
				return tableInsertResult{}, err
			}
			leftData, ok := db.buildTableCellPage(leftPage, pageInteriorTable, leftRaws, leftRightMost)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			rightData, ok := db.buildTableCellPage(rightPage, pageInteriorTable, rightRaws, rightRightMost)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			if err := db.writePage(leftPage, leftData); err != nil {
				return tableInsertResult{}, err
			}
			if err := db.writePage(rightPage, rightData); err != nil {
				return tableInsertResult{}, err
			}
			rootCell := interiorCell(leftPage, leftMax)
			rootData, ok := db.buildTableCellPage(pageNum, pageInteriorTable, [][]byte{rootCell}, rightPage)
			if !ok {
				return tableInsertResult{}, errIncrementalFallback
			}
			if err := db.writePage(pageNum, rootData); err != nil {
				return tableInsertResult{}, err
			}
			return tableInsertResult{maxRowid: overallMax}, nil
		}
		rightPage, err := db.allocatePage()
		if err != nil {
			return tableInsertResult{}, err
		}
		leftData, ok := db.buildTableCellPage(pageNum, pageInteriorTable, leftRaws, leftRightMost)
		if !ok {
			return tableInsertResult{}, errIncrementalFallback
		}
		rightData, ok := db.buildTableCellPage(rightPage, pageInteriorTable, rightRaws, rightRightMost)
		if !ok {
			return tableInsertResult{}, errIncrementalFallback
		}
		if err := db.writePage(pageNum, leftData); err != nil {
			return tableInsertResult{}, err
		}
		if err := db.writePage(rightPage, rightData); err != nil {
			return tableInsertResult{}, err
		}
		return tableInsertResult{maxRowid: overallMax, split: true, rightPage: rightPage, leftMax: leftMax, rightMax: overallMax}, nil
	default:
		return tableInsertResult{}, fmt.Errorf("%w: page %d is not a table page", ErrCorrupt, pageNum)
	}
}

func (db *DB) appendTableRowIncremental(table string, rowid int64, cell []byte) error {
	root, err := db.tableRoot(table)
	if err != nil {
		return err
	}
	maxRowid, err := db.tableMaxRowid(root)
	if err != nil {
		return err
	}
	if rowid <= maxRowid {
		return fmt.Errorf("%w: incremental insert requires increasing rowid", ErrConstraint)
	}
	_, err = db.insertTableRightmost(root, true, rowid, cell)
	return err
}

func (db *DB) tableUpdateRawIncremental(root uint32, rowid int64, newCell []byte) error {
	loc, err := db.locateTableRow(root, rowid)
	if err != nil {
		return err
	}
	old := loc.entries[loc.entryIndex]
	if old.hasOverflow {
		return errIncrementalFallback
	}
	entries := append([]tableLeafEntry(nil), loc.entries...)
	entries[loc.entryIndex] = tableLeafEntry{raw: newCell, rowid: rowid}
	raws := make([][]byte, len(entries))
	for i := range entries {
		raws[i] = entries[i].raw
	}
	data, ok := db.buildTableCellPage(loc.pageNum, pageLeafTable, raws, 0)
	if !ok {
		return errIncrementalFallback
	}
	return db.writePage(loc.pageNum, data)
}

func (db *DB) tableDeleteRowIncremental(root uint32, rowid int64) error {
	loc, err := db.locateTableRow(root, rowid)
	if err != nil {
		return err
	}
	old := loc.entries[loc.entryIndex]
	if old.hasOverflow {
		return errIncrementalFallback
	}
	if len(loc.entries) == 1 && loc.pageNum != root {
		return errIncrementalFallback
	}
	remaining := append([]tableLeafEntry(nil), loc.entries[:loc.entryIndex]...)
	remaining = append(remaining, loc.entries[loc.entryIndex+1:]...)
	raws := make([][]byte, len(remaining))
	for i := range remaining {
		raws[i] = remaining[i].raw
	}
	data, ok := db.buildTableCellPage(loc.pageNum, pageLeafTable, raws, 0)
	if !ok {
		return errIncrementalFallback
	}
	if err := db.writePage(loc.pageNum, data); err != nil {
		return err
	}
	if len(remaining) == 0 || len(loc.path) == 0 {
		return nil
	}
	newMax := remaining[len(remaining)-1].rowid
	// Update separators along the path only where this child's maximum is
	// stored as a cell in its parent.
	for i := len(loc.path) - 1; i >= 0; i-- {
		step := loc.path[i]
		if step.childIndex >= step.cells {
			// This child is its parent's rightmost child, so no parent cell
			// stores its maximum; propagate the changed maximum upward.
			continue
		}
		parentPage, err := db.pageCopy(step.page)
		if err != nil {
			return err
		}
		entries, rightMost, err := db.tableInteriorEntries(step.page, parentPage)
		if err != nil {
			return err
		}
		if step.childIndex < 0 || step.childIndex >= len(entries) {
			return errIncrementalFallback
		}
		entries[step.childIndex].maxRowid = newMax
		entries[step.childIndex].raw = interiorCell(entries[step.childIndex].child, newMax)
		raws := make([][]byte, len(entries))
		for j := range entries {
			raws[j] = entries[j].raw
		}
		parentData, ok := db.buildTableCellPage(step.page, pageInteriorTable, raws, rightMost)
		if !ok {
			return errIncrementalFallback
		}
		if err := db.writePage(step.page, parentData); err != nil {
			return err
		}
		// A non-rightmost child maximum is local to this parent; the parent's
		// own maximum (from its rightmost child) did not change.
		break
	}
	return nil
}

// ---- Index B-tree parsing and mutation ----

type indexLeafEntry struct {
	raw     []byte
	payload []byte
	key     []any
}

type indexInteriorEntry struct {
	raw     []byte
	child   uint32
	payload []byte
	key     []any
}

func (db *DB) indexCellBytes(page []byte, offset, childSize int) ([]byte, []byte, error) {
	if offset < 0 || offset >= len(page) {
		return nil, nil, fmt.Errorf("%w: invalid index cell offset %d", ErrCorrupt, offset)
	}
	p := offset + childSize
	if p >= len(page) {
		return nil, nil, fmt.Errorf("%w: short index cell", ErrCorrupt)
	}
	payloadLength, n := readVarint(page[p:])
	if n == 0 {
		return nil, nil, fmt.Errorf("%w: truncated index payload length", ErrCorrupt)
	}
	local := db.indexLocalPayloadSize(int(payloadLength))
	size := childSize + n + local
	if local < int(payloadLength) {
		size += 4
	}
	if offset+size > len(page) {
		return nil, nil, fmt.Errorf("%w: index cell overflows page", ErrCorrupt)
	}
	raw := append([]byte(nil), page[offset:offset+size]...)
	payload, err := db.indexCellPayload(page, offset, childSize)
	if err != nil {
		return nil, nil, err
	}
	return raw, payload, nil
}

func (db *DB) indexLeafEntries(pageNum uint32, page []byte) ([]indexLeafEntry, error) {
	base := pageBase(pageNum)
	if len(page) < base+8 || page[base] != pageLeafIndex {
		return nil, fmt.Errorf("%w: page %d is not an index leaf", ErrCorrupt, pageNum)
	}
	cells := int(be16(page[base+3 : base+5]))
	if base+8+2*cells > len(page) {
		return nil, fmt.Errorf("%w: cell array overflows index leaf page %d", ErrCorrupt, pageNum)
	}
	entries := make([]indexLeafEntry, 0, cells)
	for i := 0; i < cells; i++ {
		offset := int(be16(page[base+8+2*i:]))
		raw, payload, err := db.indexCellBytes(page, offset, 0)
		if err != nil {
			return nil, err
		}
		key, err := db.decodeRecord(payload)
		if err != nil {
			return nil, err
		}
		entries = append(entries, indexLeafEntry{raw: raw, payload: payload, key: key})
	}
	return entries, nil
}

func (db *DB) indexInteriorEntries(pageNum uint32, page []byte) ([]indexInteriorEntry, uint32, error) {
	base := pageBase(pageNum)
	if len(page) < base+12 || page[base] != pageInteriorIndex {
		return nil, 0, fmt.Errorf("%w: page %d is not an index interior page", ErrCorrupt, pageNum)
	}
	cells := int(be16(page[base+3 : base+5]))
	if base+12+2*cells > len(page) {
		return nil, 0, fmt.Errorf("%w: cell array overflows index interior page %d", ErrCorrupt, pageNum)
	}
	entries := make([]indexInteriorEntry, 0, cells)
	for i := 0; i < cells; i++ {
		offset := int(be16(page[base+12+2*i:]))
		if offset+4 > len(page) {
			return nil, 0, fmt.Errorf("%w: invalid index interior cell offset %d", ErrCorrupt, offset)
		}
		raw, payload, err := db.indexCellBytes(page, offset, 4)
		if err != nil {
			return nil, 0, err
		}
		key, err := db.decodeRecord(payload)
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, indexInteriorEntry{raw: raw, child: be32(page[offset:]), payload: payload, key: key})
	}
	rightMost := be32(page[base+8 : base+12])
	return entries, rightMost, nil
}

// indexSplitPoint picks the cell that moves up when a page of at least three
// cells overflows. Halving by bytes rather than by count keeps both sides
// within a page when key sizes differ widely.
func indexSplitPoint(cells [][]byte) int {
	total := 0
	for _, cell := range cells {
		total += len(cell) + 2
	}
	m, before := 0, 0
	for m < len(cells)-2 && (m == 0 || 2*(before+len(cells[m])+2) <= total) {
		before += len(cells[m]) + 2
		m++
	}
	return m
}

func indexRawWithChild(raw []byte, child uint32) []byte {
	out := append([]byte(nil), raw...)
	put32(out[0:4], child)
	return out
}

func (db *DB) buildIndexPage(pageNum uint32, pageType byte, cells [][]byte, rightMost uint32) ([]byte, bool) {
	base := pageBase(pageNum)
	builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, base, pageType)
	for _, cell := range cells {
		if !builder.addCell(cell) {
			return nil, false
		}
	}
	return builder.finish(rightMost), true
}

type indexSearchResult struct {
	leafPage        uint32
	leafEntries     []indexLeafEntry
	pos             int
	pred, succ      *indexLeafEntry
	exact           bool
	exactAtInterior bool
	exactLeafIndex  int
}

func (db *DB) searchIndex(root uint32, key []any) (*indexSearchResult, error) {
	res := &indexSearchResult{}
	pageNum := root
	for {
		page, err := db.pageCopy(pageNum)
		if err != nil {
			return nil, err
		}
		base := pageBase(pageNum)
		if len(page) < base+8 {
			return nil, fmt.Errorf("%w: short index page %d", ErrCorrupt, pageNum)
		}
		switch page[base] {
		case pageLeafIndex:
			entries, err := db.indexLeafEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
			if pos < len(entries) {
				cmp := compareIndexKeys(entries[pos].key, key)
				if cmp == 0 {
					res.exact = true
					res.exactLeafIndex = pos
					res.leafEntries = entries
					res.leafPage = pageNum
					res.pos = pos
					res.succ = &entries[pos]
					if pos > 0 {
						res.pred = &entries[pos-1]
					}
					return res, nil
				}
				res.succ = &entries[pos]
			}
			if pos > 0 {
				if res.pred == nil || compareIndexKeys(entries[pos-1].key, res.pred.key) > 0 {
					entry := entries[pos-1]
					res.pred = &entry
				}
			}
			res.leafPage = pageNum
			res.leafEntries = entries
			res.pos = pos
			return res, nil
		case pageInteriorIndex:
			entries, rightMost, err := db.indexInteriorEntries(pageNum, page)
			if err != nil {
				return nil, err
			}
			// Older versions could leave such a page; rebuilding repairs it.
			if len(entries) == 0 {
				return nil, errIncrementalFallback
			}
			pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
			if pos < len(entries) {
				cmp := compareIndexKeys(entries[pos].key, key)
				if cmp == 0 {
					res.exact = true
					res.exactAtInterior = true
					return res, nil
				}
				entry := indexLeafEntry{raw: entries[pos].raw, payload: entries[pos].payload, key: entries[pos].key}
				if res.succ == nil || compareIndexKeys(entry.key, res.succ.key) < 0 {
					res.succ = &entry
				}
				pageNum = entries[pos].child
			} else {
				entry := indexLeafEntry{raw: entries[len(entries)-1].raw, payload: entries[len(entries)-1].payload, key: entries[len(entries)-1].key}
				if res.pred == nil || compareIndexKeys(entry.key, res.pred.key) > 0 {
					res.pred = &entry
				}
				pageNum = rightMost
			}
		default:
			return nil, fmt.Errorf("%w: page %d is not an index page", ErrCorrupt, pageNum)
		}
	}
}

type indexSplitResult struct {
	promotedPayload []byte
	promotedKey     []any
	promotedTail    []byte
	rightPage       uint32
}

func indexCellFromTail(child uint32, tail []byte) []byte {
	out := make([]byte, 4+len(tail))
	put32(out[0:4], child)
	copy(out[4:], tail)
	return out
}

func (db *DB) insertIndexRec(pageNum uint32, isRoot bool, key []any, payload []byte) (*indexSplitResult, error) {
	page, err := db.pageCopy(pageNum)
	if err != nil {
		return nil, err
	}
	base := pageBase(pageNum)
	if len(page) < base+8 {
		return nil, fmt.Errorf("%w: short index page %d", ErrCorrupt, pageNum)
	}
	switch page[base] {
	case pageLeafIndex:
		entries, err := db.indexLeafEntries(pageNum, page)
		if err != nil {
			return nil, err
		}
		pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
		if pos < len(entries) && compareIndexKeys(entries[pos].key, key) == 0 {
			return nil, fmt.Errorf("%w: duplicate index key", ErrConstraint)
		}
		cell, err := db.buildIndexCell(0, payload)
		if err != nil {
			return nil, err
		}
		entries = append(entries, indexLeafEntry{})
		copy(entries[pos+1:], entries[pos:])
		entries[pos] = indexLeafEntry{raw: cell, payload: payload, key: key}
		raws := make([][]byte, len(entries))
		for i := range entries {
			raws[i] = entries[i].raw
		}
		if data, ok := db.buildIndexPage(pageNum, pageLeafIndex, raws, 0); ok {
			if err := db.writePage(pageNum, data); err != nil {
				return nil, err
			}
			return nil, nil
		}
		if len(entries) < 3 {
			return nil, errIncrementalFallback
		}
		m := indexSplitPoint(raws)
		promoted := entries[m]
		left := entries[:m]
		right := entries[m+1:]
		leftRaws := make([][]byte, len(left))
		for i := range left {
			leftRaws[i] = left[i].raw
		}
		rightRaws := make([][]byte, len(right))
		for i := range right {
			rightRaws[i] = right[i].raw
		}
		if isRoot {
			leftPage, err := db.allocatePage()
			if err != nil {
				return nil, err
			}
			rightPage, err := db.allocatePage()
			if err != nil {
				return nil, err
			}
			leftData, ok := db.buildIndexPage(leftPage, pageLeafIndex, leftRaws, 0)
			if !ok {
				return nil, errIncrementalFallback
			}
			rightData, ok := db.buildIndexPage(rightPage, pageLeafIndex, rightRaws, 0)
			if !ok {
				return nil, errIncrementalFallback
			}
			if err := db.writePage(leftPage, leftData); err != nil {
				return nil, err
			}
			if err := db.writePage(rightPage, rightData); err != nil {
				return nil, err
			}
			rootCell := indexCellFromTail(leftPage, promoted.raw)
			rootData, ok := db.buildIndexPage(pageNum, pageInteriorIndex, [][]byte{rootCell}, rightPage)
			if !ok {
				return nil, errIncrementalFallback
			}
			if err := db.writePage(pageNum, rootData); err != nil {
				return nil, err
			}
			return nil, nil
		}
		rightPage, err := db.allocatePage()
		if err != nil {
			return nil, err
		}
		leftData, ok := db.buildIndexPage(pageNum, pageLeafIndex, leftRaws, 0)
		if !ok {
			return nil, errIncrementalFallback
		}
		rightData, ok := db.buildIndexPage(rightPage, pageLeafIndex, rightRaws, 0)
		if !ok {
			return nil, errIncrementalFallback
		}
		if err := db.writePage(pageNum, leftData); err != nil {
			return nil, err
		}
		if err := db.writePage(rightPage, rightData); err != nil {
			return nil, err
		}
		return &indexSplitResult{promotedPayload: promoted.payload, promotedKey: promoted.key, promotedTail: promoted.raw, rightPage: rightPage}, nil

	case pageInteriorIndex:
		entries, rightMost, err := db.indexInteriorEntries(pageNum, page)
		if err != nil {
			return nil, err
		}
		pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
		if pos < len(entries) && compareIndexKeys(entries[pos].key, key) == 0 {
			return nil, fmt.Errorf("%w: duplicate index key", ErrConstraint)
		}
		var child uint32
		descendLeftOf := pos < len(entries)
		if descendLeftOf {
			child = entries[pos].child
		} else {
			child = rightMost
		}
		split, err := db.insertIndexRec(child, false, key, payload)
		if err != nil {
			return nil, err
		}
		if split == nil {
			return nil, nil
		}
		newRaw := indexCellFromTail(child, split.promotedTail)
		if descendLeftOf {
			entries[pos].raw = indexRawWithChild(entries[pos].raw, split.rightPage)
			entries[pos].child = split.rightPage
			newEntry := indexInteriorEntry{raw: newRaw, child: child, payload: split.promotedPayload, key: split.promotedKey}
			entries = append(entries, indexInteriorEntry{})
			copy(entries[pos+1:], entries[pos:])
			entries[pos] = newEntry
		} else {
			newEntry := indexInteriorEntry{raw: newRaw, child: child, payload: split.promotedPayload, key: split.promotedKey}
			entries = append(entries, newEntry)
			rightMost = split.rightPage
		}
		raws := make([][]byte, len(entries))
		for i := range entries {
			raws[i] = entries[i].raw
		}
		if data, ok := db.buildIndexPage(pageNum, pageInteriorIndex, raws, rightMost); ok {
			if err := db.writePage(pageNum, data); err != nil {
				return nil, err
			}
			return nil, nil
		}
		if len(entries) < 3 {
			return nil, errIncrementalFallback
		}
		m := indexSplitPoint(raws)
		promoted := entries[m]
		left := entries[:m]
		leftRightMost := entries[m].child
		right := entries[m+1:]
		rightRightMost := rightMost
		leftRaws := make([][]byte, len(left))
		for i := range left {
			leftRaws[i] = left[i].raw
		}
		rightRaws := make([][]byte, len(right))
		for i := range right {
			rightRaws[i] = right[i].raw
		}
		if isRoot {
			leftPage, err := db.allocatePage()
			if err != nil {
				return nil, err
			}
			rightPage, err := db.allocatePage()
			if err != nil {
				return nil, err
			}
			leftData, ok := db.buildIndexPage(leftPage, pageInteriorIndex, leftRaws, leftRightMost)
			if !ok {
				return nil, errIncrementalFallback
			}
			rightData, ok := db.buildIndexPage(rightPage, pageInteriorIndex, rightRaws, rightRightMost)
			if !ok {
				return nil, errIncrementalFallback
			}
			if err := db.writePage(leftPage, leftData); err != nil {
				return nil, err
			}
			if err := db.writePage(rightPage, rightData); err != nil {
				return nil, err
			}
			rootCell := indexCellFromTail(leftPage, promoted.raw[4:])
			rootData, ok := db.buildIndexPage(pageNum, pageInteriorIndex, [][]byte{rootCell}, rightPage)
			if !ok {
				return nil, errIncrementalFallback
			}
			if err := db.writePage(pageNum, rootData); err != nil {
				return nil, err
			}
			return nil, nil
		}
		rightPage, err := db.allocatePage()
		if err != nil {
			return nil, err
		}
		leftData, ok := db.buildIndexPage(pageNum, pageInteriorIndex, leftRaws, leftRightMost)
		if !ok {
			return nil, errIncrementalFallback
		}
		rightData, ok := db.buildIndexPage(rightPage, pageInteriorIndex, rightRaws, rightRightMost)
		if !ok {
			return nil, errIncrementalFallback
		}
		if err := db.writePage(pageNum, leftData); err != nil {
			return nil, err
		}
		if err := db.writePage(rightPage, rightData); err != nil {
			return nil, err
		}
		return &indexSplitResult{promotedPayload: promoted.payload, promotedKey: promoted.key, promotedTail: promoted.raw[4:], rightPage: rightPage}, nil
	default:
		return nil, fmt.Errorf("%w: page %d is not an index page", ErrCorrupt, pageNum)
	}
}

func (db *DB) deleteIndexRec(pageNum uint32, isRoot bool, key []any) error {
	page, err := db.pageCopy(pageNum)
	if err != nil {
		return err
	}
	base := pageBase(pageNum)
	if len(page) < base+8 {
		return fmt.Errorf("%w: short index page %d", ErrCorrupt, pageNum)
	}
	switch page[base] {
	case pageLeafIndex:
		entries, err := db.indexLeafEntries(pageNum, page)
		if err != nil {
			return err
		}
		pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
		if pos >= len(entries) || compareIndexKeys(entries[pos].key, key) != 0 {
			return errIncrementalFallback
		}
		if len(entries) == 1 && !isRoot {
			return errIncrementalFallback
		}
		remaining := append(entries[:pos], entries[pos+1:]...)
		raws := make([][]byte, len(remaining))
		for i := range remaining {
			raws[i] = remaining[i].raw
		}
		data, ok := db.buildIndexPage(pageNum, pageLeafIndex, raws, 0)
		if !ok {
			return errIncrementalFallback
		}
		return db.writePage(pageNum, data)
	case pageInteriorIndex:
		entries, rightMost, err := db.indexInteriorEntries(pageNum, page)
		if err != nil {
			return err
		}
		pos := sort.Search(len(entries), func(i int) bool { return compareIndexKeys(entries[i].key, key) >= 0 })
		if pos < len(entries) && compareIndexKeys(entries[pos].key, key) == 0 {
			return errIncrementalFallback
		}
		var child uint32
		if pos < len(entries) {
			child = entries[pos].child
		} else {
			child = rightMost
		}
		return db.deleteIndexRec(child, false, key)
	default:
		return fmt.Errorf("%w: page %d is not an index page", ErrCorrupt, pageNum)
	}
}

// ---- Fast-path preflight and row/index entry helpers ----

func (db *DB) indexRowEntry(info indexInfo, columns []Column, rowid int64, values []any) ([]any, []byte, []byte, error) {
	positions := make([]int, len(info.Columns))
	for i, name := range info.Columns {
		positions[i] = findColumn(columns, name)
		if positions[i] < 0 {
			return nil, nil, nil, fmt.Errorf("%w: %s has no column %s", ErrNoSuchTable, info.Table, name)
		}
	}
	key := make([]any, 0, len(positions)+1)
	for _, position := range positions {
		var value any
		if position < len(values) {
			value = values[position]
		}
		key = append(key, value)
	}
	key = append(key, rowid)
	payload, err := db.encodeRecord(key)
	if err != nil {
		return nil, nil, nil, err
	}
	if db.indexLocalPayloadSize(len(payload)) < len(payload) {
		return nil, nil, nil, errIncrementalFallback
	}
	cell, err := db.buildIndexCell(0, payload)
	if err != nil {
		return nil, nil, nil, err
	}
	return key, payload, cell, nil
}

func indexKeyRowID(key []any) (int64, bool) {
	if len(key) == 0 {
		return 0, false
	}
	value := key[len(key)-1]
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		return int64(typed), true
	}
	return 0, false
}

func indexKeysSamePrefix(a, b []any, columns int) bool {
	if len(a) < columns || len(b) < columns {
		return false
	}
	return compareIndexKeys(a[:columns], b[:columns]) == 0
}

func (db *DB) checkUniqueIndexKey(info indexInfo, key []any, currentRowid int64) error {
	res, err := db.searchIndex(info.Root, key)
	if err != nil {
		return err
	}
	columns := len(key) - 1
	check := func(entry *indexLeafEntry) error {
		if entry == nil || !indexKeysSamePrefix(entry.key, key, columns) {
			return nil
		}
		rowid, _ := indexKeyRowID(entry.key)
		if currentRowid != 0 && rowid == currentRowid {
			return nil
		}
		return fmt.Errorf("%w: duplicate key for unique index %s", ErrConstraint, info.Name)
	}
	if res.exact {
		if res.exactAtInterior {
			// The exact entry may belong to the row being updated; fall back
			// to the full path when uniqueness cannot be cheaply confirmed.
			return errIncrementalFallback
		}
		entry := res.leafEntries[res.exactLeafIndex]
		if err := check(&entry); err != nil {
			return err
		}
	} else {
		if err := check(res.pred); err != nil {
			return err
		}
		if err := check(res.succ); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) preflightIndexInsert(info indexInfo, key []any, leafRaw []byte, currentRowid int64) error {
	if info.Unique && !keyHasNull(key, len(info.Columns)) {
		if err := db.checkUniqueIndexKey(info, key, currentRowid); err != nil {
			return err
		}
	}
	res, err := db.searchIndex(info.Root, key)
	if err != nil {
		return err
	}
	if res.exact {
		return fmt.Errorf("%w: duplicate index key", ErrConstraint)
	}
	path := make([][]byte, 0, len(res.leafEntries)+1)
	for i := 0; i < len(res.leafEntries); i++ {
		if i == res.pos {
			path = append(path, leafRaw)
		}
		path = append(path, res.leafEntries[i].raw)
	}
	if res.pos == len(res.leafEntries) {
		path = append(path, leafRaw)
	}
	if _, ok := db.buildIndexPage(res.leafPage, pageLeafIndex, path, 0); ok {
		return nil
	}
	if len(path) < 3 {
		return errIncrementalFallback
	}
	return nil
}

func (db *DB) preflightIndexDelete(info indexInfo, key []any) error {
	res, err := db.searchIndex(info.Root, key)
	if err != nil {
		return err
	}
	if res.exactAtInterior || !res.exact {
		return errIncrementalFallback
	}
	if res.exactLeafIndex < 0 || res.exactLeafIndex >= len(res.leafEntries) {
		return errIncrementalFallback
	}
	entry := res.leafEntries[res.exactLeafIndex]
	if db.indexLocalPayloadSize(len(entry.payload)) < len(entry.payload) {
		return errIncrementalFallback
	}
	if len(res.leafEntries) == 1 && res.leafPage != info.Root {
		return errIncrementalFallback
	}
	return nil
}

func (db *DB) insertIndexEntryIncremental(info indexInfo, key []any, payload []byte) error {
	_, err := db.insertIndexRec(info.Root, true, key, payload)
	return err
}

func (db *DB) deleteIndexEntryIncremental(info indexInfo, key []any) error {
	return db.deleteIndexRec(info.Root, true, key)
}

func indexKeyEqual(a, b []any) bool {
	return compareIndexKeys(a, b) == 0
}

type preparedIndexInsert struct {
	info    indexInfo
	key     []any
	payload []byte
}

type preparedInsertRow struct {
	rowid   int64
	cell    []byte
	indexes []preparedIndexInsert
}

// keyHasNull reports whether one of the indexed values is NULL, which never
// collides in a unique index.
func keyHasNull(key []any, columns int) bool {
	return slices.Contains(key[:min(columns, len(key))], nil)
}

func indexUniqueSignature(key []any, columns int) string {
	var builder strings.Builder
	for i := 0; i < columns && i < len(key); i++ {
		value := key[i]
		if number, ok := normalizeNumber(value); ok {
			value = number
		}
		builder.WriteString(fmt.Sprintf("%T:%v|", value, value))
	}
	return builder.String()
}

func (db *DB) tryIncrementalInsert(table string, columns []Column, ipk int, columnNames []string, tuples [][]any) (int64, bool, error) {
	if hasGenerated(columns) {
		return 0, false, nil
	}
	if len(tuples) == 0 || len(tuples) > 8 || db.withoutRowID(table) || db.isFTS5Table(table) {
		return 0, false, nil
	}
	if len(db.tableForeignKeys(table)) > 0 {
		return 0, false, nil
	}
	for _, column := range columns {
		if column.References != nil {
			return 0, false, nil
		}
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, false, err
	}
	maxRowid, err := db.tableMaxRowid(root)
	if err != nil {
		return 0, false, err
	}
	indexByName := make(map[string]int, len(columns))
	for i, column := range columns {
		indexByName[strings.ToLower(column.Name)] = i
	}
	indexes, err := db.indexesFor(table)
	if err != nil {
		return 0, false, err
	}
	batchUnique := make([]map[string]struct{}, len(indexes))
	for i, info := range indexes {
		if info.Unique {
			batchUnique[i] = make(map[string]struct{})
		}
	}
	pending := make([]preparedInsertRow, 0, len(tuples))
	for _, tuple := range tuples {
		values := make([]any, len(columns))
		provided := make([]bool, len(columns))
		if len(columnNames) == 0 {
			if len(tuple) != len(columns) {
				return 0, false, nil
			}
			copy(values, tuple)
			for i := range provided {
				provided[i] = true
			}
		} else {
			if len(tuple) != len(columnNames) {
				return 0, false, nil
			}
			for i, name := range columnNames {
				index, ok := indexByName[strings.ToLower(name)]
				if !ok {
					return 0, false, nil
				}
				values[index] = tuple[i]
				provided[index] = true
			}
		}
		for i, column := range columns {
			if provided[i] || column.DefaultSQL == "" {
				continue
			}
			if value, ok := defaultValueFromSQL(column.DefaultSQL); ok {
				values[i] = value
			}
		}
		var rowid int64
		if ipk >= 0 {
			if explicit, ok := indexID(values[ipk]); ok {
				rowid = explicit
			} else {
				rowid = maxRowid + 1
			}
			values[ipk] = nil
		} else {
			rowid = maxRowid + 1
		}
		if rowid <= maxRowid || rowid <= 0 {
			return 0, false, nil
		}
		maxRowid = rowid
		effectiveCheck := effectiveValues(values, ipk, rowid)
		if err := db.validateRowConstraints(table, columns, effectiveCheck); err != nil {
			return 0, true, err
		}
		payload, err := db.encodeRecord(values)
		if err != nil {
			return 0, false, err
		}
		if db.localPayloadSize(len(payload)) < len(payload) {
			return 0, false, nil
		}
		cell, err := db.buildLeafCell(rowid, payload)
		if err != nil {
			return 0, false, err
		}
		effective := effectiveValues(values, ipk, rowid)
		row := preparedInsertRow{rowid: rowid, cell: cell, indexes: make([]preparedIndexInsert, 0, len(indexes))}
		for indexPosition, info := range indexes {
			if covered, err := info.covers(columns, effective); err != nil {
				return 0, true, err
			} else if !covered {
				continue
			}
			key, indexPayload, _, err := db.indexRowEntry(info, columns, rowid, effective)
			if err != nil {
				if errors.Is(err, errIncrementalFallback) {
					return 0, false, nil
				}
				return 0, false, err
			}
			leafCell, err := db.buildIndexCell(0, indexPayload)
			if err != nil {
				return 0, false, err
			}
			if info.Unique && !keyHasNull(key, len(info.Columns)) {
				signature := indexUniqueSignature(key, len(info.Columns))
				if _, duplicate := batchUnique[indexPosition][signature]; duplicate {
					return 0, false, fmt.Errorf("%w: duplicate key for unique index %s", ErrConstraint, info.Name)
				}
				batchUnique[indexPosition][signature] = struct{}{}
			}
			if err := db.preflightIndexInsert(info, key, leafCell, 0); err != nil {
				if errors.Is(err, errIncrementalFallback) {
					return 0, false, nil
				}
				return 0, false, err
			}
			row.indexes = append(row.indexes, preparedIndexInsert{info: info, key: key, payload: indexPayload})
		}
		pending = append(pending, row)
	}
	// Validate all constraints before mutating any pages, then apply each
	// preflighted row sequentially.
	for _, row := range pending {
		if err := db.appendTableRowIncremental(table, row.rowid, row.cell); err != nil {
			if errors.Is(err, errIncrementalFallback) {
				return 0, false, nil
			}
			return 0, true, err
		}
		for _, item := range row.indexes {
			if err := db.insertIndexEntryIncremental(item.info, item.key, item.payload); err != nil {
				return 0, true, err
			}
		}
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, true, err
	}
	return pending[len(pending)-1].rowid, true, nil
}

func (db *DB) tableHasIncomingReferences(table string) (bool, error) {
	for _, entry := range db.Tables() {
		for _, key := range db.tableForeignKeys(entry.Name) {
			if strings.EqualFold(key.Table, table) {
				return true, nil
			}
		}
	}
	for _, entry := range db.Tables() {
		if strings.EqualFold(entry.Name, table) {
			continue
		}
		columns, err := db.Columns(entry.Name)
		if err != nil {
			return false, err
		}
		for _, column := range columns {
			if column.References != nil && strings.EqualFold(column.References.Table, table) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (db *DB) preflightTableUpdate(root uint32, rowid int64, newCell []byte) error {
	loc, err := db.locateTableRow(root, rowid)
	if err != nil {
		return err
	}
	old := loc.entries[loc.entryIndex]
	if old.hasOverflow {
		return errIncrementalFallback
	}
	entries := append([]tableLeafEntry(nil), loc.entries...)
	entries[loc.entryIndex] = tableLeafEntry{raw: newCell, rowid: rowid}
	raws := make([][]byte, len(entries))
	for i := range entries {
		raws[i] = entries[i].raw
	}
	if _, ok := db.buildTableCellPage(loc.pageNum, pageLeafTable, raws, 0); !ok {
		return errIncrementalFallback
	}
	return nil
}

func (db *DB) preflightTableDelete(root uint32, rowid int64) error {
	loc, err := db.locateTableRow(root, rowid)
	if err != nil {
		return err
	}
	old := loc.entries[loc.entryIndex]
	if old.hasOverflow {
		return errIncrementalFallback
	}
	if len(loc.entries) == 1 && loc.pageNum != root {
		return errIncrementalFallback
	}
	return nil
}

func (db *DB) incrementalTableReady(table string, columns []Column) (bool, error) {
	if db.withoutRowID(table) || db.isFTS5Table(table) || len(db.tableForeignKeys(table)) > 0 {
		return false, nil
	}
	for _, column := range columns {
		if column.References != nil {
			return false, nil
		}
	}
	incoming, err := db.tableHasIncomingReferences(table)
	if err != nil {
		return false, err
	}
	return !incoming, nil
}

type matchedUpdateRow struct {
	rowid     int64
	effective []any
	raw       []any
}

func (db *DB) lookupTableRowByID(root uint32, rowid int64) (*tableLeafLocation, bool, error) {
	var path []tablePathStep
	pageNum := root
	for {
		page, err := db.pageCopy(pageNum)
		if err != nil {
			return nil, false, err
		}
		base := pageBase(pageNum)
		if len(page) < base+8 {
			return nil, false, fmt.Errorf("%w: short table page %d", ErrCorrupt, pageNum)
		}
		switch page[base] {
		case pageLeafTable:
			entries, err := db.tableLeafEntries(pageNum, page)
			if err != nil {
				return nil, false, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].rowid >= rowid })
			if idx >= len(entries) || entries[idx].rowid != rowid {
				return nil, false, nil
			}
			return &tableLeafLocation{path: path, pageNum: pageNum, entries: entries, entryIndex: idx, maxRowid: entries[len(entries)-1].rowid}, true, nil
		case pageInteriorTable:
			entries, _, err := db.tableInteriorEntries(pageNum, page)
			if err != nil {
				return nil, false, err
			}
			idx := sort.Search(len(entries), func(i int) bool { return entries[i].maxRowid >= rowid })
			var child uint32
			if idx < len(entries) {
				child = entries[idx].child
			} else {
				child = be32(page[base+8 : base+12])
			}
			path = append(path, tablePathStep{page: pageNum, childIndex: idx, cells: len(entries)})
			pageNum = child
		default:
			return nil, false, fmt.Errorf("%w: page %d is not a table page", ErrCorrupt, pageNum)
		}
	}
}

func (db *DB) tableLeafEntryValues(entry tableLeafEntry) ([]any, error) {
	if entry.hasOverflow {
		return nil, errIncrementalFallback
	}
	payloadLength, n := readVarint(entry.raw)
	if n == 0 {
		return nil, fmt.Errorf("%w: truncated leaf payload length", ErrCorrupt)
	}
	_, m := readVarint(entry.raw[n:])
	if m == 0 {
		return nil, fmt.Errorf("%w: truncated leaf rowid", ErrCorrupt)
	}
	start := n + m
	end := start + int(payloadLength)
	if end > len(entry.raw) {
		return nil, fmt.Errorf("%w: leaf payload overflows cell", ErrCorrupt)
	}
	return db.decodeRecord(entry.raw[start:end])
}

func (db *DB) loadRowValuesByID(table string, columns []Column, ipk int, rowid int64) ([]any, []any, bool, error) {
	root, err := db.tableRoot(table)
	if err != nil {
		return nil, nil, false, err
	}
	loc, found, err := db.lookupTableRowByID(root, rowid)
	if err != nil || !found {
		return nil, nil, found, err
	}
	raw, err := db.tableLeafEntryValues(loc.entries[loc.entryIndex])
	if err != nil {
		return nil, nil, false, err
	}
	effective := effectiveValues(raw, ipk, rowid)
	return raw, effective, true, nil
}

func (db *DB) applyIncrementalUpdate(table string, columns []Column, row matchedUpdateRow, sets []assignment, args []any) (int64, bool, error) {
	ipk := findIntPrimaryKey(columns)
	rowMap := make(map[string]any, len(columns))
	for i, column := range columns {
		if i < len(row.effective) {
			rowMap[strings.ToLower(column.Name)] = row.effective[i]
		}
	}
	newRaw := append([]any(nil), row.raw...)
	for _, set := range sets {
		value := set.value
		if set.expr != nil {
			evaluated, err := evalSQLExpr(set.expr, rowMap, args)
			if err != nil {
				return 0, false, err
			}
			value = evaluated
		}
		if set.column < len(newRaw) {
			newRaw[set.column] = value
		}
	}
	payload, err := db.encodeRecord(newRaw)
	if err != nil {
		return 0, false, err
	}
	if db.localPayloadSize(len(payload)) < len(payload) {
		return 0, false, nil
	}
	cell, err := db.buildLeafCell(row.rowid, payload)
	if err != nil {
		return 0, false, err
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, false, err
	}
	if err := db.preflightTableUpdate(root, row.rowid, cell); err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, false, err
	}
	newEffective := effectiveValues(newRaw, ipk, row.rowid)
	if err := db.validateRowConstraints(table, columns, newEffective); err != nil {
		return 0, false, err
	}
	indexes, err := db.indexesFor(table)
	if err != nil {
		return 0, false, err
	}
	type indexChange struct {
		info       indexInfo
		oldKey     []any
		newKey     []any
		newPayload []byte
	}
	var changes []indexChange
	for _, info := range indexes {
		wasCovered, err := info.covers(columns, row.effective)
		if err != nil {
			return 0, true, err
		}
		isCovered, err := info.covers(columns, newEffective)
		if err != nil {
			return 0, true, err
		}
		if !wasCovered && !isCovered {
			continue
		}
		oldKey, _, _, err := db.indexRowEntry(info, columns, row.rowid, row.effective)
		if err != nil {
			if errors.Is(err, errIncrementalFallback) {
				return 0, false, nil
			}
			return 0, false, err
		}
		newKey, newPayload, newCellRaw, err := db.indexRowEntry(info, columns, row.rowid, newEffective)
		if err != nil {
			if errors.Is(err, errIncrementalFallback) {
				return 0, false, nil
			}
			return 0, false, err
		}
		if wasCovered && isCovered && indexKeyEqual(oldKey, newKey) {
			continue
		}
		if wasCovered {
			if err := db.preflightIndexDelete(info, oldKey); err != nil {
				if errors.Is(err, errIncrementalFallback) {
					return 0, false, nil
				}
				return 0, false, err
			}
		} else {
			oldKey = nil
		}
		if isCovered {
			if err := db.preflightIndexInsert(info, newKey, newCellRaw, row.rowid); err != nil {
				if errors.Is(err, errIncrementalFallback) {
					return 0, false, nil
				}
				return 0, false, err
			}
		} else {
			newKey = nil
		}
		changes = append(changes, indexChange{info: info, oldKey: oldKey, newKey: newKey, newPayload: newPayload})
	}
	if err := db.tableUpdateRawIncremental(root, row.rowid, cell); err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, true, err
	}
	for _, change := range changes {
		if change.oldKey != nil {
			if err := db.deleteIndexEntryIncremental(change.info, change.oldKey); err != nil {
				return 0, true, err
			}
		}
		if change.newKey != nil {
			if err := db.insertIndexEntryIncremental(change.info, change.newKey, change.newPayload); err != nil {
				return 0, true, err
			}
		}
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, true, err
	}
	return 1, true, nil
}

func (db *DB) tryIncrementalUpdate(table string, columns []Column, sets []assignment, where func(int64, []any) (bool, error), args []any) (int64, bool, error) {
	if hasGenerated(columns) {
		return 0, false, nil
	}
	ready, err := db.incrementalTableReady(table, columns)
	if !ready || err != nil {
		return 0, false, err
	}
	ipk := findIntPrimaryKey(columns)
	for _, set := range sets {
		if set.column == ipk || set.column < 0 || set.column >= len(columns) {
			return 0, false, nil
		}
	}
	stop := errors.New("stop scan")
	var matched []matchedUpdateRow
	scanErr := db.ScanTable(table, func(rowid int64, values []any) error {
		effective := append([]any(nil), values...)
		ok, err := where(rowid, effective)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if len(matched) > 0 {
			return stop
		}
		raw := append([]any(nil), values...)
		if ipk >= 0 && ipk < len(raw) {
			raw[ipk] = nil
		}
		matched = append(matched, matchedUpdateRow{rowid: rowid, effective: effective, raw: raw})
		return nil
	})
	if scanErr != nil && !errors.Is(scanErr, stop) {
		return 0, false, scanErr
	}
	if errors.Is(scanErr, stop) {
		return 0, false, nil
	}
	if len(matched) == 0 {
		return 0, true, nil
	}
	return db.applyIncrementalUpdate(table, columns, matched[0], sets, args)
}

func (db *DB) tryIncrementalUpdateByRowid(table string, columns []Column, rowid int64, sets []assignment, args []any) (int64, bool, error) {
	if hasGenerated(columns) {
		return 0, false, nil
	}
	if err := db.ensureUniqueIndexes(table); err != nil {
		return 0, false, err
	}
	ready, err := db.incrementalTableReady(table, columns)
	if !ready || err != nil {
		return 0, false, err
	}
	ipk := findIntPrimaryKey(columns)
	for _, set := range sets {
		if set.column == ipk || set.column < 0 || set.column >= len(columns) {
			return 0, false, nil
		}
	}
	raw, effective, found, err := db.loadRowValuesByID(table, columns, ipk, rowid)
	if err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if !found {
		return 0, true, nil
	}
	return db.applyIncrementalUpdate(table, columns, matchedUpdateRow{rowid: rowid, effective: effective, raw: raw}, sets, args)
}

func (db *DB) applyIncrementalDelete(table string, columns []Column, rowid int64, effective []any) (int64, bool, error) {
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, false, err
	}
	if err := db.preflightTableDelete(root, rowid); err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, false, err
	}
	indexes, err := db.indexesFor(table)
	if err != nil {
		return 0, false, err
	}
	oldKeys := make([][]any, 0, len(indexes))
	actualIndexes := make([]indexInfo, 0, len(indexes))
	for _, info := range indexes {
		if covered, err := info.covers(columns, effective); err != nil {
			return 0, true, err
		} else if !covered {
			continue
		}
		key, _, _, err := db.indexRowEntry(info, columns, rowid, effective)
		if err != nil {
			if errors.Is(err, errIncrementalFallback) {
				return 0, false, nil
			}
			return 0, false, err
		}
		if err := db.preflightIndexDelete(info, key); err != nil {
			if errors.Is(err, errIncrementalFallback) {
				return 0, false, nil
			}
			return 0, false, err
		}
		oldKeys = append(oldKeys, key)
		actualIndexes = append(actualIndexes, info)
	}
	if err := db.tableDeleteRowIncremental(root, rowid); err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, true, err
	}
	for i, info := range actualIndexes {
		if err := db.deleteIndexEntryIncremental(info, oldKeys[i]); err != nil {
			return 0, true, err
		}
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, true, err
	}
	return 1, true, nil
}

func (db *DB) tryIncrementalDelete(table string, columns []Column, where func(int64, []any) (bool, error)) (int64, bool, error) {
	ready, err := db.incrementalTableReady(table, columns)
	if !ready || err != nil {
		return 0, false, err
	}
	stop := errors.New("stop scan")
	var matchedRowid int64
	var matchedEffective []any
	count := 0
	scanErr := db.ScanTable(table, func(rowid int64, values []any) error {
		effective := append([]any(nil), values...)
		ok, err := where(rowid, effective)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		count++
		if count > 1 {
			return stop
		}
		matchedRowid = rowid
		matchedEffective = effective
		return nil
	})
	if scanErr != nil && !errors.Is(scanErr, stop) {
		return 0, false, scanErr
	}
	if errors.Is(scanErr, stop) {
		return 0, false, nil
	}
	if count == 0 {
		return 0, true, nil
	}
	return db.applyIncrementalDelete(table, columns, matchedRowid, matchedEffective)
}

func (db *DB) tryIncrementalDeleteByRowid(table string, columns []Column, rowid int64) (int64, bool, error) {
	if err := db.ensureUniqueIndexes(table); err != nil {
		return 0, false, err
	}
	ready, err := db.incrementalTableReady(table, columns)
	if !ready || err != nil {
		return 0, false, err
	}
	ipk := findIntPrimaryKey(columns)
	_, effective, found, err := db.loadRowValuesByID(table, columns, ipk, rowid)
	if err != nil {
		if errors.Is(err, errIncrementalFallback) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if !found {
		return 0, true, nil
	}
	return db.applyIncrementalDelete(table, columns, rowid, effective)
}
