package sqlite

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"github.com/rroblf01/foundry/v3/errs"
)

// journalMagic is the 8-byte magic that identifies a hot rollback journal.
var journalMagic = []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7}

const (
	journalHeaderSize = 28
	journalSectorSize = 512
)

// ErrConstraint reports a constraint violation detected by the engine.
var ErrConstraint = fmt.Errorf("%w: constraint violation", errs.ErrIntegrity)

// headerState is the subset of the database header that the writer mutates.
// It is kept in memory during a transaction and flushed on commit.
type headerState struct {
	changeCounter   uint32
	pages           uint32
	firstFreelist   uint32
	freelistCount   uint32
	schemaCookie    uint32
	versionValidFor uint32
	loaded          bool
}

func (db *DB) pageCopy(number uint32) ([]byte, error) {
	page, err := db.p.page(number)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), page...), nil
}

func (db *DB) loadHeaderState() error {
	if db.hdr.loaded {
		return nil
	}
	page, err := db.pageCopy(1)
	if err != nil {
		return err
	}
	db.hdr = headerState{
		changeCounter:   be32(page[24:28]),
		pages:           be32(page[28:32]),
		firstFreelist:   be32(page[32:36]),
		freelistCount:   be32(page[36:40]),
		schemaCookie:    be32(page[40:44]),
		versionValidFor: be32(page[92:96]),
		loaded:          true,
	}
	return nil
}

func (db *DB) writeHeaderState() error {
	page, err := db.pageCopy(1)
	if err != nil {
		return err
	}
	put32(page[24:28], db.hdr.changeCounter)
	put32(page[28:32], db.hdr.pages)
	put32(page[32:36], db.hdr.firstFreelist)
	put32(page[36:40], db.hdr.freelistCount)
	put32(page[40:44], db.hdr.schemaCookie)
	put32(page[92:96], db.hdr.versionValidFor)
	return db.writePage(1, page)
}

// writePage journals the original page the first time it is modified inside a
// transaction and then replaces it.
func (db *DB) writePage(number uint32, data []byte) error {
	if len(data) != db.p.h.PageSize {
		return fmt.Errorf("sqlite: page %d has %d bytes, want %d", number, len(data), db.p.h.PageSize)
	}
	if err := db.journalPage(number); err != nil {
		return err
	}
	if err := db.rememberPage(number); err != nil {
		return err
	}
	return db.p.writePage(number, data)
}

func (db *DB) beginWrite() error {
	if db.journal != nil {
		return nil
	}
	if err := db.lockFile(); err != nil {
		return err
	}
	if err := db.refresh(); err != nil {
		db.unlockFile()
		return err
	}
	if err := db.loadHeaderState(); err != nil {
		db.unlockFile()
		return err
	}
	journal, err := newJournal(db.path, db.p.h.PageSize, db.hdr.pages)
	if err != nil {
		db.unlockFile()
		return err
	}
	db.journal = journal
	return nil
}

func (db *DB) commitWrite() error {
	if db.journal == nil {
		return nil
	}
	db.savepoints = nil
	db.hdr.pages = db.p.pageCount()
	if db.hdr.pages == 0 {
		db.hdr.pages = 1
	}
	db.hdr.changeCounter++
	db.hdr.versionValidFor = db.hdr.changeCounter
	if err := db.writeHeaderState(); err != nil {
		_ = db.rollbackWrite()
		return err
	}
	if err := db.p.sync(); err != nil {
		_ = db.rollbackWrite()
		return err
	}
	journal := db.journal
	db.journal = nil
	db.hdr.loaded = false
	if err := journal.commit(); err != nil {
		db.unlockFile()
		return err
	}
	db.unlockFile()
	return nil
}

func (db *DB) rollbackWrite() error {
	if db.journal == nil {
		return nil
	}
	db.savepoints = nil
	journal := db.journal
	db.journal = nil
	db.hdr.loaded = false
	if err := journal.rollback(db.p); err != nil {
		db.unlockFile()
		return err
	}
	db.unlockFile()
	return db.reloadSchema()
}

// journalPage records the original contents of a page the first time it is
// modified in the current transaction.
func (db *DB) journalPage(number uint32) error {
	if db.journal == nil {
		return nil
	}
	if _, seen := db.journal.seen[number]; seen {
		return nil
	}
	original, err := db.p.page(number)
	if err != nil {
		return err
	}
	return db.journal.record(number, original)
}

