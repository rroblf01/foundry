package sqlite

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// Vacuum rebuilds the database file into a compact copy, preserving tables,
// indexes, triggers, views and row data.
func (db *DB) Vacuum(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.mu.Lock()
	busy := db.journal != nil
	db.mu.Unlock()
	if busy {
		return fmt.Errorf("%w: cannot VACUUM inside a transaction", ErrConstraint)
	}
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.checkOpen(); err != nil {
		return err
	}
	if db.journal != nil {
		return fmt.Errorf("%w: cannot VACUUM inside a transaction", ErrConstraint)
	}
	if err := db.lockFile(); err != nil {
		return err
	}
	defer db.unlockFile()

	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	type tableSnapshot struct {
		values []any
		rows   []tableRow
	}
	var tables []tableSnapshot
	var objects [][]any
	for _, row := range schema {
		if len(row.values) < 5 {
			continue
		}
		kind, _ := row.values[0].(string)
		name, _ := row.values[1].(string)
		switch kind {
		case "table":
			rows, err := db.loadRawRows(name)
			if err != nil {
				return err
			}
			tables = append(tables, tableSnapshot{values: append([]any(nil), row.values...), rows: rows})
		case "index":
			sql, _ := row.values[4].(string)
			if strings.TrimSpace(sql) == "" {
				continue
			}
			objects = append(objects, append([]any(nil), row.values...))
		case "trigger", "view":
			objects = append(objects, append([]any(nil), row.values...))
		}
	}

	tempPath := db.path + ".vacuum"
	_ = os.Remove(tempPath)
	_ = os.Remove(tempPath + "-journal")
	_ = os.Remove(tempPath + "-wal")
	_ = os.Remove(tempPath + "-shm")
	if err := createEmptyDatabaseSize(tempPath, db.p.h.PageSize, db.p.h.Reserved); err != nil {
		return err
	}
	cleanup := func() {
		_ = os.Remove(tempPath)
		_ = os.Remove(tempPath + "-journal")
		_ = os.Remove(tempPath + "-wal")
		_ = os.Remove(tempPath + "-shm")
	}
	temp, err := Open(tempPath)
	if err != nil {
		cleanup()
		return err
	}
	buildErr := temp.writeTransaction(func() error {
		newSchema := make([]tableRow, 0, len(tables)+len(objects))
		rowid := int64(1)
		for _, table := range tables {
			root, err := temp.allocatePage()
			if err != nil {
				return err
			}
			pageType := byte(pageLeafTable)
			if sql, _ := table.values[4].(string); strings.Contains(strings.ToUpper(sql), "WITHOUT ROWID") {
				pageType = pageLeafIndex
			}
			builder := newPageBuilder(temp.p.h.PageSize, temp.p.h.Reserved, 0, pageType)
			if err := temp.writePage(root, builder.finish(0)); err != nil {
				return err
			}
			values := append([]any(nil), table.values...)
			values[3] = int64(root)
			newSchema = append(newSchema, tableRow{rowid: rowid, values: values})
			rowid++
		}
		for _, object := range objects {
			values := append([]any(nil), object...)
			if kind, _ := values[0].(string); kind == "index" {
				root, err := temp.allocatePage()
				if err != nil {
					return err
				}
				builder := newPageBuilder(temp.p.h.PageSize, temp.p.h.Reserved, 0, pageLeafIndex)
				if err := temp.writePage(root, builder.finish(0)); err != nil {
					return err
				}
				values[3] = int64(root)
			} else {
				values[3] = int64(0)
			}
			newSchema = append(newSchema, tableRow{rowid: rowid, values: values})
			rowid++
		}
		if err := temp.rebuildTable(1, newSchema); err != nil {
			return err
		}
		if err := temp.reloadSchema(); err != nil {
			return err
		}
		for _, table := range tables {
			name, _ := table.values[1].(string)
			if err := temp.writeRows(name, table.rows); err != nil {
				return err
			}
		}
		return temp.trimFreeTail()
	})
	closeErr := temp.Close()
	if buildErr != nil {
		cleanup()
		return buildErr
	}
	if closeErr != nil {
		cleanup()
		return closeErr
	}

	oldPager := db.p
	if err := oldPager.close(); err != nil {
		cleanup()
		return err
	}
	db.locked = false
	if err := os.Rename(tempPath, db.path); err != nil {
		reopened, reopenErr := openPager(db.path)
		if reopenErr == nil {
			db.p = reopened
		}
		cleanup()
		return err
	}
	_ = os.Remove(db.path + "-journal")
	pager, err := openPager(db.path)
	if err != nil {
		return err
	}
	db.p = pager
	db.tables = nil
	db.columns = make(map[string][]Column)
	db.hdr = headerState{}
	db.journal = nil
	return db.reloadSchema()
}

// trimFreeTail removes free pages at the end of the file one by one.
func (db *DB) trimFreeTail() error {
	if err := db.loadHeaderState(); err != nil {
		return err
	}
	for db.hdr.freelistCount > 0 && db.hdr.firstFreelist != 0 {
		highest := db.p.pageCount()
		if highest <= 1 {
			break
		}
		trunkPage := db.hdr.firstFreelist
		prevTrunk := uint32(0)
		removed := false
		for trunkPage != 0 {
			trunk, err := db.pageCopy(trunkPage)
			if err != nil {
				return err
			}
			leaves := be32(trunk[4:8])
			if trunkPage == highest && leaves == 0 {
				next := be32(trunk[0:4])
				if prevTrunk == 0 {
					db.hdr.firstFreelist = next
				} else {
					previous, err := db.pageCopy(prevTrunk)
					if err != nil {
						return err
					}
					put32(previous[0:4], next)
					if err := db.writePage(prevTrunk, previous); err != nil {
						return err
					}
				}
				db.hdr.freelistCount--
				removed = true
				break
			}
			for i := uint32(0); i < leaves; i++ {
				offset := 8 + int(i)*4
				page := be32(trunk[offset:])
				if page != highest {
					continue
				}
				copy(trunk[offset:], trunk[offset+4:8+int(leaves-1)*4])
				put32(trunk[4:8], leaves-1)
				if err := db.writePage(trunkPage, trunk); err != nil {
					return err
				}
				db.hdr.freelistCount--
				removed = true
				break
			}
			if removed {
				break
			}
			prevTrunk = trunkPage
			trunkPage = be32(trunk[0:4])
		}
		if !removed {
			break
		}
		if err := db.p.truncate(highest - 1); err != nil {
			return err
		}
		db.hdr.pages = db.p.pageCount()
	}
	return nil
}
