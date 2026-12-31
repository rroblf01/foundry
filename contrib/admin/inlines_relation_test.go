package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type inlineOrder struct {
	orm.Model
	Name string `foundry:"CharField,max_length=20"`
}

type inlineProduct struct {
	orm.Model
	Name string `foundry:"CharField,max_length=20"`
}

func (p inlineProduct) String() string { return p.Name }

type inlineLine struct {
	orm.Model
	Order    orm.FK[inlineOrder]   `foundry:"ForeignKey,on_delete=CASCADE"`
	Product  orm.FK[inlineProduct] `foundry:"ForeignKey,on_delete=CASCADE"`
	Quantity int                   `foundry:"PositiveIntegerField,default=1"`
}

func TestInlineWithForeignKeyAndDefault(t *testing.T) {
	_ = orm.TryRegister[inlineOrder]()
	_ = orm.TryRegister[inlineProduct]()
	_ = orm.TryRegister[inlineLine]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "inline.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, model := range []string{
		`admin_inline_order (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`admin_inline_product (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`admin_inline_line (id INTEGER PRIMARY KEY, order_id INTEGER NOT NULL, product_id INTEGER NOT NULL, quantity INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, "CREATE TABLE "+model); err != nil {
			t.Fatal(err)
		}
	}
	order, product := &inlineOrder{Name: "o"}, &inlineProduct{Name: "Widget"}
	if err := orm.Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, product); err != nil {
		t.Fatal(err)
	}
	inline := TabularInlineFor[inlineLine]("Order")
	prefix := inlinePrefix(inline)

	page, err := inline.render(&web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name="` + prefix + `-0-Product"`, ">Widget</option>", `name="` + prefix + `-0-Quantity" value="1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("render misses %q:\n%s", want, page)
		}
	}

	// The second row is left as it was shown, so it is not saved.
	form := url.Values{
		prefix + "-TOTAL_FORMS": {"2"}, prefix + "-INITIAL_FORMS": {"0"},
		prefix + "-0-Product": {strconv.FormatInt(product.ID, 10)}, prefix + "-0-Quantity": {"1"},
		prefix + "-1-Product": {""}, prefix + "-1-Quantity": {"1"},
	}
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := request.ParseForm(); err != nil {
		t.Fatal(err)
	}
	// Saved inside a transaction, as the admin does: validating the relation
	// must not wait for that same transaction.
	done := make(chan error, 1)
	go func() {
		done <- orm.Atomic(ctx, func(ctx context.Context) error {
			return inline.save(ctx, &web.Request{Request: request}, order.ID)
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("saving the inline deadlocked")
	}
	lines, err := orm.Objects[inlineLine]().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0].Product.ID != product.ID || lines[0].Order.ID != order.ID || lines[0].Quantity != 1 {
		t.Fatalf("lines = %+v", lines)
	}
}
