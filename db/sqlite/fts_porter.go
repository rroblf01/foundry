package sqlite

// porterStem implements the classic Porter stemming algorithm for ASCII
// words. Words with non-ASCII letters are returned unchanged.
func porterStem(word string) string {
	if len(word) < 3 {
		return word
	}
	for i := 0; i < len(word); i++ {
		c := word[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return word
		}
	}
	b := []byte(word)
	b = porterStep1a(b)
	b = porterStep1b(b)
	b = porterStep1c(b)
	b = porterStep2(b)
	b = porterStep3(b)
	b = porterStep4(b)
	b = porterStep5(b)
	return string(b)
}

func isConsonant(b []byte, i int) bool {
	switch b[i] {
	case 'a', 'e', 'i', 'o', 'u':
		return false
	case 'y':
		if i == 0 {
			return true
		}
		return !isConsonant(b, i-1)
	default:
		return true
	}
}

func porterMeasure(b []byte) int {
	n := 0
	i := 0
	for i < len(b) {
		for i < len(b) && !isConsonant(b, i) {
			i++
		}
		for i < len(b) && isConsonant(b, i) {
			i++
		}
		if i < len(b) {
			n++
		}
	}
	return n
}

func containsVowel(b []byte) bool {
	for i := range b {
		if !isConsonant(b, i) {
			return true
		}
	}
	return false
}

func endsDoubleConsonant(b []byte) bool {
	if len(b) < 2 || b[len(b)-1] != b[len(b)-2] {
		return false
	}
	return isConsonant(b, len(b)-1)
}

func cvc(b []byte) bool {
	if len(b) < 3 {
		return false
	}
	n := len(b)
	if !isConsonant(b, n-1) || isConsonant(b, n-2) || !isConsonant(b, n-3) {
		return false
	}
	switch b[n-1] {
	case 'w', 'x', 'y':
		return false
	}
	return true
}

func porterReplace(b []byte, suffix, replacement string, condition func([]byte) bool) []byte {
	if len(b) < len(suffix) || string(b[len(b)-len(suffix):]) != suffix {
		return b
	}
	stem := b[:len(b)-len(suffix)]
	if condition != nil && !condition(stem) {
		return b
	}
	return append(append([]byte(nil), stem...), replacement...)
}

func porterStep1a(b []byte) []byte {
	if len(b) > 4 && string(b[len(b)-4:]) == "sses" {
		return b[:len(b)-2]
	}
	if len(b) > 3 && string(b[len(b)-3:]) == "ies" {
		return b[:len(b)-2]
	}
	if len(b) > 2 && string(b[len(b)-2:]) == "ss" {
		return b
	}
	if len(b) > 1 && b[len(b)-1] == 's' {
		return b[:len(b)-1]
	}
	return b
}

func porterStep1b(b []byte) []byte {
	trimmed := false
	if len(b) > 3 && string(b[len(b)-3:]) == "eed" {
		stem := b[:len(b)-3]
		if porterMeasure(stem) > 0 {
			return b[:len(b)-1]
		}
		return b
	}
	if len(b) > 2 && string(b[len(b)-2:]) == "ed" {
		stem := b[:len(b)-2]
		if containsVowel(stem) {
			b = stem
			trimmed = true
		}
	} else if len(b) > 3 && string(b[len(b)-3:]) == "ing" {
		stem := b[:len(b)-3]
		if containsVowel(stem) {
			b = stem
			trimmed = true
		}
	}
	if trimmed {
		if len(b) > 2 && string(b[len(b)-2:]) == "at" {
			return append(b, 'e')
		}
		if len(b) > 2 && string(b[len(b)-2:]) == "bl" {
			return append(b, 'e')
		}
		if len(b) > 2 && string(b[len(b)-2:]) == "iz" {
			return append(b, 'e')
		}
		if endsDoubleConsonant(b) && !(len(b) > 1 && (b[len(b)-1] == 'l' || b[len(b)-1] == 's' || b[len(b)-1] == 'z')) {
			return b[:len(b)-1]
		}
		if porterMeasure(b) == 1 && cvc(b) {
			return append(b, 'e')
		}
	}
	return b
}

func porterStep1c(b []byte) []byte {
	if len(b) > 1 && b[len(b)-1] == 'y' && containsVowel(b[:len(b)-1]) {
		copy := append([]byte(nil), b...)
		copy[len(copy)-1] = 'i'
		return copy
	}
	return b
}

func porterStep2(b []byte) []byte {
	type rule struct{ suffix, replacement string }
	rules := []rule{
		{"ational", "ate"}, {"tional", "tion"}, {"enci", "ence"}, {"anci", "ance"},
		{"izer", "ize"}, {"abli", "able"}, {"alli", "al"}, {"entli", "ent"},
		{"eli", "e"}, {"ousli", "ous"}, {"ization", "ize"}, {"ation", "ate"},
		{"ator", "ate"}, {"alism", "al"}, {"iveness", "ive"}, {"fulness", "ful"},
		{"ousness", "ous"}, {"aliti", "al"}, {"iviti", "ive"}, {"biliti", "ble"},
	}
	for _, r := range rules {
		if len(b) >= len(r.suffix) && string(b[len(b)-len(r.suffix):]) == r.suffix {
			stem := b[:len(b)-len(r.suffix)]
			if porterMeasure(stem) > 0 {
				return append(append([]byte(nil), stem...), r.replacement...)
			}
			return b
		}
	}
	return b
}

func porterStep3(b []byte) []byte {
	type rule struct{ suffix, replacement string }
	rules := []rule{
		{"icate", "ic"}, {"ative", ""}, {"alize", "al"}, {"iciti", "ic"},
		{"ical", "ic"}, {"ful", ""}, {"ness", ""},
	}
	for _, r := range rules {
		if len(b) >= len(r.suffix) && string(b[len(b)-len(r.suffix):]) == r.suffix {
			stem := b[:len(b)-len(r.suffix)]
			if porterMeasure(stem) > 0 {
				return append(append([]byte(nil), stem...), r.replacement...)
			}
			return b
		}
	}
	return b
}

func porterStep4(b []byte) []byte {
	suffixes := []string{"al", "ance", "ence", "er", "ic", "able", "ible", "ant", "ement", "ment", "ent", "ion", "ou", "ism", "ate", "iti", "ous", "ive", "ize"}
	for _, suffix := range suffixes {
		if len(b) >= len(suffix) && string(b[len(b)-len(suffix):]) == suffix {
			stem := b[:len(b)-len(suffix)]
			if suffix == "ion" {
				if len(stem) == 0 || !(stem[len(stem)-1] == 's' || stem[len(stem)-1] == 't') {
					return b
				}
			}
			if porterMeasure(stem) > 1 {
				return stem
			}
			return b
		}
	}
	return b
}

func porterStep5(b []byte) []byte {
	if len(b) > 1 && b[len(b)-1] == 'e' {
		stem := b[:len(b)-1]
		m := porterMeasure(stem)
		if m > 1 || (m == 1 && !cvc(stem)) {
			b = stem
		}
	}
	if porterMeasure(b) > 1 && endsDoubleConsonant(b) && b[len(b)-1] == 'l' {
		b = b[:len(b)-1]
	}
	return b
}