// allocatePage returns a page number, reusing the freelist when possible.
func (db *DB) allocatePage() (uint32, error) {
	if err := db.loadHeaderState(); err != nil {
		return 0, err
	}
	if db.hdr.freelistCount == 0 || db.hdr.firstFreelist == 0 {
		blank := make([]byte, db.p.h.PageSize)
		return db.p.appendPage(blank)
	}
	trunk, err := db.pageCopy(db.hdr.firstFreelist)
	if err != nil {
		return 0, err
	}
	leaves := be32(trunk[4:8])
	if leaves > 0 {
		index := 8 + 4*(leaves-1)
		page := be32(trunk[index:])
		put32(trunk[4:8], leaves-1)
		if err := db.writePage(db.hdr.firstFreelist, trunk); err != nil {
			return 0, err
		}
		db.hdr.freelistCount--
		blank := make([]byte, db.p.h.PageSize)
		if err := db.writePage(page, blank); err != nil {
			return 0, err
		}
		return page, nil
	}
	reused := db.hdr.firstFreelist
	db.hdr.firstFreelist = be32(trunk[0:4])
	db.hdr.freelistCount--
	blank := make([]byte, db.p.h.PageSize)
	if err := db.writePage(reused, blank); err != nil {
		return 0, err
	}
	return reused, nil
}

// freePage adds a page to the freelist.
func (db *DB) freePage(number uint32) error {
	if number <= 1 {
		return nil
	}
	if err := db.loadHeaderState(); err != nil {
		return err
	}
	blank := make([]byte, db.p.h.PageSize)
	if db.hdr.firstFreelist == 0 {
		put32(blank[0:4], 0)
		put32(blank[4:8], 0)
		if err := db.writePage(number, blank); err != nil {
			return err
		}
		db.hdr.firstFreelist = number
		db.hdr.freelistCount++
		return nil
	}
	trunk, err := db.pageCopy(db.hdr.firstFreelist)
	if err != nil {
		return err
	}
	leaves := be32(trunk[4:8])
	maxLeaves := uint32(db.p.usableSize()/4 - 2)
	if leaves < maxLeaves {
		put32(trunk[8+4*leaves:], number)
		put32(trunk[4:8], leaves+1)
		if err := db.writePage(db.hdr.firstFreelist, trunk); err != nil {
			return err
		}
		db.hdr.freelistCount++
		return nil
	}
	put32(blank[0:4], db.hdr.firstFreelist)
	put32(blank[4:8], 0)
	if err := db.writePage(number, blank); err != nil {
		return err
	}
	db.hdr.firstFreelist = number
	db.hdr.freelistCount++
	return nil
}

// journal is a SQLite-compatible rollback journal: original pages are written
// to <database>-journal before they are modified, and the file is removed once
// the transaction commits.
type journal struct {
	file     *os.File
	path     string
	pageSize int
	nonce    uint32
	count    uint32
	dbPages  uint32
	seen     map[uint32]struct{}
}

func newJournal(databasePath string, pageSize int, dbPages uint32) (*journal, error) {
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	path := databasePath + "-journal"
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	header := make([]byte, journalHeaderSize)
	copy(header[0:8], journalMagic)
	binary.BigEndian.PutUint32(header[8:12], 0)
	binary.BigEndian.PutUint32(header[12:16], binary.BigEndian.Uint32(random[:]))
	binary.BigEndian.PutUint32(header[16:20], dbPages)
	binary.BigEndian.PutUint32(header[20:24], journalSectorSize)
	binary.BigEndian.PutUint32(header[24:28], uint32(pageSize))
	if _, err := file.Write(header); err != nil {
		file.Close()
		os.Remove(path)
		return nil, err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(path)
		return nil, err
	}
	return &journal{
		file:     file,
		path:     path,
		pageSize: pageSize,
		nonce:    binary.BigEndian.Uint32(header[12:16]),
		dbPages:  dbPages,
		seen:     make(map[uint32]struct{}),
	}, nil
}

func (j *journal) record(number uint32, page []byte) error {
	if _, ok := j.seen[number]; ok {
		return nil
	}
	j.seen[number] = struct{}{}
	record := make([]byte, 4+len(page)+4)
	binary.BigEndian.PutUint32(record[0:4], number)
	copy(record[4:], page)
	binary.BigEndian.PutUint32(record[4+len(page):], journalChecksum(page, j.nonce))
	if _, err := j.file.Write(record); err != nil {
		return err
	}
	j.count++
	return nil
}

