package sqlite

import (
	"fmt"
	"os"
	"sync"
)

// pager reads pages from an open database file. It validates every access
// against the real file size, which is authoritative even when the page count
// stored in the header is stale.
type pager struct {
	mu    sync.Mutex
	file  *os.File
	size  int64
	h     header
	cache map[uint32][]byte
}

func openPager(path string) (*pager, error) {
	file, err := os.Open(path)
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
		file:  file,
		size:  info.Size(),
		h:     h,
		cache: make(map[uint32][]byte),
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

func (p *pager) close() error {
	p.mu.Lock()
	p.cache = nil
	p.mu.Unlock()
	return p.file.Close()
}
