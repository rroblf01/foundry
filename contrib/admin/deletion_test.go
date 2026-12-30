package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type deletionParent struct {
	orm.Model
	Name string `foundry:"CharField,max_length=40"`
}

type deletionChild struct {
	orm.Model
	Name   string                 `foundry:"CharField,max_length=40"`
	Parent orm.FK[deletionParent] `foundry:"ForeignKey,on_delete=CASCADE"`
}

type deletionGuard struct {
	orm.Model
	Name   string                `foundry:"CharField,max_length=40"`
	Parent orm.FK[deletionChild] `foundry:"ForeignKey,on_delete=PROTECT"`
}

func (c deletionChild) String() string { return c.Name }
func (g deletionGuard) String() string { return g.Name }

func init() {
	_ = orm.TryRegister[deletionParent]()
	_ = orm.TryRegister[deletionChild]()
	_ = orm.TryRegister[deletionGuard]()
}

func TestDeletionShowsCascadesAndBlocksProtected(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE admin_deletion_parent (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE admin_deletion_child (id INTEGER PRIMARY KEY, name TEXT NOT NULL, parent_id INTEGER NOT NULL)`,
		`CREATE TABLE admin_deletion_guard (id INTEGER PRIMARY KEY, name TEXT NOT NULL, parent_id INTEGER NOT NULL)`,
		`INSERT INTO admin_deletion_parent (id, name) VALUES (1, 'root')`,
		`INSERT INTO admin_deletion_child (id, name, parent_id) VALUES (7, 'leaf', 1)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := Register[deletionParent](Options{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UnregisterModel[deletionParent]() })

	base := "/admin/admin/deletionparent/"
	page := do(handler, http.MethodGet, base+"1/delete/", cookie, nil).Body.String()
	for _, want := range []string{"Summary", "DeletionChilds: 1", "DeletionChild: leaf"} {
		if !strings.Contains(page, want) {
			t.Errorf("confirmation misses %q", want)
		}
	}

	if _, err := connection.Exec(ctx, `INSERT INTO admin_deletion_guard (id, name, parent_id) VALUES (3, 'keeper', 7)`); err != nil {
		t.Fatal(err)
	}
	for name, response := range map[string]string{
		"view": do(handler, http.MethodPost, base+"1/delete/", cookie, url.Values{}).Body.String(),
		"action": do(handler, http.MethodPost, base, cookie, url.Values{
			"action": {"delete_selected"}, "_selected": {strconv.Itoa(1)}, "confirm": {"yes"},
		}).Body.String(),
	} {
		if !strings.Contains(response, "Cannot delete") || !strings.Contains(response, "keeper") {
			t.Errorf("%s did not report the protected object: %s", name, response)
		}
	}
	if count, err := orm.Objects[deletionParent]().Count(ctx); err != nil || count != 1 {
		t.Fatalf("parent count = %d, %v", count, err)
	}
}
