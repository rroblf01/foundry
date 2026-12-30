package testclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"reflect"
	"slices"
	"strings"
)

// AssertJSONEqual checks that two JSON documents hold the same value,
// whatever their spacing and key order, like Django's assertJSONEqual.
func AssertJSONEqual(t TB, got, want string) {
	t.Helper()
	decode := func(source string) (any, error) {
		decoder := json.NewDecoder(strings.NewReader(source))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if _, err := decoder.Token(); err == nil {
			return nil, fmt.Errorf("unexpected data after the value")
		}
		return value, nil
	}
	gotValue, err := decode(got)
	if err != nil {
		t.Errorf("invalid JSON %q: %v", got, err)
		return
	}
	wantValue, err := decode(want)
	if err != nil {
		t.Errorf("invalid expected JSON %q: %v", want, err)
		return
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("JSON = %s, want %s", got, want)
	}
}

// AssertJSON checks the response body with AssertJSONEqual.
func (r *Response) AssertJSON(t TB, want string) {
	t.Helper()
	AssertJSONEqual(t, r.Text(), want)
}

// AssertHTMLEqual compares two HTML fragments ignoring differences that do not
// change the document: attribute order and quoting, the case of tag and
// attribute names, runs of whitespace, comments, character references and the
// closing slash of void elements.
func AssertHTMLEqual(t TB, got, want string) {
	t.Helper()
	gotTokens, wantTokens := normalizeHTML(got), normalizeHTML(want)
	if !slices.Equal(gotTokens, wantTokens) {
		t.Errorf("HTML differs\n got: %s\nwant: %s", strings.Join(gotTokens, ""), strings.Join(wantTokens, ""))
	}
}

// AssertInHTML checks that the response contains the HTML fragment, compared as
// AssertHTMLEqual does.
func (r *Response) AssertInHTML(t TB, fragment string) {
	t.Helper()
	needle, haystack := normalizeHTML(fragment), normalizeHTML(r.Text())
	for start := 0; start+len(needle) <= len(haystack); start++ {
		if slices.Equal(haystack[start:start+len(needle)], needle) {
			return
		}
	}
	t.Errorf("response does not contain the HTML %q:\n%s", fragment, r.Text())
}

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "source": true,
	"track": true, "wbr": true,
}

// normalizeHTML turns a fragment into canonical tags and text runs.
func normalizeHTML(source string) []string {
	var tokens []string
	var text bytes.Buffer
	flush := func() {
		if joined := strings.Join(strings.Fields(html.UnescapeString(text.String())), " "); joined != "" {
			tokens = append(tokens, joined)
		}
		text.Reset()
	}
	for i := 0; i < len(source); {
		rest := source[i:]
		if strings.HasPrefix(rest, "<!--") {
			end := strings.Index(rest, "-->")
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		if len(rest) < 2 || rest[0] != '<' || !(isLetter(rest[1]) || rest[1] == '/' || rest[1] == '!') {
			text.WriteByte(rest[0])
			i++
			continue
		}
		end := tagEnd(rest)
		if end < 0 {
			text.WriteString(rest)
			break
		}
		flush()
		tag := strings.TrimSuffix(rest[1:end], "/")
		i += end + 1
		name, attributes := parseTag(tag)
		if strings.HasPrefix(name, "/") && voidElements[name[1:]] {
			continue
		}
		slices.Sort(attributes)
		tokens = append(tokens, "<"+strings.Join(append([]string{name}, attributes...), " ")+">")
		// The content of these elements is not markup.
		if name == "script" || name == "style" || name == "textarea" || name == "pre" {
			closing := strings.Index(strings.ToLower(source[i:]), "</"+name)
			if closing < 0 {
				closing = len(source) - i
			}
			if raw := source[i : i+closing]; raw != "" {
				tokens = append(tokens, raw)
			}
			i += closing
		}
	}
	flush()
	return tokens
}

func isLetter(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }

// tagEnd returns the index of the ">" closing the tag that starts s, skipping
// quoted attribute values.
func tagEnd(s string) int {
	quote := byte(0)
	for i := 1; i < len(s); i++ {
		switch {
		case quote != 0:
			if s[i] == quote {
				quote = 0
			}
		case (s[i] == '"' || s[i] == '\'') && strings.HasSuffix(strings.TrimRight(s[:i], " \t\r\n"), "="):
			quote = s[i]
		case s[i] == '>':
			return i
		}
	}
	return -1
}

func parseTag(tag string) (string, []string) {
	const space = " \t\r\n\f"
	end := strings.IndexAny(tag, space)
	if end < 0 {
		return strings.ToLower(tag), nil
	}
	name, rest := strings.ToLower(tag[:end]), tag[end:]
	var attributes []string
	for {
		rest = strings.TrimLeft(rest, space+"/")
		if rest == "" {
			return name, attributes
		}
		stop := strings.IndexAny(rest, space+"=")
		if stop < 0 {
			return name, append(attributes, strings.ToLower(rest))
		}
		attribute := strings.ToLower(rest[:stop])
		rest = strings.TrimLeft(rest[stop:], space)
		if !strings.HasPrefix(rest, "=") {
			attributes = append(attributes, attribute)
			continue
		}
		rest = strings.TrimLeft(rest[1:], space)
		var value string
		if rest != "" && (rest[0] == '"' || rest[0] == '\'') {
			quote := rest[:1]
			var found bool
			value, rest, found = strings.Cut(rest[1:], quote)
			if !found {
				rest = ""
			}
		} else {
			stop = strings.IndexAny(rest, space)
			if stop < 0 {
				stop = len(rest)
			}
			value, rest = rest[:stop], rest[stop:]
		}
		value = html.UnescapeString(value)
		if attribute == "class" {
			classes := strings.Fields(value)
			slices.Sort(classes)
			value = strings.Join(classes, " ")
		}
		attributes = append(attributes, attribute+`="`+html.EscapeString(value)+`"`)
	}
}
