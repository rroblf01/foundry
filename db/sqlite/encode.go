package sqlite

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"time"
)

// appendVarint encodes a SQLite variable-length integer.
func appendVarint(value uint64) []byte {
	if value <= 0x7f {
		return []byte{byte(value)}
	}
	var buffer [9]byte
	if value&(uint64(0xff000000)<<32) != 0 {
		buffer[8] = byte(value)
		value >>= 8
		for i := 7; i >= 0; i-- {
			buffer[i] = byte(value&0x7f) | 0x80
			value >>= 7
		}
		return buffer[:]
	}
	n := 0
	for value > 0 {
		buffer[n] = byte(value & 0x7f)
		value >>= 7
		n++
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = buffer[n-1-i] | 0x80
	}
	out[n-1] &= 0x7f
	return out
}

// encodeRecord serialises values into a SQLite record payload.
func encodeRecord(values []any) ([]byte, error) {
	return encodeRecordWithEncoding(values, 1)
}

func encodeRecordWithEncoding(values []any, encoding uint32) ([]byte, error) {
	var typeBytes []byte
	body := make([]byte, 0, 64)
	for i, value := range values {
		serial, encoded, err := encodeSerialValue(value, encoding)
		if err != nil {
			return nil, fmt.Errorf("column %d: %w", i, err)
		}
		typeBytes = append(typeBytes, appendVarint(serial)...)
		body = append(body, encoded...)
	}
	length := 1 + len(typeBytes)
	for {
		prefix := len(appendVarint(uint64(length)))
		if prefix+len(typeBytes) == length {
			break
		}
		length = prefix + len(typeBytes)
	}
	out := make([]byte, 0, length+len(body))
	out = append(out, appendVarint(uint64(length))...)
	out = append(out, typeBytes...)
	out = append(out, body...)
	return out, nil
}

func encodeSerialValue(value any, encoding uint32) (uint64, []byte, error) {
	switch typed := value.(type) {
	case nil:
		return 0, nil, nil
	case bool:
		if typed {
			return 9, nil, nil
		}
		return 8, nil, nil
	case int:
		return encodeInt(int64(typed))
	case int8:
		return encodeInt(int64(typed))
	case int16:
		return encodeInt(int64(typed))
	case int32:
		return encodeInt(int64(typed))
	case int64:
		return encodeInt(typed)
	case uint:
		return encodeInt(int64(typed))
	case uint8:
		return encodeInt(int64(typed))
	case uint16:
		return encodeInt(int64(typed))
	case uint32:
		return encodeInt(int64(typed))
	case uint64:
		if typed > math.MaxInt64 {
			return 0, nil, fmt.Errorf("integer %d overflows int64", typed)
		}
		return encodeInt(int64(typed))
	case float32:
		body := make([]byte, 8)
		binary.BigEndian.PutUint64(body, math.Float64bits(float64(typed)))
		return 7, body, nil
	case float64:
		body := make([]byte, 8)
		binary.BigEndian.PutUint64(body, math.Float64bits(typed))
		return 7, body, nil
	case string:
		data := encodeText(typed, encoding)
		return 13 + uint64(2*len(data)), data, nil
	case []byte:
		return 12 + uint64(2*len(typed)), typed, nil
	case time.Time:
		text := typed.Format("2006-01-02 15:04:05.999999999Z07:00")
		data := encodeText(text, encoding)
		return 13 + uint64(2*len(data)), data, nil
	default:
		if encoder, ok := value.(interface{ SpatiaLiteBlob() ([]byte, error) }); ok {
			blob, err := encoder.SpatiaLiteBlob()
			if err != nil {
				return 0, nil, err
			}
			return encodeSerialValue(blob, encoding)
		}
		return 0, nil, fmt.Errorf("cannot store %T in SQLite", value)
	}
}

