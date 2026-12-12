package sqlite

import (
	"encoding/binary"
	"fmt"
	"os"
)

const (
	walHeaderSize = 32
	walFrameSize  = 24
)

// replayWAL checkpoints a valid write-ahead log into the database file and
// removes it. Invalid or empty WAL files are reported as ErrWAL.
func replayWAL(path string) error {
	walPath := path + "-wal"
	data, err := os.ReadFile(walPath)
	if err != nil {
		return nil
	}
	if len(data) < walHeaderSize {
		return fmt.Errorf("%w: %s", ErrWAL, walPath)
	}
	magic := binary.BigEndian.Uint32(data[0:4])
	if magic != 0x377f0682 && magic != 0x377f0683 {
		return fmt.Errorf("%w: %s has an invalid magic", ErrWAL, walPath)
	}
	bigEndian := magic&1 == 1
	pageSize := int(binary.BigEndian.Uint32(data[8:12]))
	if pageSize == 1 {
		pageSize = 65536
	}
	if pageSize < 512 || pageSize&(pageSize-1) != 0 {
		return fmt.Errorf("%w: %s has an invalid page size", ErrWAL, walPath)
	}
	salt1 := binary.BigEndian.Uint32(data[16:20])
	salt2 := binary.BigEndian.Uint32(data[20:24])
	headerSum1 := binary.BigEndian.Uint32(data[24:28])
	headerSum2 := binary.BigEndian.Uint32(data[28:32])
	if s1, s2 := walChecksum(data[:24], 0, 0, bigEndian); s1 != headerSum1 || s2 != headerSum2 {
		return fmt.Errorf("%w: %s has an invalid header checksum", ErrWAL, walPath)
	}

	dbFile, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer dbFile.Close()
	dbHeader := make([]byte, 100)
	if _, err := dbFile.ReadAt(dbHeader, 0); err != nil {
		return fmt.Errorf("%w: read database header: %v", ErrInvalidFormat, err)
	}
	dbPageSize := int(binary.BigEndian.Uint16(dbHeader[16:18]))
	if dbPageSize == 1 {
		dbPageSize = 65536
	}
	if dbPageSize != pageSize {
		return fmt.Errorf("%w: WAL page size %d does not match database page size %d", ErrWAL, pageSize, dbPageSize)
	}

	pending := make(map[uint32][]byte)
	committed := make(map[uint32][]byte)
	committedPages := uint32(0)
	s1, s2 := headerSum1, headerSum2
	frameSize := walFrameSize + pageSize
	for offset := walHeaderSize; offset+frameSize <= len(data); offset += frameSize {
		frame := data[offset : offset+frameSize]
		pageNumber := binary.BigEndian.Uint32(frame[0:4])
		dbSize := binary.BigEndian.Uint32(frame[4:8])
		if pageNumber == 0 {
			break
		}
		if binary.BigEndian.Uint32(frame[8:12]) != salt1 || binary.BigEndian.Uint32(frame[12:16]) != salt2 {
			break
		}
		frameSum1 := binary.BigEndian.Uint32(frame[16:20])
		frameSum2 := binary.BigEndian.Uint32(frame[20:24])
		expected1, expected2 := walChecksum(frame[:8], s1, s2, bigEndian)
		expected1, expected2 = walChecksum(frame[walFrameSize:], expected1, expected2, bigEndian)
		if expected1 != frameSum1 || expected2 != frameSum2 {
			break
		}
		s1, s2 = expected1, expected2
		pending[pageNumber] = append([]byte(nil), frame[walFrameSize:]...)
		if dbSize > 0 {
			for number, page := range pending {
				committed[number] = page
			}
			pending = make(map[uint32][]byte)
			committedPages = dbSize
		}
	}
	if committedPages == 0 && len(committed) == 0 {
		// No committed transaction: discarding the WAL is safe.
		_ = os.Remove(walPath)
		_ = os.Remove(walPath + "-shm")
		return nil
	}
	for number, page := range committed {
		offset := int64(number-1) * int64(pageSize)
		if _, err := dbFile.WriteAt(page, offset); err != nil {
			return err
		}
	}
	if committedPages == 0 {
		committedPages = uint32(len(committed))
	}
	if page, ok := committed[1]; ok {
		if len(page) >= 20 {
			page[18] = 1
			page[19] = 1
			if _, err := dbFile.WriteAt(page, 0); err != nil {
				return err
			}
		}
	} else if len(dbHeader) >= 20 {
		dbHeader[18] = 1
		dbHeader[19] = 1
		if _, err := dbFile.WriteAt(dbHeader, 0); err != nil {
			return err
		}
	}
	if err := dbFile.Truncate(int64(committedPages) * int64(pageSize)); err != nil {
		return err
	}
	if err := dbFile.Sync(); err != nil {
		return err
	}
	if err := os.Remove(walPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(walPath + "-shm")
	return nil
}

func walChecksum(data []byte, s1, s2 uint32, bigEndian bool) (uint32, uint32) {
	read := binary.LittleEndian.Uint32
	if bigEndian {
		read = binary.BigEndian.Uint32
	}
	for i := 0; i+8 <= len(data); i += 8 {
		s1 += read(data[i:i+4]) + s2
		s2 += read(data[i+4:i+8]) + s1
	}
	return s1, s2
}
