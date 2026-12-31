package templates

import (
	stdcontext "context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/formats"
	"github.com/rroblf01/foundry/v3/timezone"
)

// Localizer provides the translations of templates. The i18n package installs
// itself as the localizer, so importing it is all an application needs.
type Localizer interface {
	// ActiveLocale returns the language negotiated for ctx, if any.
	ActiveLocale(ctx stdcontext.Context) (string, bool)
	// Gettext translates msgid into locale; msgContext may be empty.
	Gettext(ctx stdcontext.Context, locale, msgContext, msgid string) string
	// NGettext is Gettext for plural messages.
	NGettext(ctx stdcontext.Context, locale, msgContext, singular, plural string, n int) string
}

var localizer atomic.Value // localizerBox

type localizerBox struct{ Localizer }

// SetLocalizer replaces the translation provider.
func SetLocalizer(provider Localizer) { localizer.Store(localizerBox{provider}) }

func currentLocalizer() Localizer {
	box, _ := localizer.Load().(localizerBox)
	return box.Localizer
}

// localization modes of {% localize %}.
type localizeMode int

const (
	// localizeDefault localizes dates and floatformat, not plain numbers.
	localizeDefault localizeMode = iota
	localizeOn
	localizeOff
)

// zonedTime is a time already placed in the zone it must be shown in, as
// produced by the localtime, utc and timezone filters.
type zonedTime struct{ time.Time }

// requestContext returns the context of the request being rendered.
func (s *renderState) requestContext() stdcontext.Context {
	if s.request != nil {
		return s.request.Context()
	}
	return stdcontext.Background()
}

// locale is the language of the current render: {% language %}, then the one
// negotiated for the request, then LANGUAGE_CODE.
func (s *renderState) locale() string {
	if s.language != "" {
		return s.language
	}
	if provider := currentLocalizer(); provider != nil && s.request != nil {
		if locale, ok := provider.ActiveLocale(s.request.Context()); ok {
			return locale
		}
	}
	return formats.DefaultLocale()
}

// location is the time zone of the current render.
func (s *renderState) location() *time.Location {
	if s.zone != nil {
		return s.zone
	}
	return timezone.Current(s.requestContext())
}

// localTime converts a value for display, honouring {% localtime %}.
func (s *renderState) localTime(value time.Time) time.Time {
	if s.noLocaltime {
		return value
	}
	return timezone.TemplateLocaltimeIn(value, s.location())
}

// gettext translates msgid. Engine.Translate, when set, handles messages
// without a context; otherwise the catalogs of the current language do.
func (s *renderState) gettext(msgContext, msgid string) string {
	if msgContext == "" && s.engine.Translate != nil {
		return s.engine.Translate(msgid)
	}
	provider := currentLocalizer()
	if provider == nil || msgid == "" {
		return msgid
	}
	return provider.Gettext(s.requestContext(), s.locale(), msgContext, msgid)
}

// ngettext is gettext for plural messages, giving Engine.TranslatePlural and
// Engine.Translate precedence in that order.
func (s *renderState) ngettext(msgContext, singular, plural string, count int) string {
	fallback := plural
	if count == 1 {
		fallback = singular
	}
	if msgContext == "" {
		if s.engine.TranslatePlural != nil {
			return s.engine.TranslatePlural(singular, plural, count)
		}
		if s.engine.Translate != nil {
			return s.engine.Translate(fallback)
		}
	}
	provider := currentLocalizer()
	if provider == nil {
		return fallback
	}
	return provider.NGettext(s.requestContext(), s.locale(), msgContext, singular, plural, count)
}

// localizedText formats a number or time for the current locale. It reports
// false for other values.
func (s *renderState) localizedText(value any) (string, bool) {
	switch typed := value.(type) {
	case time.Time:
		return s.localizedTime(s.localTime(typed)), true
	case zonedTime:
		return s.localizedTime(typed.Time), true
	case float32, float64:
		n, _ := number(typed)
		return formats.NumberFormat(n, -1, false, s.locale()), true
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		n, _ := number(typed)
		return formats.NumberFormat(n, 0, false, s.locale()), true
	}
	return "", false
}

// localizedTime formats a time already in its display zone. The zero time,
// Go's missing date, is empty.
func (s *renderState) localizedTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	format := "DATETIME_FORMAT"
	switch {
	case timezone.IsDateOnly(value):
		format = "DATE_FORMAT"
	case timezone.IsTimeOnly(value):
		format = "TIME_FORMAT"
	}
	return formats.FormatValue(value, format, s.locale())
}

// plainTime is the unlocalized text of a time already in its display zone.
func plainTime(value time.Time) string {
	switch {
	case value.IsZero():
		return ""
	case timezone.IsDateOnly(value):
		return value.Format("2006-01-02")
	case timezone.IsTimeOnly(value):
		return value.Format("15:04:05.999999")
	}
	return value.Format("2006-01-02 15:04:05.999999-07:00")
}

