package sqlite

import (
	"context"
	"fmt"

	foundrydb "github.com/rroblf01/foundry/v3/db"
)

// Exec implements db.DB. DDL and DML statements run inside an implicit
// transaction unless the caller already started one with Begin.
func (db *DB) Exec(ctx context.Context, query string, args ...any) (foundrydb.Result, error) {
	if err := ctx.Err(); err != nil {
		return foundrydb.Result{}, err
	}
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.checkOpen(); err != nil {
		return foundrydb.Result{}, err
	}
	implicit := db.journal == nil
	if implicit {
		if err := db.beginWrite(); err != nil {
			return foundrydb.Result{}, err
		}
	}
	result, err := db.execute(query, args)
	if err != nil {
		if implicit {
			_ = db.rollbackWrite()
		}
		return foundrydb.Result{}, err
	}
	if implicit {
		if err := db.commitWrite(); err != nil {
			return foundrydb.Result{}, err
		}
	}
	return result, nil
}

// Query implements db.DB by translating a raw SELECT into the relational IR.
func (db *DB) Query(ctx context.Context, statement string, args ...any) (foundrydb.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stmt, err := parseSelectSQL(statement, args)
	if err != nil {
		return nil, err
	}
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.checkOpen(); err != nil {
		return nil, err
	}
	unlock, err := db.lockRead()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := db.expandSelectStars(stmt); err != nil {
		return nil, err
	}
	data, columns, err := db.execSelect(ctx, stmt)
	if err != nil {
		return nil, err
	}
	return &irRows{columns: columns, data: data}, nil
}

// Begin implements db.DB.
func (db *DB) Begin(ctx context.Context) (foundrydb.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.writeMu.Lock()
	if err := db.checkOpen(); err != nil {
		db.writeMu.Unlock()
		return nil, err
	}
	if err := db.beginWrite(); err != nil {
		db.writeMu.Unlock()
		return nil, err
	}
	return &Tx{db: db}, nil
}

// Ping implements db.DB.
func (db *DB) Ping(context.Context) error {
	return db.checkOpen()
}

// Dialect implements db.DB.
func (db *DB) Dialect() foundrydb.Dialect { return dialect{} }

func (db *DB) checkOpen() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return ErrClosed
	}
	return nil
}

// Tx is a SQLite transaction. It holds the writer lock until Commit or
// Rollback.
type Tx struct {
	db   *DB
	done bool
}

// Dialect implements db.Tx.
func (tx *Tx) Dialect() foundrydb.Dialect { return dialect{} }

// Exec implements db.Tx.
func (tx *Tx) Exec(ctx context.Context, query string, args ...any) (foundrydb.Result, error) {
	if tx.done {
		return foundrydb.Result{}, fmt.Errorf("sqlite: transaction already finished")
	}
	if err := ctx.Err(); err != nil {
		return foundrydb.Result{}, err
	}
	return tx.db.executeInTx(query, args)
}

// Query implements db.Tx by translating a raw SELECT into the relational IR.
func (tx *Tx) Query(ctx context.Context, statement string, args ...any) (foundrydb.Rows, error) {
	if tx.done {
		return nil, fmt.Errorf("sqlite: transaction already finished")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stmt, err := parseSelectSQL(statement, args)
	if err != nil {
		return nil, err
	}
	if err := tx.db.expandSelectStars(stmt); err != nil {
		return nil, err
	}
	data, columns, err := tx.db.execSelect(ctx, stmt)
	if err != nil {
		return nil, err
	}
	return &irRows{columns: columns, data: data}, nil
}

// Commit implements db.Tx.
func (tx *Tx) Commit(context.Context) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	tx.done = true
	err := tx.db.commitWrite()
	tx.db.writeMu.Unlock()
	return err
}

// Rollback implements db.Tx.
func (tx *Tx) Rollback(context.Context) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	tx.done = true
	err := tx.db.rollbackWrite()
	tx.db.writeMu.Unlock()
	return err
}

var _ foundrydb.DB = (*DB)(nil)
var _ foundrydb.Tx = (*Tx)(nil)

type dialect struct{}

func (dialect) Name() string           { return "sqlite" }
func (dialect) Placeholder(int) string { return "?" }
func (dialect) QuoteIdent(name string) string {
	return quoteIdent(name)
}
func (dialect) SupportsReturning() bool  { return false }
func (dialect) LikeOperator(bool) string { return "LIKE" }
