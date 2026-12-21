package sqlite

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
)

// pager reads pages from an open database file. It validates every access
// against the real file size, which is authoritative even when the page count
// stored in the header is stale.
type pager struct {
	mu            sync.Mutex
	file          *os.File
	size          int64
	h             header
	cache         map[uint32][]byte
	generation    atomic.Uint64
	changeCounter uint32
	modTimeNano   int64
}

func openPager(path string) (*pager, error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if info.Size() < headerSize {
		file.Close()
		return nil, fmt.Errorf("%w: %s is too small", ErrInvalidFormat, path)
	}
	buffer := make([]byte, headerSize)
	if _, err := file.ReadAt(buffer, 0); err != nil {
		file.Close()
		return nil, err
	}
	h, err := parseHeader(buffer)
	if err != nil {
		file.Close()
		return nil, err
	}
	return &pager{
		file:          file,
		size:          info.Size(),
		h:             h,
		cache:         make(map[uint32][]byte),
		changeCounter: be32(buffer[24:28]),
		modTimeNano:   info.ModTime().UnixNano(),
	}, nil
}

func (p *pager) pageCount() uint32 {
	return uint32(p.size / int64(p.h.PageSize))
}

func (p *pager) usableSize() int {
	return p.h.PageSize - p.h.Reserved
}

// page returns the contents of a 1-based page.
func (p *pager) page(number uint32) ([]byte, error) {
	if number == 0 {
		return nil, fmt.Errorf("%w: page 0 does not exist", ErrCorrupt)
	}
	p.mu.Lock()
	if cached, ok := p.cache[number]; ok {
		p.mu.Unlock()
		return cached, nil
	}
	p.mu.Unlock()

	if number > p.pageCount() {
		return nil, fmt.Errorf("%w: page %d is beyond the end of the file", ErrCorrupt, number)
	}
	buffer := make([]byte, p.h.PageSize)
	offset := int64(number-1) * int64(p.h.PageSize)
	if _, err := p.file.ReadAt(buffer, offset); err != nil {
		return nil, fmt.Errorf("%w: read page %d: %v", ErrCorrupt, number, err)
	}
	p.mu.Lock()
	if len(p.cache) < 1024 {
		p.cache[number] = buffer
	}
	p.mu.Unlock()
	return buffer, nil
}

// refresh checks whether another connection changed the database file and
// reloads the header and cache when it did. It reports whether a change was
// observed.
func (p *pager) refresh() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	info, err := p.file.Stat()
	if err != nil {
		return false, err
	}
	if info.Size() < headerSize {
		return false, fmt.Errorf("%w: database file is too small", ErrInvalidFormat)
	}
	if info.Size() == p.size && info.ModTime().UnixNano() == p.modTimeNano {
		return false, nil
	}
	p.size = info.Size()
	buffer := make([]byte, headerSize)
	if _, err := p.file.ReadAt(buffer, 0); err != nil {
		return false, err
	}
	h, err := parseHeader(buffer)
	if err != nil {
		return false, err
	}
	counter := be32(buffer[24:28])
	if counter == p.changeCounter && h.PageSize == p.h.PageSize && h.Reserved == p.h.Reserved {
		p.modTimeNano = info.ModTime().UnixNano()
		return false, nil
	}
	p.h = h
	p.modTimeNano = info.ModTime().UnixNano()
	p.changeCounter = counter
	p.cache = make(map[uint32][]byte)
	p.generation.Add(1)
	return true, nil
}

// writePage replaces a page and updates the in-memory cache.
func (p *pager) writePage(number uint32, data []byte) error {
	if number == 0 {
		return fmt.Errorf("%w: page 0 does not exist", ErrCorrupt)
	}
	if len(data) != p.h.PageSize {
		return fmt.Errorf("%w: page %d has %d bytes, want %d", ErrCorrupt, number, len(data), p.h.PageSize)
	}
	offset := int64(number-1) * int64(p.h.PageSize)
	if _, err := p.file.WriteAt(data, offset); err != nil {
		return err
	}
	if end := offset + int64(len(data)); end > p.size {
		p.size = end
	}
	p.mu.Lock()
	if number == 1 && len(data) >= 28 {
		p.changeCounter = be32(data[24:28])
	}
	p.cache[number] = append([]byte(nil), data...)
	p.mu.Unlock()
	p.generation.Add(1)
	return nil
}

// appendPage adds a page at the end of the file and returns its number.
func (p *pager) appendPage(data []byte) (uint32, error) {
	number := p.pageCount() + 1
	if err := p.writePage(number, data); err != nil {
		return 0, err
	}
	return number, nil
}

func (p *pager) sync() error {
	return p.file.Sync()
}

func (p *pager) truncate(pages uint32) error {
	if pages == 0 {
		pages = 1
	}
	size := int64(pages) * int64(p.h.PageSize)
	if err := p.file.Truncate(size); err != nil {
		return err
	}
	p.size = size
	p.mu.Lock()
	p.cache = make(map[uint32][]byte)
	p.mu.Unlock()
	p.generation.Add(1)
	return nil
}

func (p *pager) close() error {
	p.mu.Lock()
	p.cache = nil
	p.mu.Unlock()
	return p.file.Close()
}
