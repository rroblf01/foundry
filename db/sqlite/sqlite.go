package sqlite

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// ErrClosed is returned when using a database handle after Close.
var ErrClosed = errors.New("sqlite: database is closed")

// Table describes an entry of sqlite_master whose type is "table".
type Table struct {
	// Name is the table name.
	Name string

	// SQL is the original CREATE statement.
	SQL string

	// RootPage is the B-tree root page of the table.
	RootPage uint32

	// Checks holds raw CHECK constraints declared on the table.
	Checks []string
}

// Reference is a foreign key declared by a column.
type Reference struct {
	Table    string
	Column   string
	OnDelete string
	OnUpdate string
}

// Column is one column of a CREATE TABLE statement.
type Column struct {
	// Name is the column name.
	Name string

	// DeclType is the declared type, which SQLite does not enforce.
	DeclType string

	// PrimaryKey reports whether the column declares PRIMARY KEY.
	PrimaryKey bool

	// Unique reports whether the column declares UNIQUE.
	Unique bool

	// NotNull reports whether the column declares NOT NULL.
	NotNull bool

	// DefaultSQL is the original DEFAULT expression, if any.
	DefaultSQL string

	// References is set for foreign keys.
	References *Reference

	// Checks holds raw column-level CHECK constraints.
	Checks []string

	// Collate is the column COLLATE clause, if any.
	Collate string

	// GeneratedSQL is the raw GENERATED/AS column expression, if any.
	GeneratedSQL string
}

// DB is an open SQLite database file. The current implementation is a reader:
// it can inspect the schema and scan every table without SQLite itself.
type DB struct {
	p       *pager
	path    string
	tables  []Table
	columns map[string][]Column
	mu      sync.Mutex
	writeMu sync.Mutex
	locked  bool
	closed  bool

	hdr     headerState
	journal *journal
	// savepoints holds the open savepoints of the current transaction.
	savepoints []*savepoint

	rowsMu    sync.Mutex
	rowsCache map[string]cachedTableRows
}

type cachedTableRows struct {
	generation uint64
	columns    []Column
	rows       []evalRow
}

// Open opens a SQLite database file for reading and writing, creating an
// empty database when the file does not exist.
func Open(path string) (*DB, error) {
	info, statErr := os.Stat(path)
	switch {
	case os.IsNotExist(statErr):
		if err := createEmptyDatabase(path); err != nil {
			return nil, err
		}
	case statErr != nil:
		return nil, statErr
	case info.Size() == 0:
		if err := createEmptyDatabase(path); err != nil {
			return nil, err
		}
	}
	recovery, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFD(recovery.Fd()); err != nil {
		_ = recovery.Close()
		return nil, err
	}
	if err := recoverHotJournal(path); err != nil {
		_ = unlockFD(recovery.Fd())
		_ = recovery.Close()
		return nil, err
	}
	if info, statErr := os.Stat(path + "-wal"); statErr == nil && info.Size() > 0 {
		if err := replayWAL(path); err != nil {
			_ = unlockFD(recovery.Fd())
			_ = recovery.Close()
			return nil, err
		}
	}
	_ = unlockFD(recovery.Fd())
	_ = recovery.Close()
	p, err := openPager(path)
	if err != nil {
		return nil, err
	}
	if p.h.ReadVersion == 2 || p.h.WriteVersion == 2 {
		if info, statErr := os.Stat(path + "-wal"); statErr == nil && info.Size() > 0 {
			_ = p.close()
			return nil, fmt.Errorf("%w: %s", ErrWAL, path)
		}
	}
	db := &DB{
		p:       p,
		path:    path,
		columns: make(map[string][]Column),
	}
	if err := db.loadSchema(); err != nil {
		_ = p.close()
		return nil, err
	}
	return db, nil
}

// Close releases the file handle. An open transaction is rolled back. It is
// safe to call more than once.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil
	}
	if db.journal != nil {
		_ = db.rollbackWrite()
	}
	db.unlockFile()
	db.closed = true
	return db.p.close()
}

// refresh reloads schema metadata when another connection has committed
// changes to the database file.
func (db *DB) refresh() error {
	changed, err := db.p.refresh()
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	db.mu.Lock()
	db.columns = make(map[string][]Column)
	db.mu.Unlock()
	db.hdr.loaded = false
	return db.reloadSchema()
}

// lockRead acquires the file lock for a standalone read and refreshes cached
// metadata. Transactions already hold the lock.
func (db *DB) lockRead() (func(), error) {
	if db.locked {
		return func() {}, nil
	}
	if err := db.lockFileShared(); err != nil {
		return nil, err
	}
	if err := db.refresh(); err != nil {
		db.unlockFile()
		return nil, err
	}
	return db.unlockFile, nil
}

// PageSize returns the page size recorded in the header.
func (db *DB) PageSize() int {
	return db.p.h.PageSize
}

// Tables returns the tables found in sqlite_master, in schema order.
func (db *DB) Tables() []Table {
	return append([]Table(nil), db.tables...)
}

