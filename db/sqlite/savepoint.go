package sqlite

import (
	"fmt"
	"slices"
	"strings"

	foundrydb "github.com/rroblf01/foundry/v3/db"
)

// savepoint is an in-memory undo record layered on the transaction journal: the
// contents each page had when the savepoint was opened.
type savepoint struct {
	name  string
	pages uint32
	hdr   headerState
	undo  map[uint32][]byte
}

type savepointStmt struct {
	op   string // "savepoint", "release" or "rollback"
	name string
}

// savepointStatement parses SAVEPOINT, RELEASE and ROLLBACK TO after their
// leading keyword.
func (p *sqlParser) savepointStatement(op string) (any, error) {
	if op == "rollback" {
		p.acceptKeyword("TRANSACTION")
		if err := p.expectKeyword("TO"); err != nil {
			return nil, err
		}
	}
	if op != "savepoint" {
		p.acceptKeyword("SAVEPOINT")
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	return &savepointStmt{op: op, name: strings.ToLower(name)}, nil
}

func (db *DB) openSavepoint(name string) error {
	if err := db.loadHeaderState(); err != nil {
		return err
	}
	db.savepoints = append(db.savepoints, &savepoint{
		name: name, pages: db.p.pageCount(), hdr: db.hdr, undo: make(map[uint32][]byte),
	})
	return nil
}

// rememberPage saves a page for the innermost savepoint before it changes.
func (db *DB) rememberPage(number uint32) error {
	if len(db.savepoints) == 0 {
		return nil
	}
	current := db.savepoints[len(db.savepoints)-1]
	if _, seen := current.undo[number]; seen || number > current.pages {
		return nil
	}
	original, err := db.pageCopy(number)
	if err != nil {
		return err
	}
	current.undo[number] = original
	return nil
}

func (db *DB) findSavepoint(name string) (int, error) {
	for i := len(db.savepoints) - 1; i >= 0; i-- {
		if db.savepoints[i].name == name {
			return i, nil
		}
	}
	return 0, fmt.Errorf("sqlite: no such savepoint: %s", name)
}

// releaseSavepoint keeps the changes, folding the undo records into the
// enclosing savepoint.
func (db *DB) releaseSavepoint(index int) {
	if index > 0 {
		parent := db.savepoints[index-1]
		for _, child := range db.savepoints[index:] {
			for number, page := range child.undo {
				if _, seen := parent.undo[number]; !seen && number <= parent.pages {
					parent.undo[number] = page
				}
			}
		}
	}
	db.savepoints = slices.Delete(db.savepoints, index, len(db.savepoints))
}

// rollbackSavepoint restores the state at the savepoint, which stays open as in
// SQLite.
func (db *DB) rollbackSavepoint(index int) error {
	target := db.savepoints[index]
	changed := false
	// Inner to outer, so that the oldest copy of a page is written last.
	for i := len(db.savepoints) - 1; i >= index; i-- {
		for number, page := range db.savepoints[i].undo {
			if err := db.p.writePage(number, page); err != nil {
				return err
			}
			changed = true
		}
	}
	if db.p.pageCount() > target.pages {
		if err := db.p.truncate(target.pages); err != nil {
			return err
		}
		changed = true
	}
	db.hdr = target.hdr
	clear(target.undo)
	db.savepoints = db.savepoints[:index+1]
	if !changed {
		return nil
	}
	return db.reloadSchema()
}

// executeInTx runs one statement of an explicit transaction. A failing
// statement is undone on its own, leaving the transaction usable.
func (db *DB) executeInTx(query string, args []any) (result foundrydb.Result, err error) {
	parsed, err := parseSQL(query)
	if err != nil {
		return result, err
	}
	if statement, ok := parsed.(*savepointStmt); ok {
		if statement.op == "savepoint" {
			return result, db.openSavepoint(statement.name)
		}
		index, err := db.findSavepoint(statement.name)
		if err != nil {
			return result, err
		}
		if statement.op == "release" {
			db.releaseSavepoint(index)
			return result, nil
		}
		return result, db.rollbackSavepoint(index)
	}
	depth := len(db.savepoints)
	if err := db.openSavepoint(""); err != nil {
		return result, err
	}
	result, err = db.execute(query, args)
	if err != nil {
		if undo := db.rollbackSavepoint(depth); undo != nil {
			err = fmt.Errorf("%w (statement rollback failed: %v)", err, undo)
		}
	}
	db.releaseSavepoint(depth)
	return result, err
}
