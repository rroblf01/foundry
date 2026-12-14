package ops

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
)

// Site is an independent admin site mounted at /ops/.
var Site = admin.NewSite("Operations")

func init() {
	Site.BasePath = "/ops/"
	Site.Namespace = "ops"
	Site.Header = "Operations console"
	Site.Language = "en"
	Site.Theme = admin.Theme{
		Accent:     "#0b6bcb",
		Header:     "#101828",
		HeaderText: "#ffffff",
		Card:       "#ffffff",
	}
	Site.Logo = "/static/ops-logo.svg"
	Site.Favicon = "/static/ops.ico"
	Site.CSS = ".ops-note{font-weight:600}"

	action := admin.ActionFunc("publish", "Publish selected",
		func(ctx context.Context, ids []int64) error {
			_, err := orm.Objects[Article]().Filter("ID__in", ids).Update(ctx, "Published", true)
			return err
		},
		admin.ActionPermission("change_article"),
		admin.ActionRequiresConfirmation(),
	)
	action.Preview = func(ctx context.Context, ids []int64) (string, error) {
		return fmt.Sprintf("%d article(s) would be published", len(ids)), nil
	}

	if err := admin.RegisterOn[Article](Site, admin.Options{
		VerboseName:     "Articles",
		ListDisplay:     []string{"Title", "Published", "Internal"},
		ListFilter:      []string{"Published"},
		SearchFields:    []string{"Title", "Body"},
		Ordering:        []string{"-ID"},
		SensitiveFields: []string{"Internal"},
		Actions:         []admin.Action{action},
		FieldOverrides: map[string]admin.FieldOverride{
			"Title": {Attrs: map[string]string{"placeholder": "Article title", "autofocus": "autofocus"}},
			"Body":  {Attrs: map[string]string{"rows": "12", "class": "ops-body"}},
		},
		FormfieldForDbField: func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field) {
			if field.Name == "Internal" {
				formField.Help = "Masked in lists, read-only values and history."
			}
		},
	}); err != nil {
		panic(err)
	}
}

// IsPublished reports whether the article is live; exported for README checks.
func IsPublished(article Article) bool { return article.Published }

// Slugify is a small customization used by the example README.
func Slugify(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), " ", "-")
}
