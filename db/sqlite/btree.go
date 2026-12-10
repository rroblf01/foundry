package sqlite

import (
	"fmt"
)

// walkPage traverses a table B-tree in rowid order and calls fn for every row.
func (db *DB) walkPage(number uint32, fn func(rowid int64, values []any) error) error {
	page, err := db.p.page(number)
	if err != nil {
		return err
	}
	// Page 1 also contains the 100-byte database header, so its B-tree header
	// starts after it. Cell offsets remain relative to the page start.
	base := 0
	if number == 1 {
		base = headerSize
	}
	if len(page) < base+8 {
		return fmt.Errorf("%w: page %d is too small", ErrCorrupt, number)
	}
	pageType := page[base]
	cells := int(be16(page[base+3 : base+5]))

	switch pageType {
	case pageLeafTable:
		cellArray := base + 8
		if cellArray+2*cells > len(page) {
			return fmt.Errorf("%w: cell array overflows leaf page %d", ErrCorrupt, number)
		}
		for i := 0; i < cells; i++ {
			offset := int(be16(page[cellArray+2*i:]))
			rowid, payload, err := db.leafCell(page, offset)
			if err != nil {
				return err
			}
			values, err := decodeRecord(payload)
			if err != nil {
				return err
			}
			if err := fn(rowid, values); err != nil {
				return err
			}
		}
		return nil

	case pageInteriorTable:
		cellArray := base + 12
		if cellArray+2*cells > len(page) {
			return fmt.Errorf("%w: cell array overflows interior page %d", ErrCorrupt, number)
		}
		for i := 0; i < cells; i++ {
			offset := int(be16(page[cellArray+2*i:]))
			if offset+4 > len(page) {
				return fmt.Errorf("%w: invalid cell offset on page %d", ErrCorrupt, number)
			}
			child := be32(page[offset:])
			if err := db.walkPage(child, fn); err != nil {
				return err
			}
		}
		rightMost := be32(page[base+8 : base+12])
		return db.walkPage(rightMost, fn)

	case pageInteriorIndex, pageLeafIndex:
		return fmt.Errorf("%w: page %d is an index B-tree, expected a table", ErrCorrupt, number)

	default:
		return fmt.Errorf("%w: unknown page type 0x%02x on page %d", ErrCorrupt, pageType, number)
	}
}

// leafCell decodes one table-leaf cell, following overflow pages when the
// payload does not fit locally.
func (db *DB) leafCell(page []byte, offset int) (int64, []byte, error) {
	if offset <= 0 || offset >= len(page) {
		return 0, nil, fmt.Errorf("%w: invalid cell offset %d", ErrCorrupt, offset)
	}
	payloadLength, n := readVarint(page[offset:])
	if n == 0 {
		return 0, nil, fmt.Errorf("%w: truncated payload length", ErrCorrupt)
	}
	rowid, m := readVarint(page[offset+n:])
	if m == 0 {
		return 0, nil, fmt.Errorf("%w: truncated rowid", ErrCorrupt)
	}
	if payloadLength > uint64(db.p.size) {
		return 0, nil, fmt.Errorf("%w: payload of %d bytes exceeds the file", ErrCorrupt, payloadLength)
	}
	payloadStart := offset + n + m
	usable := db.p.usableSize()
	maxLocal := usable - 35

	if payloadLength <= uint64(maxLocal) {
		end := payloadStart + int(payloadLength)
		if end > len(page) {
			return 0, nil, fmt.Errorf("%w: local payload overflows page", ErrCorrupt)
		}
		return int64(rowid), append([]byte(nil), page[payloadStart:end]...), nil
	}

	minLocal := ((usable-12)*32)/255 - 23
	k := minLocal + int((payloadLength-uint64(minLocal))%uint64(usable-4))
	local := k
	if local > maxLocal {
		local = minLocal
	}
	if payloadStart+local+4 > len(page) {
		return 0, nil, fmt.Errorf("%w: overflow pointer overflows page", ErrCorrupt)
	}
	overflow := be32(page[payloadStart+local:])
	payload := make([]byte, 0, payloadLength)
	payload = append(payload, page[payloadStart:payloadStart+local]...)

	guard := 0
	for overflow != 0 && uint64(len(payload)) < payloadLength {
		guard++
		if guard > int(db.p.pageCount())+1 {
			return 0, nil, fmt.Errorf("%w: overflow chain loops", ErrCorrupt)
		}
		overflowPage, err := db.p.page(overflow)
		if err != nil {
			return 0, nil, err
		}
		if len(overflowPage) < 4 {
			return 0, nil, fmt.Errorf("%w: short overflow page %d", ErrCorrupt, overflow)
		}
		next := be32(overflowPage[:4])
		take := usable - 4
		if remaining := int(payloadLength) - len(payload); take > remaining {
			take = remaining
		}
		if 4+take > len(overflowPage) {
			return 0, nil, fmt.Errorf("%w: overflow payload overflows page %d", ErrCorrupt, overflow)
		}
		payload = append(payload, overflowPage[4:4+take]...)
		overflow = next
	}
	if uint64(len(payload)) != payloadLength {
		return 0, nil, fmt.Errorf("%w: expected %d payload bytes, got %d", ErrCorrupt, payloadLength, len(payload))
	}
	return int64(rowid), payload, nil
}