// Table looks a table up by name.
func (db *DB) Table(name string) (Table, bool) {
	for _, table := range db.tables {
		if table.Name == name {
			return table, true
		}
	}
	return Table{}, false
}

// Columns returns the columns of a table, parsed from its CREATE statement.
func (db *DB) Columns(name string) ([]Column, error) {
	table, ok := db.Table(name)
	if !ok {
		return nil, fmt.Errorf("%w: no table named %q", ErrInvalidFormat, name)
	}
	db.mu.Lock()
	if cached, ok := db.columns[name]; ok {
		db.mu.Unlock()
		return append([]Column(nil), cached...), nil
	}
	db.mu.Unlock()

	columns, err := parseColumns(table.SQL)
	if err != nil {
		return nil, fmt.Errorf("sqlite: parse columns of %q: %w", name, err)
	}
	db.mu.Lock()
	db.columns[name] = columns
	db.mu.Unlock()
	return append([]Column(nil), columns...), nil
}

func (db *DB) withoutRowID(name string) bool {
	table, ok := db.Table(name)
	return ok && strings.Contains(strings.ToUpper(table.SQL), "WITHOUT ROWID")
}

// ScanTable walks every row of a table in rowid order. Row values are decoded
// into nil, int64, float64, string or []byte. Returning an error from fn stops
// the scan.
func (db *DB) ScanTable(name string, fn func(rowid int64, values []any) error) error {
	db.mu.Lock()
	closed := db.closed
	db.mu.Unlock()
	if closed {
		return ErrClosed
	}
	table, ok := db.Table(name)
	if !ok {
		return fmt.Errorf("%w: no table named %q", ErrInvalidFormat, name)
	}
	withoutRowID := strings.Contains(strings.ToUpper(table.SQL), "WITHOUT ROWID")
	if withoutRowID {
		return db.walkIndexPage(table.RootPage, func(payload []byte) error {
			values, err := db.decodeRecord(payload)
			if err != nil {
				return err
			}
			return fn(0, values)
		})
	}
	// SQLite stores NULL in the record for INTEGER PRIMARY KEY columns and
	// derives the value from the rowid. Reflect that to callers.
	ipk := -1
	if columns, err := db.Columns(name); err == nil {
		for i, column := range columns {
			if column.PrimaryKey && strings.Contains(strings.ToUpper(column.DeclType), "INT") {
				ipk = i
				break
			}
		}
	}
	return db.walkPage(table.RootPage, func(rowid int64, values []any) error {
		if ipk >= 0 && ipk < len(values) && values[ipk] == nil {
			values[ipk] = rowid
		}
		return fn(rowid, values)
	})
}

// ScanRoot scans any table B-tree by root page. It is useful for internal
// tables whose name is not in sqlite_master, such as the schema itself.
func (db *DB) ScanRoot(root uint32, fn func(rowid int64, values []any) error) error {
	return db.walkPage(root, fn)
}

func (db *DB) loadSchema() error {
	return db.walkPage(1, func(_ int64, values []any) error {
		if len(values) < 5 {
			return fmt.Errorf("%w: sqlite_master row has %d columns", ErrCorrupt, len(values))
		}
		entryType, _ := values[0].(string)
		if entryType != "table" {
			return nil
		}
		name, _ := values[1].(string)
		sql, _ := values[4].(string)
		rootPage, ok := values[3].(int64)
		if name == "" || sql == "" || !ok || rootPage <= 0 {
			return nil
		}
		db.tables = append(db.tables, Table{
			Name:     name,
			SQL:      sql,
			RootPage: uint32(rootPage),
			Checks:   tableChecks(sql),
		})
		return nil
	})
}

// createEmptyDatabase writes a fresh, empty SQLite database with the default
// 4096-byte page size.
func createEmptyDatabase(path string) error {
	return createEmptyDatabaseSize(path, 4096, 0)
}

func createEmptyDatabaseSize(path string, pageSize, reserved int) error {
	page := make([]byte, pageSize)
	copy(page[0:16], fileMagic)
	if pageSize == 65536 {
		put16(page[16:18], 1)
	} else {
		put16(page[16:18], uint16(pageSize))
	}
	page[18] = 1 // legacy rollback journal
	page[19] = 1
	page[20] = byte(reserved)
	page[21] = 64
	page[22] = 32
	page[23] = 32
	put32(page[24:28], 1) // change counter
	put32(page[28:32], 1) // database size in pages
	put32(page[40:44], 0) // schema cookie
	put32(page[44:48], 4) // schema format
	put32(page[56:60], 1) // UTF-8
	put32(page[92:96], 1) // version-valid-for
	put32(page[96:100], 3046000)

	// B-tree header of page 1 starts after the database header.
	const base = headerSize
	page[base] = pageLeafTable
	put16(page[base+3:], 0)
	put16(page[base+5:], uint16(pageSize))

	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(page); err != nil {
		return err
	}
	return file.Sync()
}
