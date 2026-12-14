package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type paletteItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
	Body string `foundry:"TextField"`
}

func (paletteItem) Meta() orm.Meta { return orm.Meta{TableName: "palette_items"} }

func init() {
	_ = orm.TryRegister[paletteItem]()
	if err := Register[paletteItem](Options{
		VerboseName: "Palette items",
		ListDisplay: []string{"Name"},
		FieldOverrides: map[string]FieldOverride{
			"TextField": {Attrs: map[string]string{"class": "palette-text"}},
			"Name": {Widget: func(_ context.Context, values []string, name, id string) string {
				value := ""
				if len(values) > 0 {
					value = values[0]
				}
				return `<input id="` + id + `" name="` + name + `" value="` + value + `" class="palette-widget">`
			}},
		},
	}); err != nil {
		panic(err)
	}
}

func TestFieldOverrides(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/paletteitem/add/", cookie, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add = %d", add.Code)
	}
	body := add.Body.String()
	if !strings.Contains(body, `class="palette-text"`) {
		t.Errorf("TextField attrs missing: %q", body)
	}
	if !strings.Contains(body, `class="palette-widget"`) {
		t.Errorf("field-name widget missing: %q", body)
	}
}
