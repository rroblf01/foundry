package i18n

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const (
	moMagicLE = 0x950412de
	moMagicBE = 0xde120495
)

// WriteMO writes the catalog in GNU MO format.
func (c *Catalog) WriteMO(w io.Writer) error {
	if c == nil {
		return fmt.Errorf("i18n: nil catalog")
	}
	type entry struct {
		original    string
		translation string
	}
	header := c.Header
	if header == "" {
		header = "Content-Type: text/plain; charset=UTF-8\n" +
			"Language: " + c.Locale + "\n"
	}
	entries := []entry{{original: "", translation: header}}
	for _, translation := range c.Messages {
		if translation.ID == "" || translation.Fuzzy {
			continue
		}
		original := translation.ID
		if translation.Context != "" {
			original = translation.Context + "\x04" + original
		}
		if translation.Plural != "" {
			original += "\x00" + translation.Plural
		}
		entries = append(entries, entry{
			original:    original,
			translation: strings.Join(translation.Strings, "\x00"),
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].original < entries[j].original })

	count := uint32(len(entries))
	originalTable := uint32(28)
	translationTable := originalTable + count*8
	dataOffset := translationTable + count*8

	var buffer strings.Builder
	writeUint32 := func(value uint32) {
		var raw [4]byte
		binary.LittleEndian.PutUint32(raw[:], value)
		buffer.Write(raw[:])
	}
	writeUint32(moMagicLE)
	writeUint32(0)
	writeUint32(count)
	writeUint32(originalTable)
	writeUint32(translationTable)
	writeUint32(0)
	writeUint32(0)

	originalOffsets := make([]uint32, count)
	translationOffsets := make([]uint32, count)
	offset := dataOffset
	for i, item := range entries {
		originalOffsets[i] = offset
		offset += uint32(len(item.original)) + 1
	}
	for i, item := range entries {
		translationOffsets[i] = offset
		offset += uint32(len(item.translation)) + 1
	}
	for i, item := range entries {
		writeUint32(uint32(len(item.original)))
		writeUint32(originalOffsets[i])
	}
	for i, item := range entries {
		writeUint32(uint32(len(item.translation)))
		writeUint32(translationOffsets[i])
	}
	for _, item := range entries {
		buffer.WriteString(item.original)
		buffer.WriteByte(0)
	}
	for _, item := range entries {
		buffer.WriteString(item.translation)
		buffer.WriteByte(0)
	}
	_, err := io.WriteString(w, buffer.String())
	return err
}

// LoadMO reads a GNU MO catalog.
func LoadMO(locale string, reader io.Reader) (*Catalog, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if len(data) < 28 {
		return nil, fmt.Errorf("i18n: MO file is too short")
	}
	var order binary.ByteOrder = binary.LittleEndian
	magic := order.Uint32(data[0:4])
	switch magic {
	case moMagicLE:
	case moMagicBE:
		order = binary.BigEndian
	default:
		return nil, fmt.Errorf("i18n: invalid MO magic 0x%08x", magic)
	}
	readUint32 := func(offset int) (uint32, error) {
		if offset < 0 || offset+4 > len(data) {
			return 0, fmt.Errorf("i18n: truncated MO header")
		}
		return order.Uint32(data[offset : offset+4]), nil
	}
	count, err := readUint32(8)
	if err != nil {
		return nil, err
	}
	originalTable, err := readUint32(12)
	if err != nil {
		return nil, err
	}
	translationTable, err := readUint32(16)
	if err != nil {
		return nil, err
	}
	if uint64(originalTable)+uint64(count)*8 > uint64(len(data)) ||
		uint64(translationTable)+uint64(count)*8 > uint64(len(data)) {
		return nil, fmt.Errorf("i18n: MO string tables exceed the file")
	}
	readString := func(length, offset uint32) (string, error) {
		end := uint64(offset) + uint64(length)
		if end > uint64(len(data)) {
			return "", fmt.Errorf("i18n: MO string exceeds the file")
		}
		return string(data[offset:end]), nil
	}
	catalog := NewCatalog(locale)
	for i := uint32(0); i < count; i++ {
		originalLength, err := readUint32(int(originalTable + i*8))
		if err != nil {
			return nil, err
		}
		originalOffset, err := readUint32(int(originalTable + i*8 + 4))
		if err != nil {
			return nil, err
		}
		translationLength, err := readUint32(int(translationTable + i*8))
		if err != nil {
			return nil, err
		}
		translationOffset, err := readUint32(int(translationTable + i*8 + 4))
		if err != nil {
			return nil, err
		}
		original, err := readString(originalLength, originalOffset)
		if err != nil {
			return nil, err
		}
		if original == "" {
			continue
		}
		translation, err := readString(translationLength, translationOffset)
		if err != nil {
			return nil, err
		}
		msgID, plural, _ := strings.Cut(original, "\x00")
		context := ""
		if index := strings.IndexByte(msgID, '\x04'); index >= 0 {
			context = msgID[:index]
			msgID = msgID[index+1:]
		}
		key := msgID
		if context != "" {
			key = context + "\x04" + msgID
		}
		catalog.Messages[key] = Translation{
			Context: context,
			ID:      msgID,
			Plural:  plural,
			Strings: strings.Split(translation, "\x00"),
		}
	}
	return catalog, nil
}

// LoadMOFile reads a GNU MO file.
func LoadMOFile(locale, path string) (*Catalog, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return LoadMO(locale, file)
}

// WriteMOFile writes the catalog to path atomically.
func (c *Catalog) WriteMOFile(path string) error {
	temp := path + ".tmp"
	file, err := os.Create(temp)
	if err != nil {
		return err
	}
	if err := c.WriteMO(file); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return os.Rename(temp, path)
}
