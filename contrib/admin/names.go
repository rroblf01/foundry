package admin

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rroblf01/foundry/v3/orm"
)

// verboseNames resolves the singular and plural display names of a model from
// the admin options, the model Meta and the type name, in that order.
func verboseNames(schema orm.SchemaModel, singular, plural string) (string, string) {
	explicit := singular != ""
	if singular == "" {
		singular = schema.VerboseName
		if plural == "" {
			plural = schema.VerboseNamePlural
		}
	}
	if singular == "" {
		singular = schema.Name
	}
	if plural == "" {
		plural = singular
		// Projects that predate VerboseNamePlural sometimes pass the plural as
		// VerboseName; do not turn "Posts" into "Postss".
		if !explicit || !strings.HasSuffix(singular, "s") {
			plural += "s"
		}
	}
	return singular, plural
}

// capFirst upper-cases the first letter, like Django's capfirst filter.
func capFirst(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

// lowerFirst lower-cases a leading capital unless the word is an acronym.
func lowerFirst(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	if second, _ := utf8.DecodeRuneInString(text[size:]); unicode.IsUpper(second) {
		return text
	}
	return string(unicode.ToLower(first)) + text[size:]
}

// successMessage renders Django's "The post “Title” was added successfully."
func (admin *ModelAdmin) successMessage(object, verb string) string {
	return fmt.Sprintf("The %s “%s” was %s successfully.", lowerFirst(admin.VerboseName), object, verb)
}

// objectLabel is the String() of a stored object, falling back to
// "<VerboseName> <id>" when the model has none or the row cannot be loaded.
func objectLabel(ctx context.Context, admin *ModelAdmin, objectID int64) string {
	if admin.get != nil {
		if object, err := admin.get(ctx, objectID); err == nil {
			return objectDisplay(admin, object, objectID)
		}
	}
	return objectRepr(admin, objectID)
}
