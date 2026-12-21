package sqlite

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

const ftsConfigMarker = "/*foundry-fts5:"

type ftsTokenizer struct {
	base             string // unicode61 or ascii
	porter           bool
	removeDiacritics int
	tokenChars       map[rune]bool
	separators       map[rune]bool
}

func defaultFTSTokenizer() ftsTokenizer {
	return ftsTokenizer{base: "unicode61", removeDiacritics: 1}
}

type ftsSpan struct {
	term       string
	start, end int
}

func (t ftsTokenizer) tokenize(text string) []string {
	spans := t.spans(text)
	terms := make([]string, len(spans))
	for i, span := range spans {
		terms[i] = span.term
	}
	return terms
}

func (t ftsTokenizer) spans(text string) []ftsSpan {
	var out []ftsSpan
	var builder strings.Builder
	start := -1
	flush := func(end int) {
		if builder.Len() == 0 {
			start = -1
			return
		}
		term := builder.String()
		out = append(out, ftsSpan{term: term, start: start, end: end})
		builder.Reset()
		start = -1
	}
	last := 0
	for index, r := range text {
		last = index + len(string(r))
		if t.separators[r] {
			flush(index)
			continue
		}
		if (t.base == "ascii" && r > 127) || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && !t.tokenChars[r] && unicode.IsSpace(r)) {
			flush(index)
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !t.tokenChars[r] && t.base != "ascii" {
			flush(index)
			continue
		}
		if t.base == "ascii" && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || t.tokenChars[r]) {
			flush(index)
			continue
		}
		if start < 0 {
			start = index
		}
		r = unicode.ToLower(r)
		if t.base == "unicode61" && t.removeDiacritics > 0 {
			r = foldDiacritic(r)
			if t.removeDiacritics > 1 {
				r = unicode.ToLower(r)
			}
		}
		if r == unicode.ReplacementChar || unicode.Is(unicode.Mn, r) {
			continue
		}
		builder.WriteRune(r)
	}
	flush(last)
	if t.porter {
		for i := range out {
			out[i].term = porterStem(out[i].term)
		}
	}
	return out
}

var diacriticMap = map[rune]rune{
	'à': 'a', 'á': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'å': 'a', 'ā': 'a', 'ă': 'a', 'ą': 'a',
	'À': 'A', 'Á': 'A', 'Â': 'A', 'Ã': 'A', 'Ä': 'A', 'Å': 'A', 'Ā': 'A', 'Ă': 'A', 'Ą': 'A',
	'ç': 'c', 'ć': 'c', 'ĉ': 'c', 'ċ': 'c', 'č': 'c', 'Ç': 'C', 'Ć': 'C', 'Ĉ': 'C', 'Ċ': 'C', 'Č': 'C',
	'ď': 'd', 'đ': 'd', 'Ď': 'D', 'Đ': 'D',
	'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e', 'ē': 'e', 'ĕ': 'e', 'ė': 'e', 'ę': 'e', 'ě': 'e',
	'È': 'E', 'É': 'E', 'Ê': 'E', 'Ë': 'E', 'Ē': 'E', 'Ĕ': 'E', 'Ė': 'E', 'Ę': 'E', 'Ě': 'E',
	'ğ': 'g', 'ĝ': 'g', 'ġ': 'g', 'ģ': 'g', 'Ğ': 'G', 'Ĝ': 'G', 'Ġ': 'G', 'Ģ': 'G',
	'ĥ': 'h', 'ħ': 'h', 'Ĥ': 'H', 'Ħ': 'H',
	'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i', 'ĩ': 'i', 'ī': 'i', 'ĭ': 'i', 'į': 'i', 'ı': 'i',
	'Ì': 'I', 'Í': 'I', 'Î': 'I', 'Ï': 'I', 'Ĩ': 'I', 'Ī': 'I', 'Ĭ': 'I', 'Į': 'I', 'İ': 'I',
	'ĵ': 'j', 'Ĵ': 'J',
	'ķ': 'k', 'Ķ': 'K',
	'ĺ': 'l', 'ļ': 'l', 'ľ': 'l', 'ŀ': 'l', 'ł': 'l', 'Ĺ': 'L', 'Ļ': 'L', 'Ľ': 'L', 'Ŀ': 'L', 'Ł': 'L',
	'ñ': 'n', 'ń': 'n', 'ņ': 'n', 'ň': 'n', 'Ñ': 'N', 'Ń': 'N', 'Ņ': 'N', 'Ň': 'N',
	'ò': 'o', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o', 'ø': 'o', 'ō': 'o', 'ŏ': 'o', 'ő': 'o',
	'Ò': 'O', 'Ó': 'O', 'Ô': 'O', 'Õ': 'O', 'Ö': 'O', 'Ø': 'O', 'Ō': 'O', 'Ŏ': 'O', 'Ő': 'O',
	'ŕ': 'r', 'ŗ': 'r', 'ř': 'r', 'Ŕ': 'R', 'Ŗ': 'R', 'Ř': 'R',
	'ś': 's', 'ŝ': 's', 'ş': 's', 'š': 's', 'Ś': 'S', 'Ŝ': 'S', 'Ş': 'S', 'Š': 'S',
	'ţ': 't', 'ť': 't', 'ŧ': 't', 'Ţ': 'T', 'Ť': 'T', 'Ŧ': 'T',
	'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u', 'ũ': 'u', 'ū': 'u', 'ŭ': 'u', 'ů': 'u', 'ű': 'u', 'ų': 'u',
	'Ù': 'U', 'Ú': 'U', 'Û': 'U', 'Ü': 'U', 'Ũ': 'U', 'Ū': 'U', 'Ŭ': 'U', 'Ů': 'U', 'Ű': 'U', 'Ų': 'U',
	'ŵ': 'w', 'Ŵ': 'W',
	'ý': 'y', 'ÿ': 'y', 'ŷ': 'y', 'Ý': 'Y', 'Ÿ': 'Y', 'Ŷ': 'Y',
	'ź': 'z', 'ż': 'z', 'ž': 'z', 'Ź': 'Z', 'Ż': 'Z', 'Ž': 'Z',
	'æ': 'a', 'Æ': 'A', 'œ': 'o', 'Œ': 'O', 'ß': 's',
}

