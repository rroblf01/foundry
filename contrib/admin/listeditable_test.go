package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/orm"
)

type listEditItem struct {
	orm.Model
	Title  string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
	Rank   int    `foundry:"IntegerField,default=0"`
	Note   string `foundry:"CharField,max_length=100"`
}

func (listEditItem) Meta() orm.Meta {
	return orm.Meta{TableName: "list_edit_items", Ordering: []string{"id"}}
}

func init() {
	_ = orm.TryRegister[listEditItem]()
	if err := Register[listEditItem](Options{
		VerboseName:  "List items",
		ListDisplay:  []string{"Title", "Active", "Rank"},
		ListEditable: []string{"Active", "Rank"},
		Ordering:     []string{"ID"},
	}); err != nil {
		panic(err)
	}
}

func TestListEditableRendersControls(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	first := &listEditItem{Title: "First", Active: true, Rank: 5}
	second := &listEditItem{Title: "Second", Active: false, Rank: 7}
	for _, item := range []*listEditItem{first, second} {
		if err := orm.Create(handlerContext(t), item); err != nil {
			t.Fatal(err)
		}
	}
	list := do(handler, http.MethodGet, "/admin/admin/listedititem/", cookie, nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	body := list.Body.String()
	for _, want := range []string{
		`name="_save"`,
		`name="list_editable_` + strconv.FormatInt(first.ID, 10) + `_presence" value="1"`,
		`name="list_editable_` + strconv.FormatInt(first.ID, 10) + `_Active" value="on" checked`,
		`name="list_editable_` + strconv.FormatInt(first.ID, 10) + `_Rank" value="5"`,
		`name="list_editable_` + strconv.FormatInt(second.ID, 10) + `_Rank" value="7"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("changelist is missing %q", want)
		}
	}
	if strings.Contains(body, `list_editable_`+strconv.FormatInt(first.ID, 10)+`_Title`) {
		t.Error("first display column was made editable")
	}
}

func TestListEditableSavesRows(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	first := &listEditItem{Title: "First", Active: true, Rank: 1}
	second := &listEditItem{Title: "Second", Active: true, Rank: 2}
	for _, item := range []*listEditItem{first, second} {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	form := url.Values{
		"_save": {"Save"},
		"list_editable_" + strconv.FormatInt(first.ID, 10) + "_Rank":    {"9"},
		"list_editable_" + strconv.FormatInt(second.ID, 10) + "_Active": {"on"},
		"list_editable_" + strconv.FormatInt(second.ID, 10) + "_Rank":   {"12"},
	}
	saved := do(handler, http.MethodPost, "/admin/admin/listedititem/", cookie, form)
	if saved.Code != http.StatusFound {
		t.Fatalf("save = %d: %s", saved.Code, saved.Body.String())
	}
	if err := first.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if first.Active || first.Rank != 9 || first.Title != "First" {
		t.Fatalf("first = %+v", first)
	}
	if err := second.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if !second.Active || second.Rank != 12 {
		t.Fatalf("second = %+v", second)
	}
}

func TestListEditableValidation(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := &listEditItem{Title: "Valid", Active: true, Rank: 3}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"_save": {"Save"},
		"list_editable_" + strconv.FormatInt(item.ID, 10) + "_Rank": {"not-a-number"},
	}
	recorder := do(handler, http.MethodPost, "/admin/admin/listedititem/?p=1", cookie, form)
	if recorder.Code != http.StatusOK {
		t.Fatalf("invalid save = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "Row "+strconv.FormatInt(item.ID, 10)+", Rank") {
		t.Fatalf("missing validation message: %q", body)
	}
	if !strings.Contains(body, `name="list_editable_`+strconv.FormatInt(item.ID, 10)+`_Rank" value="not-a-number"`) {
		t.Error("submitted value was not preserved")
	}
	activeInput := `name="list_editable_` + strconv.FormatInt(item.ID, 10) + `_Active" value="on"`
	if strings.Contains(body, activeInput+` checked`) {
		t.Error("unchecked boolean was rendered checked after an error")
	}
	if err := item.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if item.Rank != 3 || !item.Active {
		t.Fatalf("invalid save changed item: %+v", item)
	}
}

type invalidListEditItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=10"`
}

func (invalidListEditItem) Meta() orm.Meta {
	return orm.Meta{TableName: "invalid_list_edit_items"}
}

func init() { _ = orm.TryRegister[invalidListEditItem]() }

func TestListEditableValidationOptions(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{ListDisplay: []string{"Name"}, ListEditable: []string{"Missing"}}, "unknown field"},
		{Options{ListDisplay: []string{"ID"}, ListEditable: []string{"Name"}}, "must also be in ListDisplay"},
		{Options{ListDisplay: []string{"Name"}, ListEditable: []string{"Name"}}, "cannot be the first ListDisplay column"},
	}
	for _, test := range cases {
		err := Register[invalidListEditItem](test.options)
		if err == nil {
			t.Errorf("Register(%+v) succeeded", test.options)
			continue
		}
		if !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