func (j *journal) commit() error {
	if _, err := j.file.Seek(8, io.SeekStart); err != nil {
		j.file.Close()
		return err
	}
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], j.count)
	if _, err := j.file.Write(count[:]); err != nil {
		j.file.Close()
		return err
	}
	if err := j.file.Sync(); err != nil {
		j.file.Close()
		return err
	}
	if err := j.file.Close(); err != nil {
		return err
	}
	return os.Remove(j.path)
}

func (j *journal) rollback(p *pager) error {
	if _, err := j.file.Seek(journalHeaderSize, io.SeekStart); err != nil {
		return err
	}
	page := make([]byte, j.pageSize)
	var number [4]byte
	for {
		if _, err := io.ReadFull(j.file, number[:]); err != nil {
			break
		}
		pageNumber := binary.BigEndian.Uint32(number[:])
		if pageNumber == 0 {
			break
		}
		if _, err := io.ReadFull(j.file, page); err != nil {
			return err
		}
		var checksum [4]byte
		if _, err := io.ReadFull(j.file, checksum[:]); err != nil {
			return err
		}
		if err := p.writePage(pageNumber, page); err != nil {
			return err
		}
	}
	if err := p.truncate(j.dbPages); err != nil {
		return err
	}
	if err := p.sync(); err != nil {
		return err
	}
	if err := j.file.Close(); err != nil {
		return err
	}
	return os.Remove(j.path)
}

// journalChecksum matches SQLite's rollback journal checksum: the nonce plus
// every pageSize/200-th byte of the page.
func journalChecksum(page []byte, nonce uint32) uint32 {
	sum := nonce
	for i := int(nonce % 200); i < len(page); i += 200 {
		sum += uint32(page[i])
	}
	return sum
}

// recoverHotJournal replays a rollback journal left behind by a crash.
func recoverHotJournal(databasePath string) error {
	journalPath := databasePath + "-journal"
	journalFile, err := os.Open(journalPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer journalFile.Close()

	header := make([]byte, journalHeaderSize)
	if _, err := io.ReadFull(journalFile, header); err != nil {
		return nil // not a valid journal; leave it alone
	}
	if string(header[0:8]) != string(journalMagic) {
		return nil
	}
	count := binary.BigEndian.Uint32(header[8:12])
	dbPages := binary.BigEndian.Uint32(header[16:20])
	pageSize := int(binary.BigEndian.Uint32(header[24:28]))
	if pageSize < 512 || pageSize > 65536 {
		return nil
	}

	databaseFile, err := os.OpenFile(databasePath, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer databaseFile.Close()

	page := make([]byte, pageSize)
	var number [4]byte
	replayed := uint32(0)
	for count == 0 || replayed < count {
		if _, err := io.ReadFull(journalFile, number[:]); err != nil {
			break
		}
		pageNumber := binary.BigEndian.Uint32(number[:])
		if pageNumber == 0 {
			break
		}
		if _, err := io.ReadFull(journalFile, page); err != nil {
			break
		}
		var checksum [4]byte
		if _, err := io.ReadFull(journalFile, checksum[:]); err != nil {
			break
		}
		offset := int64(pageNumber-1) * int64(pageSize)
		if _, err := databaseFile.WriteAt(page, offset); err != nil {
			return err
		}
		replayed++
	}
	if dbPages > 0 {
		if err := databaseFile.Truncate(int64(dbPages) * int64(pageSize)); err != nil {
			return err
		}
	}
	if err := databaseFile.Sync(); err != nil {
		return err
	}
	if err := os.Remove(journalPath); err != nil {
		return err
	}
	return nil
}

func (db *DB) lockFile() error {
	if db.locked {
		return nil
	}
	if err := lockFD(db.p.file.Fd()); err != nil {
		return err
	}
	db.locked = true
	return nil
}

func (db *DB) lockFileShared() error {
	if db.locked {
		return nil
	}
	if err := lockSharedFD(db.p.file.Fd()); err != nil {
		return err
	}
	db.locked = true
	return nil
}

func (db *DB) unlockFile() {
	if !db.locked {
		return
	}
	_ = unlockFD(db.p.file.Fd())
	db.locked = false
}