func foldDiacritic(r rune) rune {
	if mapped, ok := diacriticMap[r]; ok {
		return unicode.ToLower(mapped)
	}
	return r
}

func parseFTSTokenizer(spec string) (ftsTokenizer, error) {
	tok := defaultFTSTokenizer()
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return tok, nil
	}
	words := splitFTSTokenizerSpec(spec)
	if len(words) == 0 {
		return tok, nil
	}
	index := 0
	name := strings.ToLower(words[index])
	index++
	switch name {
	case "unicode61":
		tok.base = "unicode61"
	case "ascii":
		tok.base = "ascii"
	case "porter":
		tok.porter = true
		tok.base = "unicode61"
	case "trigram":
		return ftsTokenizer{}, fmt.Errorf("%w: fts5 tokenizer %q", ErrNotSupported, name)
	default:
		return ftsTokenizer{}, fmt.Errorf("%w: fts5 tokenizer %q", ErrNotSupported, name)
	}
	if tok.porter && index < len(words) {
		next := strings.ToLower(words[index])
		if next == "unicode61" || next == "ascii" {
			tok.base = next
			index++
		}
	}
	for index < len(words) {
		option := strings.ToLower(words[index])
		index++
		switch option {
		case "remove_diacritics":
			if index >= len(words) {
				return tok, fmt.Errorf("fts5 tokenizer remove_diacritics needs a value")
			}
			value := words[index]
			index++
			switch value {
			case "0":
				tok.removeDiacritics = 0
			case "1":
				tok.removeDiacritics = 1
			case "2":
				tok.removeDiacritics = 2
			default:
				return tok, fmt.Errorf("fts5 tokenizer invalid remove_diacritics %q", value)
			}
		case "tokenchars":
			if index >= len(words) {
				return tok, fmt.Errorf("fts5 tokenizer tokenchars needs a value")
			}
			if tok.tokenChars == nil {
				tok.tokenChars = make(map[rune]bool)
			}
			for _, r := range words[index] {
				tok.tokenChars[r] = true
			}
			index++
		case "separators":
			if index >= len(words) {
				return tok, fmt.Errorf("fts5 tokenizer separators needs a value")
			}
			if tok.separators == nil {
				tok.separators = make(map[rune]bool)
			}
			for _, r := range words[index] {
				tok.separators[r] = true
			}
			index++
		case "categories":
			if index >= len(words) {
				return tok, fmt.Errorf("fts5 tokenizer categories needs a value")
			}
			index++
		case "case_sensitive":
			if index < len(words) {
				index++
			}
		default:
			// Unknown tokenizer flags are ignored for forward compatibility.
		}
	}
	return tok, nil
}

func splitFTSTokenizerSpec(spec string) []string {
	var out []string
	var builder strings.Builder
	quote := rune(0)
	flush := func() {
		if builder.Len() > 0 {
			out = append(out, builder.String())
			builder.Reset()
		}
	}
	for _, r := range spec {
		if quote != 0 {
			if r == quote {
				quote = 0
				continue
			}
			if r == '\\' {
				continue
			}
			builder.WriteRune(r)
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		builder.WriteRune(r)
	}
	flush()
	return out
}

func encodeFTSOptions(options map[string]string) string {
	if len(options) == 0 {
		return ""
	}
	data, err := json.Marshal(options)
	if err != nil {
		return ""
	}
	return ftsConfigMarker + base64.StdEncoding.EncodeToString(data) + "*/"
}

func parseFTSOptionsFromSQL(sql string) map[string]string {
	index := strings.Index(sql, ftsConfigMarker)
	if index < 0 {
		return nil
	}
	rest := sql[index+len(ftsConfigMarker):]
	end := strings.Index(rest, "*/")
	if end < 0 {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest[:end]))
	if err != nil {
		return nil
	}
	options := make(map[string]string)
	if err := json.Unmarshal(decoded, &options); err != nil {
		return nil
	}
	return options
}

func (db *DB) ftsTokenizerFor(table string) ftsTokenizer {
	entry, ok := db.Table(table)
	if !ok {
		return defaultFTSTokenizer()
	}
	options := parseFTSOptionsFromSQL(entry.SQL)
	spec := ""
	if options != nil {
		spec = options["tokenize"]
	}
	tokenizer, err := parseFTSTokenizer(spec)
	if err != nil {
		return defaultFTSTokenizer()
	}
	return tokenizer
}
