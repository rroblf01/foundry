package sqlite

import (
	"fmt"
	"sort"
)

func (db *DB) writeRows(table string, rows []tableRow) error {
	if columns, err := db.Columns(table); err == nil && hasGenerated(columns) {
		for i := range rows {
			if err := computeGenerated(table, columns, rows[i].rowid, rows[i].values); err != nil {
				return err
			}
		}
	}
	if db.withoutRowID(table) {
		return db.rebuildWithoutRowID(table, rows)
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return err
	}
	return db.rebuildTable(root, rows)
}

func (db *DB) rebuildWithoutRowID(table string, rows []tableRow) error {
	entry, ok := db.Table(table)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoSuchTable, table)
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	positions := make([]int, 0, len(columns))
	for i, column := range columns {
		if column.PrimaryKey {
			positions = append(positions, i)
		}
	}
	if len(positions) == 0 {
		return fmt.Errorf("%w: WITHOUT ROWID table %s has no primary key", ErrInvalidFormat, table)
	}
	entries := make([]indexEntry, 0, len(rows))
	for _, row := range rows {
		key := make([]any, 0, len(positions))
		for _, position := range positions {
			var value any
			if position < len(row.values) {
				value = row.values[position]
			}
			key = append(key, value)
		}
		payload, err := db.encodeRecord(row.values)
		if err != nil {
			return err
		}
		entries = append(entries, indexEntry{key: key, payload: payload})
	}
	sort.Slice(entries, func(i, j int) bool {
		return compareIndexKeys(entries[i].key, entries[j].key) < 0
	})
	oldPages, err := db.collectIndexPages(entry.RootPage)
	if err != nil {
		return err
	}

	var level []indexNode
	if len(entries) == 0 {
		page, err := db.allocatePage()
		if err != nil {
			return err
		}
		builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageLeafIndex)
		if err := db.writePage(page, builder.finish(0)); err != nil {
			return err
		}
		level = []indexNode{{page: page}}
	} else {
		for i := 0; i < len(entries); {
			page, err := db.allocatePage()
			if err != nil {
				return err
			}
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageLeafIndex)
			start := i
			for i < len(entries) {
				size := db.indexCellSize(0, len(entries[i].payload))
				if !builder.fits(size) {
					break
				}
				cell, err := db.buildIndexCell(0, entries[i].payload)
				if err != nil {
					return err
				}
				if !builder.addCell(cell) {
					return fmt.Errorf("sqlite: could not fit WITHOUT ROWID cell")
				}
				i++
			}
			if i == start {
				return fmt.Errorf("sqlite: WITHOUT ROWID row is too large")
			}
			if err := db.writePage(page, builder.finish(0)); err != nil {
				return err
			}
			last := entries[i-1]
			level = append(level, indexNode{page: page, maxKey: last.key, payload: last.payload})
		}
	}
	for len(level) > 1 {
		var next []indexNode
		for i := 0; i < len(level); {
			page, err := db.allocatePage()
			if err != nil {
				return err
			}
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageInteriorIndex)
			rightMost := level[i]
			j := i + 1
			for j < len(level) {
				size := db.indexCellSize(4, len(rightMost.payload))
				if !builder.fits(size) {
					break
				}
				cell, err := db.buildIndexCell(rightMost.page, rightMost.payload)
				if err != nil {
					return err
				}
				builder.addCell(cell)
				rightMost = level[j]
				j++
			}
			if err := db.writePage(page, builder.finish(rightMost.page)); err != nil {
				return err
			}
			next = append(next, indexNode{page: page, maxKey: rightMost.maxKey, payload: rightMost.payload})
			i = j
		}
		level = next
	}
	root := level[0].page
	if err := db.setTableRoot(table, root); err != nil {
		return err
	}
	if err := db.rebuildTableIndexes(table, rows); err != nil {
		return err
	}
	for page := range oldPages {
		if page == root {
			continue
		}
		if err := db.freePage(page); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) setTableRoot(table string, root uint32) error {
	rows, err := db.schemaRows()
	if err != nil {
		return err
	}
	for i := range rows {
		values := rows[i].values
		if len(values) < 5 {
			continue
		}
		name, _ := values[1].(string)
		entryType, _ := values[0].(string)
		if name == table && entryType == "table" {
			values[3] = int64(root)
			rows[i].values = values
			if err := db.rebuildTable(1, rows); err != nil {
				return err
			}
			db.hdr.schemaCookie++
			return db.reloadSchema()
		}
	}
	return fmt.Errorf("%w: %s", ErrNoSuchTable, table)
}
