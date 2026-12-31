package conf

import "strings"

// Language is one entry of Settings.Languages.
type Language struct {
	// Code is the language tag, such as "es" or "pt-br".
	Code string
	// Name is what people see, such as "Español".
	Name string
}

// AvailableLanguages returns Languages, or LanguageCode alone when the list is
// empty.
func (s *Settings) AvailableLanguages() []Language {
	if len(s.Languages) > 0 {
		return append([]Language(nil), s.Languages...)
	}
	code := s.LanguageCode
	if code == "" {
		code = "en-us"
	}
	return []Language{{Code: code, Name: code}}
}

// DefaultLanguage returns the entry of AvailableLanguages that LanguageCode
// selects: the same tag, else one sharing its base language, else
// LanguageCode itself.
func (s *Settings) DefaultLanguage() string {
	languages := s.AvailableLanguages()
	for _, language := range languages {
		if strings.EqualFold(language.Code, s.LanguageCode) {
			return language.Code
		}
	}
	base, _, _ := strings.Cut(s.LanguageCode, "-")
	for _, language := range languages {
		other, _, _ := strings.Cut(language.Code, "-")
		if strings.EqualFold(other, base) {
			return language.Code
		}
	}
	return s.LanguageCode
}
