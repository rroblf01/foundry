package i18n

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/templates"
)

func init() { templates.SetLocalizer(templateLocalizer{}) }

// templateLocalizer serves {% trans %} and {% blocktranslate %} from the
// configured catalogs.
type templateLocalizer struct{}

func (templateLocalizer) ActiveLocale(ctx context.Context) (string, bool) {
	return ActiveLocale(ctx)
}

func (templateLocalizer) Gettext(ctx context.Context, locale, msgContext, msgid string) string {
	ctx = WithLocale(ctx, locale)
	if msgContext != "" {
		return GettextContext(ctx, msgContext, msgid)
	}
	return Gettext(ctx, msgid)
}

func (templateLocalizer) NGettext(ctx context.Context, locale, msgContext, singular, plural string, n int) string {
	if msgContext != "" {
		singular, plural = msgContext+"\x04"+singular, msgContext+"\x04"+plural
	}
	translated := NGettext(WithLocale(ctx, locale), singular, plural, n)
	if _, rest, found := strings.Cut(translated, "\x04"); found {
		return rest
	}
	return translated
}
