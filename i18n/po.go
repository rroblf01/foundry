package i18n

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// WritePO writes the catalog in gettext PO format. Comments and obsolete
// entries are not preserved because Catalog is a runtime representation.
func (c *Catalog) WritePO(w io.Writer) error {
	if c == nil {
		return fmt.Errorf("i18n: nil catalog")
	}
	var builder strings.Builder
	for _, comment := range c.HeaderComments {
		builder.WriteString(comment)
		builder.WriteByte('\n')
	}
	builder.WriteString("msgid \"\"\nmsgstr \"\"\n")
	header := c.Header
	if header == "" {
		header = "Content-Type: text/plain; charset=UTF-8\nLanguage: " + c.Locale + "\n"
	}
	for _, line := range strings.Split(strings.TrimSuffix(header, "\n"), "\n") {
		builder.WriteString(poQuote(line + "\n"))
		builder.WriteByte('\n')
	}
	keys := make([]string, 0, len(c.Messages))
	for key := range c.Messages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		writePOEntry(&builder, c.Messages[key], false)
	}
	obsoleteKeys := make([]string, 0, len(c.Obsolete))
	for key := range c.Obsolete {
		obsoleteKeys = append(obsoleteKeys, key)
	}
	sort.Strings(obsoleteKeys)
	for _, key := range obsoleteKeys {
		writePOEntry(&builder, c.Obsolete[key], true)
	}
	_, err := io.WriteString(w, builder.String())
	return err
}

func writePOEntry(builder *strings.Builder, entry Translation, obsolete bool) {
	if entry.ID == "" {
		return
	}
	builder.WriteByte('\n')
	prefix := ""
	if obsolete {
		prefix = "#~ "
	}
	for _, comment := range entry.Comments {
		if obsolete {
			builder.WriteString("#~ ")
		}
		builder.WriteString(comment)
		builder.WriteByte('\n')
	}
	flags := append([]string(nil), entry.Flags...)
	if entry.Fuzzy {
		flags = append([]string{"fuzzy"}, flags...)
	}
	if len(flags) > 0 {
		if obsolete {
			builder.WriteString("#~ ")
		}
		builder.WriteString("#, ")
		builder.WriteString(strings.Join(flags, ", "))
		builder.WriteByte('\n')
	}
	if entry.Context != "" {
		fmt.Fprintf(builder, "%smsgctxt %s\n", prefix, poQuote(entry.Context))
	}
	fmt.Fprintf(builder, "%smsgid %s\n", prefix, poQuote(entry.ID))
	if entry.Plural != "" {
		fmt.Fprintf(builder, "%smsgid_plural %s\n", prefix, poQuote(entry.Plural))
		count := len(entry.Strings)
		if count < 2 {
			count = 2
		}
		for index := 0; index < count; index++ {
			value := ""
			if index < len(entry.Strings) {
				value = entry.Strings[index]
			}
			fmt.Fprintf(builder, "%smsgstr[%d] %s\n", prefix, index, poQuote(value))
		}
		return
	}
	value := ""
	if len(entry.Strings) > 0 {
		value = entry.Strings[0]
	}
	fmt.Fprintf(builder, "%smsgstr %s\n", prefix, poQuote(value))
}

// WritePOFile writes the catalog to path atomically.
func (c *Catalog) WritePOFile(path string) error {
	temp := path + ".tmp"
	file, err := os.Create(temp)
	if err != nil {
		return err
	}
	if err := c.WritePO(file); err != nil {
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

func poQuote(value string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '"':
			builder.WriteString(`\"`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if r < 0x20 {
				builder.WriteString(`\x`)
				builder.WriteString(fmt.Sprintf("%02x", r))
			} else {
				builder.WriteRune(r)
			}
		}
	}
	builder.WriteByte('"')
	return builder.String()
}
