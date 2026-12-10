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
}

// Column is one column of a CREATE TABLE statement.
type Column struct {
	// Name is the column name.
	Name string

	// DeclType is the declared type, which SQLite does not enforce.
	DeclType string

	// PrimaryKey reports whether the column declares PRIMARY KEY.
	PrimaryKey bool
}

// DB is an open SQLite database file. The current implementation is a reader:
// it can inspect the schema and scan every table without SQLite itself.
type DB struct {
	p       *pager
	tables  []Table
	columns map[string][]Column
	mu      sync.Mutex
	closed  bool
}

// Open opens a SQLite database file for reading.
func Open(path string) (*DB, error) {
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
		columns: make(map[string][]Column),
	}
	if err := db.loadSchema(); err != nil {
		_ = p.close()
		return nil, err
	}
	return db, nil
}

// Close releases the file handle. It is safe to call more than once.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil
	}
	db.closed = true
	return db.p.close()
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
	if strings.Contains(strings.ToUpper(table.SQL), "WITHOUT ROWID") {
		return fmt.Errorf("%w: %s", ErrWithoutRowID, name)
	}
	return db.walkPage(table.RootPage, fn)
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
		})
		return nil
	})
}
