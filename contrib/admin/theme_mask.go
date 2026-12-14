package admin

import (
	"fmt"
	"strings"
)

// MaskedValue replaces sensitive values in admin output.
const MaskedValue = "••••••"

func (admin *ModelAdmin) isSensitive(name string) bool {
	for _, field := range admin.Options.SensitiveFields {
		if field == name {
			return true
		}
	}
	return false
}

// displayColumn formats a changelist/related value, masking sensitive fields.
func (admin *ModelAdmin) displayColumn(name string, value any) string {
	if admin.isSensitive(name) {
		return MaskedValue
	}
	return admin.displayFieldValue(name, value)
}

// maskedValues copies values and replaces sensitive fields for messages.
func (admin *ModelAdmin) maskedValues(values map[string]any) map[string]any {
	if len(values) == 0 || len(admin.Options.SensitiveFields) == 0 {
		return values
	}
	out := make(map[string]any, len(values))
	for name, value := range values {
		if admin.isSensitive(name) {
			out[name] = MaskedValue
			continue
		}
		out[name] = value
	}
	return out
}

// maskMessage replaces concrete sensitive values that appear in a history
// message.
func (admin *ModelAdmin) maskMessage(message string, values ...map[string]any) string {
	if message == "" || len(admin.Options.SensitiveFields) == 0 {
		return message
	}
	for _, field := range admin.Options.SensitiveFields {
		for _, source := range values {
			value, ok := source[field]
			if !ok || value == nil {
				continue
			}
			text := fmt.Sprint(value)
			if text == "" || text == MaskedValue {
				continue
			}
			message = strings.ReplaceAll(message, text, MaskedValue)
		}
	}
	return message
}

// snapshotValues copies values without sensitive fields so history snapshots
// never persist them.
func (admin *ModelAdmin) snapshotValues(values map[string]any) map[string]any {
	if len(values) == 0 || len(admin.Options.SensitiveFields) == 0 {
		return values
	}
	out := make(map[string]any, len(values))
	for name, value := range values {
		if admin.isSensitive(name) {
			continue
		}
		out[name] = value
	}
	return out
}