// timeText is what {{ }} prints for a time already in its display zone.
func (s *renderState) timeText(value time.Time) string {
	if s.localize == localizeOff {
		return plainTime(value)
	}
	if settings, ok := conf.Lookup(); ok && settings.DisableL10N && s.localize != localizeOn {
		return plainTime(value)
	}
	return s.localizedTime(value)
}

// writeOutput writes the value of {{ ... }} applying the active localization.
func (s *renderState) writeOutput(w io.Writer, value any) error {
	switch typed := value.(type) {
	case zonedTime:
		return writeValue(w, s.timeText(typed.Time), s.autoescape)
	case time.Time:
		return writeValue(w, s.timeText(s.localTime(typed)), s.autoescape)
	}
	if s.localize == localizeOn {
		if text, ok := s.localizedText(value); ok {
			return writeValue(w, text, s.autoescape)
		}
	}
	return writeValue(w, value, s.autoescape)
}

type localizeNode struct {
	on   bool
	body []node
}

type localtimeNode struct {
	on   bool
	body []node
}

type timezoneNode struct {
	zone expr
	body []node
	line int
}

type languageNode struct {
	language expr
	body     []node
	line     int
}

// currentNode implements {% get_current_language as x %} and
// {% get_current_timezone as x %}.
type currentNode struct {
	timezone bool
	name     string
}

// languagesNode implements {% get_available_languages as x %}.
type languagesNode struct{ name string }

type transNode struct {
	value   expr
	context expr
	noop    bool
	line    int
}

// parseLocation accepts a *time.Location or a zone name; nil means the
// configured default.
func parseLocation(value any) (*time.Location, error) {
	switch typed := value.(type) {
	case nil:
		return timezone.Default(), nil
	case *time.Location:
		return typed, nil
	case string:
		return time.LoadLocation(typed)
	case safeString:
		return time.LoadLocation(string(typed))
	}
	return nil, fmt.Errorf("invalid time zone %v", value)
}

// parseSwitch parses the on/off argument of {% localize %} and
// {% localtime %}.
func parseSwitch(rest string) (bool, bool) {
	switch strings.TrimSpace(rest) {
	case "", "on":
		return true, true
	case "off":
		return false, true
	}
	return false, false
}

func (p *templateParser) parseBlock(end string, line int) ([]node, error) {
	body, stop, err := p.parseNodes(map[string]bool{end: true})
	if err != nil {
		return nil, err
	}
	if stop != end {
		return nil, fmt.Errorf("line %d: missing %s", line, end)
	}
	return body, nil
}

func (p *templateParser) parseI18nTag(name, rest string, line int) ([]node, error) {
	switch name {
	case "localize", "localtime":
		on, ok := parseSwitch(rest)
		if !ok {
			return nil, fmt.Errorf("line %d: %s needs on or off", line, name)
		}
		body, err := p.parseBlock("end"+name, line)
		if err != nil {
			return nil, err
		}
		if name == "localize" {
			return []node{localizeNode{on: on, body: body}}, nil
		}
		return []node{localtimeNode{on: on, body: body}}, nil
	case "timezone", "language":
		value, err := parseFilteredValue(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		body, err := p.parseBlock("end"+name, line)
		if err != nil {
			return nil, err
		}
		if name == "timezone" {
			return []node{timezoneNode{zone: value, body: body, line: line}}, nil
		}
		return []node{languageNode{language: value, body: body, line: line}}, nil
	case "get_available_languages":
		words := strings.Fields(rest)
		if len(words) != 2 || words[0] != "as" {
			return nil, fmt.Errorf("line %d: %s needs as name", line, name)
		}
		return []node{languagesNode{name: words[1]}}, nil
	case "get_current_language", "get_current_timezone":
		words := strings.Fields(rest)
		if len(words) != 2 || words[0] != "as" {
			return nil, fmt.Errorf("line %d: %s needs as name", line, name)
		}
		return []node{currentNode{timezone: name == "get_current_timezone", name: words[1]}}, nil
	case "trans", "translate":
		words, err := splitWords(rest)
		if err != nil || len(words) == 0 {
			return nil, fmt.Errorf("line %d: %s needs a message", line, name)
		}
		result := transNode{line: line}
		if result.value, err = parseFilteredValue(words[0]); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		for i := 1; i < len(words); i++ {
			switch {
			case words[i] == "noop":
				result.noop = true
			case words[i] == "context" && i+1 < len(words):
				i++
				if result.context, err = parseFilteredValue(words[i]); err != nil {
					return nil, fmt.Errorf("line %d: %w", line, err)
				}
			default:
				return nil, fmt.Errorf("line %d: unexpected %q in %s", line, words[i], name)
			}
		}
		return []node{result}, nil
	}
	return nil, fmt.Errorf("line %d: unknown tag %q", line, name)
}
