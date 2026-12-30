package forms

import (
	"strings"
	"unicode"
)

// LabelFromName turns a Go field name into a human label the way Django turns
// "first_name" into "First name": "FirstName" becomes "First name", keeping
// acronyms such as "ID" or "APIKey" -> "API key".
func LabelFromName(name string) string {
	runes := []rune(name)
	var words []string
	start := 0
	for i := 1; i <= len(runes); i++ {
		boundary := i == len(runes) || runes[i] == '_'
		if !boundary && unicode.IsUpper(runes[i]) {
			// A capital starts a word after a lower-case letter or digit, or
			// when it ends an acronym ("APIKey").
			boundary = !unicode.IsUpper(runes[i-1]) ||
				(i+1 < len(runes) && unicode.IsLower(runes[i+1]))
		}
		if boundary {
			if word := strings.Trim(string(runes[start:i]), "_"); word != "" {
				words = append(words, word)
			}
			start = i
		}
	}
	for i, word := range words {
		letters := []rune(word)
		acronym := len(letters) > 1 && unicode.IsUpper(letters[1])
		switch {
		case acronym:
		case i == 0:
			letters[0] = unicode.ToUpper(letters[0])
		default:
			letters[0] = unicode.ToLower(letters[0])
		}
		words[i] = string(letters)
	}
	return strings.Join(words, " ")
}

// fieldLabel prefers the declared verbose name, capitalised like Django's
// capfirst, over one derived from the field name.
func fieldLabel(verboseName, name string) string {
	if verboseName == "" {
		return LabelFromName(name)
	}
	runes := []rune(verboseName)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