func encodeInt(value int64) (uint64, []byte, error) {
	switch {
	case value == 0:
		return 8, nil, nil
	case value == 1:
		return 9, nil, nil
	}
	var size int
	switch {
	case value >= math.MinInt8 && value <= math.MaxInt8:
		size = 1
	case value >= math.MinInt16 && value <= math.MaxInt16:
		size = 2
	case value >= -8388608 && value <= 8388607:
		size = 3
	case value >= math.MinInt32 && value <= math.MaxInt32:
		size = 4
	case value >= -140737488355328 && value <= 140737488355327:
		size = 6
	default:
		size = 8
	}
	// Serial types 1 to 4 match the size; 5 holds six bytes and 6 eight.
	serial := uint64(size)
	switch size {
	case 6:
		serial = 5
	case 8:
		serial = 6
	}
	body := make([]byte, size)
	for i := size - 1; i >= 0; i-- {
		body[i] = byte(value)
		value >>= 8
	}
	return serial, body, nil
}

// pageBuilder packs cells into a B-tree page.
type pageBuilder struct {
	pageSize   int
	base       int
	headerSize int
	extra      int
	pageType   byte
	data       []byte
	content    int
	offsets    []int
}

func newPageBuilder(pageSize, reserved, base int, pageType byte) *pageBuilder {
	headerSize := 8
	if pageType == pageInteriorTable || pageType == pageInteriorIndex {
		// Interior table pages have the 4-byte right-most child pointer after
		// the common 8-byte header; interior index pages have the same 12-byte
		// header. Cell pointer arrays start after it, not at the 8-byte header.
		headerSize = 12
	}
	return &pageBuilder{
		pageSize:   pageSize,
		base:       base,
		headerSize: headerSize,
		pageType:   pageType,
		data:       make([]byte, pageSize),
		content:    pageSize - reserved,
	}
}

func (b *pageBuilder) fits(cellSize int) bool {
	pointerEnd := b.base + b.headerSize + 2*(len(b.offsets)+1)
	return b.content-cellSize >= pointerEnd+b.extra
}

func (b *pageBuilder) reserve(size int) bool {
	if !b.fits(size) {
		return false
	}
	b.content -= size
	b.offsets = append(b.offsets, b.content)
	return true
}

func (b *pageBuilder) addCell(cell []byte) bool {
	if !b.fits(len(cell)) {
		return false
	}
	b.content -= len(cell)
	copy(b.data[b.content:], cell)
	b.offsets = append(b.offsets, b.content)
	return true
}

func (b *pageBuilder) finish(rightMost uint32) []byte {
	b.data[b.base] = b.pageType
	put16(b.data[b.base+1:], 0)
	put16(b.data[b.base+3:], uint16(len(b.offsets)))
	contentStart := b.content
	if contentStart >= 65536 {
		contentStart = 0
	}
	put16(b.data[b.base+5:], uint16(contentStart))
	b.data[b.base+7] = 0
	for i, offset := range b.offsets {
		put16(b.data[b.base+b.headerSize+2*i:], uint16(offset))
	}
	if b.pageType == pageInteriorTable || b.pageType == pageInteriorIndex {
		put32(b.data[b.base+8:], rightMost)
	}
	return b.data
}

func (db *DB) localPayloadSize(payloadLength int) int {
	usable := db.p.usableSize()
	maxLocal := usable - 35
	if payloadLength <= maxLocal {
		return payloadLength
	}
	minLocal := ((usable - 12) * 32 / 255) - 23
	k := minLocal + (payloadLength-minLocal)%(usable-4)
	if k <= maxLocal {
		return k
	}
	return minLocal
}

func (db *DB) leafCellSize(payloadLength int, rowid int64) int {
	local := db.localPayloadSize(payloadLength)
	size := len(appendVarint(uint64(payloadLength))) +
		len(appendVarint(uint64(rowid))) + local
	if local < payloadLength {
		size += 4
	}
	return size
}

