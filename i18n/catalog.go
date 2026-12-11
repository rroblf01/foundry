// Package i18n implements gettext-style translation catalogs, locale
// negotiation middleware and context-aware translation helpers.
package i18n

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Translation is one catalog entry.
type Translation struct {
	Context  string
	ID       string
	Plural   string
	Strings  []string
	Comments []string
	Flags    []string
	Fuzzy    bool
}

// Catalog holds the translations of one locale. Fuzzy entries stay in
// Messages for round-tripping but are ignored by the translation helpers.
// Obsolete entries are preserved separately.
type Catalog struct {
	Locale         string
	Messages       map[string]Translation
	Obsolete       map[string]Translation
	Header         string
	HeaderComments []string
}

// NewCatalog returns an empty catalog.
func NewCatalog(locale string) *Catalog {
	return &Catalog{
		Locale:   locale,
		Messages: make(map[string]Translation),
		Obsolete: make(map[string]Translation),
	}
}

// LoadPO reads a gettext .po file into a catalog.
func LoadPO(locale string, reader io.Reader) (*Catalog, error) {
	catalog := NewCatalog(locale)
	scanner := bufio.NewScanner(reader)
	var (
		entry      Translation
		field      string
		pluralIdx  int
		hasEntry   bool
		obsolete   bool
		comments   []string
		headerText string
	)
	flush := func() {
		if !hasEntry {
			comments = nil
			entry = Translation{}
			field = ""
			pluralIdx = 0
			obsolete = false
			return
		}
		entry.Comments = append([]string(nil), comments...)
		if entry.ID == "" {
			if !obsolete {
				headerText = strings.Join(entry.Strings, "")
				catalog.Header = headerText
				catalog.HeaderComments = append([]string(nil), comments...)
			}
		} else {
			key := entry.ID
			if entry.Context != "" {
				key = entry.Context + "\x04" + entry.ID
			}
			if obsolete {
				catalog.Obsolete[key] = entry
			} else {
				catalog.Messages[key] = entry
			}
		}
		entry = Translation{}
		field = ""
		pluralIdx = 0
		hasEntry = false
		obsolete = false
		comments = nil
	}
	handleField := func(line string) error {
		switch {
		case strings.HasPrefix(line, "msgctxt "):
			value, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgctxt ")))
			if err != nil {
				return err
			}
			entry.Context = value
			hasEntry = true
			field = "msgctxt"
		case strings.HasPrefix(line, "msgid_plural "):
			value, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgid_plural ")))
			if err != nil {
				return err
			}
			entry.Plural = value
			field = "msgid_plural"
		case strings.HasPrefix(line, "msgid "):
			value, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgid ")))
			if err != nil {
				return err
			}
			entry.ID = value
			hasEntry = true
			field = "msgid"
		case strings.HasPrefix(line, "msgstr["):
			close := strings.IndexByte(line, ']')
			if close < 0 {
				return fmt.Errorf("i18n: malformed plural msgstr %q", line)
			}
			index, err := strconv.Atoi(line[len("msgstr["):close])
			if err != nil || index < 0 {
				return fmt.Errorf("i18n: malformed plural index %q", line)
			}
			value, err := poString(strings.TrimSpace(line[close+1:]))
			if err != nil {
				return err
			}
			for len(entry.Strings) <= index {
				entry.Strings = append(entry.Strings, "")
			}
			entry.Strings[index] = value
			pluralIdx = index
			field = "msgstr_plural"
		case strings.HasPrefix(line, "msgstr "):
			value, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgstr ")))
			if err != nil {
				return err
			}
			entry.Strings = []string{value}
			field = "msgstr"
		case strings.HasPrefix(line, "\""):
			value, err := poString(line)
			if err != nil {
				return err
			}
			switch field {
			case "msgctxt":
				entry.Context += value
			case "msgid":
				entry.ID += value
			case "msgid_plural":
				entry.Plural += value
			case "msgstr":
				if len(entry.Strings) == 0 {
					entry.Strings = []string{""}
				}
				entry.Strings[0] += value
			case "msgstr_plural":
				entry.Strings[pluralIdx] += value
			}
		}
		return nil
	}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "#~") {
			obsolete = true
			content := strings.TrimSpace(strings.TrimPrefix(line, "#~"))
			if content == "" {
				continue
			}
			if strings.HasPrefix(content, "#,") {
				entry.Flags, entry.Fuzzy = parsePOFlags(strings.TrimPrefix(content, "#,"), entry.Flags, entry.Fuzzy)
				continue
			}
			if strings.HasPrefix(content, "#") {
				comments = append(comments, content)
				continue
			}
			if err := handleField(content); err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.HasPrefix(line, "#,") {
				entry.Flags, entry.Fuzzy = parsePOFlags(strings.TrimPrefix(line, "#,"), entry.Flags, entry.Fuzzy)
				continue
			}
			comments = append(comments, line)
			continue
		}
		if err := handleField(line); err != nil {
			return nil, err
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	flush()
	return catalog, nil
}

func parsePOFlags(raw string, existing []string, fuzzy bool) ([]string, bool) {
	for _, flag := range strings.Split(raw, ",") {
		flag = strings.TrimSpace(flag)
		if flag == "" {
			continue
		}
		if flag == "fuzzy" {
			fuzzy = true
			continue
		}
		existing = append(existing, flag)
	}
	return existing, fuzzy
}

// LoadPOFile reads a .po file.
func LoadPOFile(locale, path string) (*Catalog, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return LoadPO(locale, file)
}

