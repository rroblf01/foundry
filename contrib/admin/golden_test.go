package admin

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/orm"
)

var csrfGoldenPattern = regexp.MustCompile(`name="csrfmiddlewaretoken" value="[^"]+"`)

func normalizeGolden(body string) string {
	return csrfGoldenPattern.ReplaceAllString(body, `name="csrfmiddlewaretoken" value="{{CSRF}}"`)
}

func TestAdminHTMLGolden(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Golden", true)
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx,
		`UPDATE admin_items SET created = ? WHERE id = ?`, "2026-01-02 03:04:05", item.ID); err != nil {
		t.Fatal(err)
	}
	user, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("adminItem is not registered")
	}
	if err := recordLog(ctx, user, admin, "add", item.ID, "Golden", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx,
		`UPDATE admin_log_entry SET action_time = ? WHERE object_id = ?`, "2026-01-02 03:04:05", item.ID); err != nil {
		t.Fatal(err)
	}

	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	id := strconv.FormatInt(item.ID, 10)
	pages := []struct {
		name   string
		target string
	}{
		{"dashboard", "/admin/"},
		{"changelist", base},
		{"add", base + "add/"},
		{"change", base + id + "/change/"},
		{"delete", base + id + "/delete/"},
		{"history", base + id + "/history/"},
	}
	update := os.Getenv("UPDATE_GOLDEN") == "1"
	if update {
		if err := os.MkdirAll(filepath.Join("testdata", "golden"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			response := do(handler, http.MethodGet, page.target, cookie, nil)
			if response.Code != http.StatusOK {
				t.Fatalf("%s = %d", page.target, response.Code)
			}
			got := normalizeGolden(response.Body.String())
			path := filepath.Join("testdata", "golden", page.name+".html")
			if update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with UPDATE_GOLDEN=1): %v", err)
			}
			if got != string(want) {
				t.Fatalf("%s HTML differs from %s", page.name, path)
			}
		})
	}
}