func (db *DB) buildLeafCell(rowid int64, payload []byte) ([]byte, error) {
	local := db.localPayloadSize(len(payload))
	cell := make([]byte, 0, len(payload)+16)
	cell = append(cell, appendVarint(uint64(len(payload)))...)
	cell = append(cell, appendVarint(uint64(rowid))...)
	cell = append(cell, payload[:local]...)
	if local == len(payload) {
		return cell, nil
	}
	remaining := payload[local:]
	chunk := db.p.usableSize() - 4
	count := (len(remaining) + chunk - 1) / chunk
	pages := make([]uint32, 0, count)
	for i := 0; i < count; i++ {
		page, err := db.allocatePage()
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	for i, pageNumber := range pages {
		page := make([]byte, db.p.h.PageSize)
		if i+1 < len(pages) {
			put32(page[0:4], pages[i+1])
		}
		start := i * chunk
		end := start + chunk
		if end > len(remaining) {
			end = len(remaining)
		}
		copy(page[4:], remaining[start:end])
		if err := db.writePage(pageNumber, page); err != nil {
			return nil, err
		}
	}
	var first [4]byte
	binary.BigEndian.PutUint32(first[:], pages[0])
	cell = append(cell, first[:]...)
	return cell, nil
}

func interiorCell(child uint32, maxRowid int64) []byte {
	cell := make([]byte, 4)
	binary.BigEndian.PutUint32(cell, child)
	return append(cell, appendVarint(uint64(maxRowid))...)
}

type tableRow struct {
	rowid  int64
	values []any
}

type treeNode struct {
	page     uint32
	maxRowid int64
	start    int
	end      int
	children []treeNode
}

// rebuildTable rewrites a table B-tree from the full row set. Rebuilding is
// slower than incremental balancing but much easier to verify, and it is what
// the migration engine needs for table rewrites anyway.
func (db *DB) rebuildTable(root uint32, rows []tableRow) error {
	sort.Slice(rows, func(i, j int) bool { return rows[i].rowid < rows[j].rowid })
	oldPages, err := db.collectTablePages(root)
	if err != nil {
		return err
	}
	const base = 0

	var level []treeNode
	if len(rows) == 0 {
		page, err := db.allocatePage()
		if err != nil {
			return err
		}
		builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, base, pageLeafTable)
		if err := db.writePage(page, builder.finish(0)); err != nil {
			return err
		}
		level = []treeNode{{page: page}}
	} else {
		for i := 0; i < len(rows); {
			page, err := db.allocatePage()
			if err != nil {
				return err
			}
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, base, pageLeafTable)
			if root == 1 {
				// Reserve room for the 100-byte database header so this page
				// can become the schema root later.
				builder.extra = headerSize
			}
			start := i
			for i < len(rows) {
				payload, err := db.encodeRecord(rows[i].values)
				if err != nil {
					return err
				}
				if !builder.fits(db.leafCellSize(len(payload), rows[i].rowid)) {
					break
				}
				cell, err := db.buildLeafCell(rows[i].rowid, payload)
				if err != nil {
					return err
				}
				if !builder.addCell(cell) {
					return fmt.Errorf("sqlite: could not fit a leaf cell")
				}
				i++
			}
			if i == start {
				return fmt.Errorf("sqlite: row %d is too large for a page", rows[i].rowid)
			}
			if err := db.writePage(page, builder.finish(0)); err != nil {
				return err
			}
			level = append(level, treeNode{page: page, maxRowid: rows[i-1].rowid, start: start, end: i})
		}
	}

	for len(level) > 1 {
		var next []treeNode
		for i := 0; i < len(level); {
			page, err := db.allocatePage()
			if err != nil {
				return err
			}
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, base, pageInteriorTable)
			if root == 1 {
				builder.extra = headerSize
			}
			rightMost := level[i]
			j := i + 1
			for j < len(level) {
				cell := interiorCell(rightMost.page, rightMost.maxRowid)
				if !builder.fits(len(cell)) {
					break
				}
				builder.addCell(cell)
				rightMost = level[j]
				j++
			}
			if err := db.writePage(page, builder.finish(rightMost.page)); err != nil {
				return err
			}
			next = append(next, treeNode{
				page: page, maxRowid: rightMost.maxRowid,
				children: append([]treeNode(nil), level[i:j]...),
			})
			i = j
		}
		level = next
	}

	final := level[0]
	if root == 1 {
		// The database header occupies the first 100 bytes of page 1, but
		// child pages keep the standard layout. Rebuild the final schema
		// page with the root offset before installing it.
		var data []byte
		if final.children == nil {
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, headerSize, pageLeafTable)
			for index := final.start; index < final.end; index++ {
				payload, err := db.encodeRecord(rows[index].values)
				if err != nil {
					return err
				}
				cell, err := db.buildLeafCell(rows[index].rowid, payload)
				if err != nil {
					return err
				}
				if !builder.addCell(cell) {
					return fmt.Errorf("sqlite: could not fit a schema leaf cell")
				}
			}
			data = builder.finish(0)
		} else {
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, headerSize, pageInteriorTable)
			for index := 0; index < len(final.children)-1; index++ {
				child := final.children[index]
				cell := interiorCell(child.page, child.maxRowid)
				if !builder.addCell(cell) {
					return fmt.Errorf("sqlite: could not fit a schema interior cell")
				}
			}
			data = builder.finish(final.children[len(final.children)-1].page)
		}
		if err := db.writePage(final.page, data); err != nil {
			return err
		}
	}
	if final.page != root {
		if err := db.installRoot(root, final.page); err != nil {
			return err
		}
		if err := db.freePage(final.page); err != nil {
			return err
		}
	}
	for page := range oldPages {
		if page == root || page == final.page {
			continue
		}
		if err := db.freePage(page); err != nil {
			return err
		}
	}
	if root != 1 {
		for _, table := range db.tables {
			if table.RootPage == root {
				if err := db.rebuildTableIndexes(table.Name, rows); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

func (db *DB) installRoot(root, source uint32) error {
	data, err := db.pageCopy(source)
	if err != nil {
		return err
	}
	if root == 1 {
		current, err := db.pageCopy(1)
		if err != nil {
			return err
		}
		copy(data[0:headerSize], current[0:headerSize])
	}
	return db.writePage(root, data)
}

// collectTablePages returns every page belonging to a table tree, including
// overflow chains.
func (db *DB) collectTablePages(root uint32) (map[uint32]bool, error) {
	pages := make(map[uint32]bool)
	var walk func(number uint32) error
	walk = func(number uint32) error {
		if pages[number] {
			return nil
		}
		pages[number] = true
		page, err := db.p.page(number)
		if err != nil {
			return err
		}
		base := 0
		if number == 1 {
			base = headerSize
		}
		pageType := page[base]
		cells := int(be16(page[base+3:]))
		switch pageType {
		case pageLeafTable:
			for i := 0; i < cells; i++ {
				offset := int(be16(page[base+8+2*i:]))
				payloadLength, n := readVarint(page[offset:])
				if n == 0 {
					return fmt.Errorf("%w: truncated cell on page %d", ErrCorrupt, number)
				}
				_, m := readVarint(page[offset+n:])
				if m == 0 {
					return fmt.Errorf("%w: truncated rowid on page %d", ErrCorrupt, number)
				}
				local := db.localPayloadSize(int(payloadLength))
				if local < int(payloadLength) {
					overflowOffset := offset + n + m + local
					if overflowOffset+4 > len(page) {
						return fmt.Errorf("%w: truncated overflow pointer", ErrCorrupt)
					}
					overflow := be32(page[overflowOffset:])
					guard := 0
					for overflow != 0 {
						guard++
						if guard > int(db.p.pageCount())+1 {
							return fmt.Errorf("%w: overflow chain loops", ErrCorrupt)
						}
						if pages[overflow] && overflow != number {
							break
						}
						pages[overflow] = true
						overflowPage, err := db.p.page(overflow)
						if err != nil {
							return err
						}
						overflow = be32(overflowPage[0:4])
					}
				}
			}
		case pageInteriorTable:
			for i := 0; i < cells; i++ {
				offset := int(be16(page[base+12+2*i:]))
				if err := walk(be32(page[offset:])); err != nil {
					return err
				}
			}
			if err := walk(be32(page[base+8:])); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: unexpected page type 0x%02x", ErrCorrupt, pageType)
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	return pages, nil
}

func mapKeys(m map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

var debugEnabled = false

func debugf(format string, args ...any) {
	if debugEnabled {
		fmt.Printf(format+"\n", args...)
	}
}

func (db *DB) encodeRecord(values []any) ([]byte, error) {
	return encodeRecordWithEncoding(values, db.p.h.Encoding)
}

func (db *DB) decodeRecord(payload []byte) ([]any, error) {
	return decodeRecordWithEncoding(payload, db.p.h.Encoding)
}
