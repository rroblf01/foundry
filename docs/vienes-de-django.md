---
description: A guide for Django developers: how to write in Foundry what you already know.
---

# Coming from Django

Foundry follows Django's ideas and names in Go. This page puts what you know next
to how it is written here. The examples leave out repeated error handling.

## Getting started

```bash
go run github.com/rroblf01/foundry/v3/cmd/foundry@latest startproject mysite
cd mysite && go mod tidy
go run . migrate
go run . createsuperuser
go run . runserver
```

| Django | Foundry |
| --- | --- |
| `django-admin startproject` | `foundry startproject` |
| `python manage.py <command>` | `go run . <command>` |
| `settings.py` | `settings.go` (`foundry.Settings`) |
| `urls.py` | `urls.go` (`foundry.Patterns`) |
| `INSTALLED_APPS` | `InstalledApps` and the package `import` |
| `runserver` with reload | `runserver` rebuilds and restarts on save |
| django-debug-toolbar | `contrib/debugtoolbar` |

## Models

A model is a struct with tags, and it has to be registered.

```go
type Author struct {
	foundry.Model
	Name string `foundry:"CharField,max_length=100"`
}

type Post struct {
	foundry.Model
	Title   string             `foundry:"CharField,max_length=200"`
	Body    string             `foundry:"TextField,blank"`
	Author  foundry.FK[Author] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
	Views   int                `foundry:"IntegerField,default=0"`
	Created time.Time          `foundry:"DateTimeField,auto_now_add"`
}

func (Post) Meta() foundry.Meta { return foundry.Meta{Ordering: []string{"-Created"}} }

func init() {
	foundry.Register[Author]()
	foundry.Register[Post]()
}
```

Migrations work the same (`makemigrations`, `migrate`, `sqlmigrate`), but they are
Go files.

## Queries

```go
posts, err := foundry.Objects[Post]().
	Filter("Title__icontains", "go", "Author__Name", "Ada").
	Exclude("Body", "").
	SelectRelated("Author").
	OrderBy("-Created").
	Limit(10).
	All(ctx)

post, err := foundry.Objects[Post]().Get(ctx, "ID", 1)
post.Title = "New"
err = foundry.Save(ctx, post)

_, err = foundry.Objects[Post]().Filter("ID", 1).Update(ctx, "Views", foundry.F("Views").Add(1))

either := foundry.Q("Title", "a").Or(foundry.Q("Title", "b"))
total, err := foundry.Objects[Post]().FilterQ(either).Count(ctx)

err = foundry.Atomic(ctx, func(ctx context.Context) error {
	return foundry.Create(ctx, &Author{Name: "Ada"})
})
```

QuerySets are still lazy: nothing reaches the database until `All`, `Get`, `Count`
and the like, which take a `context.Context`.

| Django | Foundry |
| --- | --- |
| `post.author` | `post.Author.Get(ctx)` |
| `author.posts.all()` | `foundry.Objects[Post]().Filter("Author", author.ID)` |
| `select_related` / `prefetch_related` | `SelectRelated` / `PrefetchRelated` |
| `DoesNotExist` | `errors.Is(err, foundry.ErrDoesNotExist)` |
| `transaction.atomic` | `foundry.Atomic` |

## Views and URLs

```go
func detail(w http.ResponseWriter, r *web.Request) {
	post, err := foundry.Objects[Post]().SelectRelated("Author").Get(r.Context(), "ID", r.Param("id"))
	if !views.GetObjectOr404(w, r, err) {
		return
	}
	views.Render(w, r, "posts/detail.html", foundry.D{"post": post})
}

var URLs = foundry.Patterns(
	// ListView, DetailView, CreateView, UpdateView, DeleteView
	foundry.Include("posts/", views.CRUD[Post](views.CRUDOptions[Post]{Namespace: "posts"})),
	foundry.Path("read/<int:id>/", auth.LoginRequired(detail), "read"),
)
```

Templates use Django's syntax: inheritance, `{% url %}`, filters,
`{{ post.Author.Name }}` and `{% for post in author.posts.all %}`.

## Admin

```go
func init() {
	_ = admin.Register[Post](admin.Options{
		ListDisplay:  []string{"Title", "Author", "Created"},
		SearchFields: []string{"Title", "Author__Name"},
		ListFilter:   []string{"Author"},
	})
}
```

## Forms

```go
form := forms.New(forms.Char("name", forms.Required()), forms.Email("email", forms.Required()))
if err := form.BindRequest(r.Request); err != nil {
	return err
}
if form.IsValid() {
	email := form.CleanedData()["email"]
}

model, err := forms.NewModelForm[Post]("Title", "Body")
if model.Bind(r.PostForm); model.IsValid() {
	err = model.Save(r.Context(), &Post{})
}
```

## Signals and custom commands

```go
signals.PreSave.Connect(func(sender any, kwargs map[string]any) error { return nil })

foundry.RegisterCommand(foundry.Command{
	Name:    "greet",
	Summary: "Say hello.",
	Run: func(ctx context.Context, env *foundry.CommandEnv, args []string) error {
		fmt.Fprintln(env.Out, "hello")
		return nil
	},
})
```

## Tests

```go
func TestPosts(t *testing.T) {
	handler, err := foundry.NewHandler(Settings)
	if err != nil {
		t.Fatal(err)
	}
	response, err := testclient.New(handler).Get("/posts/")
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatal(err)
	}
}
```

## What really differs

- **Errors instead of exceptions.** Every call that can fail returns an `error`.
- **Types at compile time.** A misspelled struct field does not compile; a misspelled name in a `Filter` string still fails when it runs.
- **You compile.** `runserver` does it for you; in production you deploy one binary.
- **`shell` is not an interpreter.** It evaluates queries over the models, not arbitrary Go.
- **No PyPI packages.** What you would install in Django is usually in `contrib`; the rest you write in Go.
- **Databases:** PostgreSQL, MySQL, MariaDB and SQLite. No Oracle or SQL Server.
- **MariaDB** has no expression indexes, and MySQL and MariaDB have no `GroupByRollup` or `GroupByCube`.
