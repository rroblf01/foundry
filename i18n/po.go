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
	keys := make([]string, 0, len(c.Messages))
	for key := range c.Messages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	builder.WriteString("msgid \"\"\nmsgstr \"\"\n")
	builder.WriteString("\"Content-Type: text/plain; charset=UTF-8\\n\"\n")
	fmt.Fprintf(&builder, "\"Language: %s\\n\"\n", strings.ReplaceAll(c.Locale, "\"", `\"`))
	for _, key := range keys {
		entry := c.Messages[key]
		if entry.ID == "" {
			continue
		}
		builder.WriteString("\n")
		if entry.Context != "" {
			fmt.Fprintf(&builder, "msgctxt %s\n", poQuote(entry.Context))
		}
		fmt.Fprintf(&builder, "msgid %s\n", poQuote(entry.ID))
		if entry.Plural != "" {
			fmt.Fprintf(&builder, "msgid_plural %s\n", poQuote(entry.Plural))
			count := len(entry.Strings)
			if count < 2 {
				count = 2
			}
			for index := 0; index < count; index++ {
				value := ""
				if index < len(entry.Strings) {
					value = entry.Strings[index]
				}
				fmt.Fprintf(&builder, "msgstr[%d] %s\n", index, poQuote(value))
			}
			continue
		}
		value := ""
		if len(entry.Strings) > 0 {
			value = entry.Strings[0]
		}
		fmt.Fprintf(&builder, "msgstr %s\n", poQuote(value))
	}
	_, err := io.WriteString(w, builder.String())
	return err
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