func poString(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", fmt.Errorf("i18n: expected quoted PO string, got %q", raw)
	}
	value, err := strconv.Unquote(raw)
	if err != nil {
		return "", fmt.Errorf("i18n: invalid PO string %q: %w", raw, err)
	}
	return value, nil
}

// Gettext returns the singular translation or the catalog key.
func (c *Catalog) Gettext(msgid string) string {
	if c == nil {
		return msgid
	}
	entry, ok := c.Messages[msgid]
	if !ok || entry.Fuzzy || len(entry.Strings) == 0 || entry.Strings[0] == "" {
		return msgid
	}
	return entry.Strings[0]
}

// GettextContext returns a translation with a message context.
func (c *Catalog) GettextContext(context, msgid string) string {
	if c == nil {
		return msgid
	}
	entry, ok := c.Messages[context+"\x04"+msgid]
	if !ok || entry.Fuzzy || len(entry.Strings) == 0 || entry.Strings[0] == "" {
		return msgid
	}
	return entry.Strings[0]
}

// NGettext returns a plural translation.
func (c *Catalog) NGettext(msgid, plural string, n int) string {
	if c == nil {
		if n == 1 {
			return msgid
		}
		return plural
	}
	entry, ok := c.Messages[msgid]
	if !ok || entry.Fuzzy || len(entry.Strings) == 0 {
		if n == 1 {
			return msgid
		}
		return plural
	}
	if len(entry.Strings) == 1 {
		return entry.Strings[0]
	}
	index := pluralIndex(c.Locale, n)
	if index >= len(entry.Strings) {
		index = len(entry.Strings) - 1
	}
	if index < 0 {
		index = 0
	}
	if entry.Strings[index] == "" {
		if n == 1 {
			return msgid
		}
		return plural
	}
	return entry.Strings[index]
}

// Bundle holds catalogs by locale.
type Bundle struct {
	DefaultLocale string

	mu       sync.RWMutex
	catalogs map[string]*Catalog
}

// NewBundle creates an empty bundle.
func NewBundle(defaultLocale string) *Bundle {
	return &Bundle{DefaultLocale: defaultLocale, catalogs: make(map[string]*Catalog)}
}

// Add registers a catalog.
func (b *Bundle) Add(catalog *Catalog) {
	if b == nil || catalog == nil {
		return
	}
	b.mu.Lock()
	b.catalogs[strings.ToLower(catalog.Locale)] = catalog
	b.mu.Unlock()
}

// LoadPO parses and registers a catalog.
func (b *Bundle) LoadPO(locale string, reader io.Reader) error {
	catalog, err := LoadPO(locale, reader)
	if err != nil {
		return err
	}
	b.Add(catalog)
	return nil
}

// LoadPOFile parses and registers a .po file.
func (b *Bundle) LoadPOFile(locale, path string) error {
	catalog, err := LoadPOFile(locale, path)
	if err != nil {
		return err
	}
	b.Add(catalog)
	return nil
}

// LoadMO parses and registers a compiled catalog.
func (b *Bundle) LoadMO(locale string, reader io.Reader) error {
	catalog, err := LoadMO(locale, reader)
	if err != nil {
		return err
	}
	b.Add(catalog)
	return nil
}

// LoadMOFile parses and registers a .mo file.
func (b *Bundle) LoadMOFile(locale, path string) error {
	catalog, err := LoadMOFile(locale, path)
	if err != nil {
		return err
	}
	b.Add(catalog)
	return nil
}

// Catalog returns the catalog for locale, falling back to its base language.
func (b *Bundle) Catalog(locale string) *Catalog {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	locale = strings.ToLower(strings.TrimSpace(locale))
	if catalog, ok := b.catalogs[locale]; ok {
		return catalog
	}
	if index := strings.IndexAny(locale, "-_"); index > 0 {
		if catalog, ok := b.catalogs[locale[:index]]; ok {
			return catalog
		}
	}
	return b.catalogs[strings.ToLower(b.DefaultLocale)]
}

// HasLocale reports whether a catalog exists for locale or its base language.
func (b *Bundle) HasLocale(locale string) bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	locale = strings.ToLower(strings.TrimSpace(locale))
	if _, ok := b.catalogs[locale]; ok {
		return true
	}
	if index := strings.IndexAny(locale, "-_"); index > 0 {
		_, ok := b.catalogs[locale[:index]]
		return ok
	}
	return false
}

// Translate translates msgid, falling back to the default locale then msgid.
func (b *Bundle) Translate(locale, msgid string) string {
	if catalog := b.Catalog(locale); catalog != nil {
		if translated := catalog.Gettext(msgid); translated != msgid {
			return translated
		}
	}
	if catalog := b.Catalog(b.DefaultLocale); catalog != nil {
		return catalog.Gettext(msgid)
	}
	return msgid
}

// TranslateContext translates msgid with a message context.
func (b *Bundle) TranslateContext(locale, context, msgid string) string {
	if catalog := b.Catalog(locale); catalog != nil {
		if translated := catalog.GettextContext(context, msgid); translated != msgid {
			return translated
		}
	}
	if catalog := b.Catalog(b.DefaultLocale); catalog != nil {
		return catalog.GettextContext(context, msgid)
	}
	return msgid
}

// NTranslate translates a plural message.
func (b *Bundle) NTranslate(locale, msgid, plural string, n int) string {
	if catalog := b.Catalog(locale); catalog != nil {
		return catalog.NGettext(msgid, plural, n)
	}
	if n == 1 {
		return msgid
	}
	return plural
}
