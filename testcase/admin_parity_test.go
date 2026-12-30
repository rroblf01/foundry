package testcase_test

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/testcase"
	"github.com/rroblf01/foundry/v3/web"
)

type shelfAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=40"`
}

type shelfTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=40"`
}

type shelfBook struct {
	orm.Model
	Title   string              `foundry:"CharField,max_length=80"`
	Summary string              `foundry:"TextField,blank"`
	Pages   *int                `foundry:"IntegerField,null,blank"`
	Price   string              `foundry:"DecimalField,max_digits=8,decimal_places=2"`
	Rating  *float64            `foundry:"FloatField,null,blank"`
	Active  bool                `foundry:"BooleanField"`
	Hidden  bool                `foundry:"BooleanField"`
	Status  string              `foundry:"CharField,max_length=10,choices=draft:Draft|live:Live"`
	Day     time.Time           `foundry:"DateField"`
	Moment  time.Time           `foundry:"DateTimeField"`
	Due     *time.Time          `foundry:"DateTimeField,null,blank"`
	Created time.Time           `foundry:"DateTimeField,auto_now_add"`
	Author  orm.FK[shelfAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Editor  orm.FK[shelfAuthor] `foundry:"ForeignKey,null,blank,related_name=edited,on_delete=SET_NULL"`
	Tags    orm.M2M[shelfTag]   `foundry:"ManyToMany,blank"`
}

type shelfChapter struct {
	orm.Model
	Book   orm.FK[shelfBook] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name   string            `foundry:"CharField,max_length=40"`
	Public bool              `foundry:"BooleanField"`
}

var (
	inputTag    = regexp.MustCompile(`(?s)<input\b([^>]*)>`)
	textareaTag = regexp.MustCompile(`(?s)<textarea\b([^>]*)>(.*?)</textarea>`)
	selectTag   = regexp.MustCompile(`(?s)<select\b([^>]*)>(.*?)</select>`)
	optionTag   = regexp.MustCompile(`(?s)<option\b([^>]*)>`)
	attribute   = regexp.MustCompile(`([a-zA-Z_-]+)(?:="([^"]*)")?`)
)

func attributes(source string) map[string]string {
	out := map[string]string{}
	for _, match := range attribute.FindAllStringSubmatch(source, -1) {
		out[match[1]] = html.UnescapeString(match[2])
	}
	return out
}

// formValues submits a page the way a browser would without any edit.
func formValues(page string) url.Values {
	start := strings.Index(page, `<form method="post"`)
	if start < 0 {
		return nil
	}
	page = page[start:]
	page = page[:strings.Index(page, "</form>")]
	values := url.Values{}
	for _, match := range inputTag.FindAllStringSubmatch(page, -1) {
		a := attributes(match[1])
		_, checked := a["checked"]
		switch a["type"] {
		case "submit", "button", "file":
			continue
		case "checkbox", "radio":
			if !checked {
				continue
			}
			if _, ok := a["value"]; !ok {
				a["value"] = "on"
			}
		}
		if a["name"] != "" {
			values.Add(a["name"], a["value"])
		}
	}
	for _, match := range textareaTag.FindAllStringSubmatch(page, -1) {
		values.Add(attributes(match[1])["name"], strings.TrimPrefix(html.UnescapeString(match[2]), "\n"))
	}
	for _, match := range selectTag.FindAllStringSubmatch(page, -1) {
		a := attributes(match[1])
		_, multiple := a["multiple"]
		options := optionTag.FindAllStringSubmatch(match[2], -1)
		chosen := 0
		for _, option := range options {
			o := attributes(option[1])
			if _, ok := o["selected"]; ok {
				values.Add(a["name"], o["value"])
				chosen++
			}
		}
		if chosen == 0 && !multiple && len(options) > 0 {
			values.Add(a["name"], attributes(options[0][1])["value"])
		}
	}
	return values
}

func TestParityAdminRoundTrip(t *testing.T) {
	orm.Register[shelfAuthor]()
	orm.Register[shelfTag]()
	orm.Register[shelfBook]()
	orm.Register[shelfChapter]()
	must(t, admin.Register[shelfAuthor](admin.Options{SearchFields: []string{"Name"}}))
	must(t, admin.Register[shelfBook](admin.Options{
		ListDisplay:   []string{"Title", "Active", "Hidden", "Status", "Day", "Moment", "Due", "Price", "Author"},
		ListFilter:    []string{"Active", "Status", "Author"},
		ListEditable:  []string{"Active", "Hidden", "Status"},
		SearchFields:  []string{"Title", "Summary"},
		DateHierarchy: "Day",
		Inlines:       []admin.Inline{admin.TabularInlineFor[shelfChapter]("Book", "Name", "Public")},
	}))
	var models []orm.SchemaModel
	for _, schema := range []func() (orm.SchemaModel, error){
		orm.SchemaFor[shelfAuthor], orm.SchemaFor[shelfTag], orm.SchemaFor[shelfBook], orm.SchemaFor[shelfChapter],
	} {
		model, err := schema()
		must(t, err)
		models = append(models, model)
	}

	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		defer orm.SetDatabase(env.DB)()
		must(t, auth.Install(ctx, env.DB))
		must(t, admin.Install(ctx, env.DB))
		_, err := auth.CreateSuperuser(ctx, "root", "root@example.com", "pw")
		must(t, err)
		handler := sessions.NewCookieManager("secret").Middleware(auth.Middleware(web.Include("admin/", admin.URLs())))

		var cookies []*http.Cookie
		call := func(method, target string, form url.Values) *httptest.ResponseRecorder {
			t.Helper()
			request := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
			if form != nil {
				request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			for _, cookie := range cookies {
				request.AddCookie(cookie)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code >= 500 {
				t.Fatalf("%s %s: %d %.400s", method, target, recorder.Code, recorder.Body.String())
			}
			return recorder
		}
		cookies = call("POST", "/admin/login/", url.Values{"username": {"root"}, "password": {"pw"}}).Result().Cookies()

		author := &shelfAuthor{Name: "Ana <&>"}
		must(t, orm.Create(ctx, author))
		tags := []*shelfTag{{Name: "one"}, {Name: "two"}, {Name: "three"}}
		for _, tag := range tags {
			must(t, orm.Create(ctx, tag))
		}
		pages, rating := 0, 4.5
		book := &shelfBook{
			Title: `A "quoted" <title>`, Summary: "line one\nline two", Pages: &pages, Price: "12.50", Rating: &rating,
			Active: false, Hidden: true, Status: "live",
			Day:    time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC),
			Moment: time.Date(2024, 3, 5, 14, 30, 45, 0, time.UTC),
		}
		must(t, book.Author.Set(author))
		must(t, orm.Create(ctx, book))
		must(t, book.Tags.Add(ctx, tags[0], tags[2]))
		chapter := &shelfChapter{Name: "intro", Public: false}
		must(t, chapter.Book.Set(book))
		must(t, orm.Create(ctx, chapter))

		snapshot := func() string {
			t.Helper()
			rows, err := orm.Objects[shelfBook]().OrderBy("id").Values(ctx, "Title", "Summary", "Pages", "Price", "Rating",
				"Active", "Hidden", "Status", "Day", "Moment", "Due", "Created", "Author", "Editor")
			must(t, err)
			linked, err := book.Tags.All(ctx)
			must(t, err)
			chapters, err := orm.Objects[shelfChapter]().OrderBy("id").Values(ctx, "Book", "Name", "Public")
			must(t, err)
			names := []string{}
			for _, tag := range linked {
				names = append(names, tag.Name)
			}
			return fmt.Sprint(rows, names, chapters)
		}
		before := snapshot()
		list := fmt.Sprintf("/admin/%s/shelfbook/", "testcase_test")
		if found := regexp.MustCompile(`href="(/admin/[^"]*shelfbook/)`).FindStringSubmatch(call("GET", "/admin/", nil).Body.String()); found != nil {
			list = found[1]
		} else {
			t.Fatal("book missing from the admin index")
		}
		change := fmt.Sprintf("%s%d/change/", list, book.ID)

		page := call("GET", list, nil).Body.String()
		if !strings.Contains(page, fmt.Sprintf(`href="%s"`, change)) {
			t.Errorf("list does not link to %s", change)
		}
		for _, query := range []string{"?q=quoted", "?Active=0", "?Status=live", fmt.Sprintf("?Author=%d", author.ID), "?Day__year=2024", "?Day__year=2024&Day__month=3&Day__day=5", "?o=1", "?o=-5"} {
			response := call("GET", list+query, nil)
			if response.Code != 200 || !strings.Contains(response.Body.String(), fmt.Sprintf(`href="%s`, change)) {
				t.Errorf("list%s: %d, book not listed", query, response.Code)
			}
		}

		// Saving the list and the change form untouched must change nothing.
		if values := formValues(page); values == nil {
			t.Error("no list form")
		} else {
			values.Set("_save", "1")
			response := call("POST", list, values)
			if got := snapshot(); got != before {
				t.Errorf("saving the list (%d) changed data:\n%s\n%s", response.Code, before, got)
			}
		}
		values := formValues(call("GET", change, nil).Body.String())
		response := call("POST", change, values)
		if response.Code != 302 {
			t.Errorf("save: %d %v %s", response.Code, values, errorsIn(response.Body.String()))
		}
		if got := snapshot(); got != before {
			t.Errorf("saving the form changed data:\nbefore %s\nafter  %s\nposted %v", before, got, values)
		}
		// Add one inline row and delete the existing one in the same save.
		values = formValues(call("GET", change, nil).Body.String())
		values.Set("inline-shelfchapter-0-DELETE", "on")
		values.Set("inline-shelfchapter-1-Name", "epilogue")
		values.Set("inline-shelfchapter-1-Public", "on")
		if response := call("POST", change, values); response.Code != 302 {
			t.Errorf("save inlines: %d %s", response.Code, errorsIn(response.Body.String()))
		}
		rows, err := orm.Objects[shelfChapter]().Values(ctx, "Name", "Public")
		must(t, err)
		if len(rows) != 1 || rows[0]["name"] != "epilogue" || rows[0]["public"] != true {
			t.Errorf("chapters = %v", rows)
		}

		// A bulk action asks first and then applies to the selected rows only.
		other := &shelfBook{Title: "other", Price: "1.00", Status: "draft", Day: book.Day, Moment: book.Moment}
		must(t, other.Author.Set(author))
		must(t, orm.Create(ctx, other))
		action := url.Values{"action": {"delete_selected"}, "_selected": {fmt.Sprint(other.ID)}}
		if got := call("POST", list, action); got.Code != 200 {
			t.Errorf("action confirmation: %d", got.Code)
		}
		action.Set("confirm", "yes")
		call("POST", list, action)
		if n, err := orm.Objects[shelfBook]().Count(ctx); err != nil || n != 1 {
			t.Errorf("books after the action: %d %v", n, err)
		}

		for _, path := range []string{fmt.Sprintf("%s%d/history/", list, book.ID), fmt.Sprintf("%s%d/delete/", list, book.ID), list + "add/"} {
			if got := call("GET", path, nil).Code; got != 200 {
				t.Errorf("GET %s: %d", path, got)
			}
		}
		call("POST", fmt.Sprintf("%s%d/delete/", list, book.ID), url.Values{"confirm": {"yes"}})
		if n, err := orm.Objects[shelfBook]().Count(ctx); err != nil || n != 0 {
			t.Errorf("books after delete: %d %v", n, err)
		}
	}, testcase.WithModels(models...))
}

func errorsIn(page string) string {
	return strings.Join(regexp.MustCompile(`(?s)<(?:ul|p|div|span) class="[^"]*error[^"]*">.*?</(?:ul|p|div|span)>`).FindAllString(page, 5), " ")
}
