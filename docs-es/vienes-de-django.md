---
description: Guía para quien viene de Django: cómo se escribe en Foundry lo que ya sabes hacer.
---

# Vienes de Django

Foundry sigue las ideas y los nombres de Django en Go. Esta página pone al lado lo
que ya conoces y cómo se escribe aquí. Los ejemplos omiten la gestión de errores
repetida.

## Empezar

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
| `python manage.py <comando>` | `go run . <comando>` |
| `settings.py` | `settings.go` (`foundry.Settings`) |
| `urls.py` | `urls.go` (`foundry.Patterns`) |
| `INSTALLED_APPS` | `InstalledApps` y el `import` del paquete |
| `runserver` con recarga | `runserver` recompila y reinicia al guardar |
| django-debug-toolbar | `contrib/debugtoolbar` |

## Modelos

Un modelo es un struct con etiquetas y hay que registrarlo.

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

Las migraciones funcionan igual (`makemigrations`, `migrate`, `sqlmigrate`), pero
son archivos Go.

## Consultas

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

Los QuerySets siguen siendo perezosos: nada llega a la base de datos hasta `All`,
`Get`, `Count` y similares, que reciben un `context.Context`.

| Django | Foundry |
| --- | --- |
| `post.author` | `post.Author.Get(ctx)` |
| `author.posts.all()` | `foundry.Objects[Post]().Filter("Author", author.ID)` |
| `select_related` / `prefetch_related` | `SelectRelated` / `PrefetchRelated` |
| `DoesNotExist` | `errors.Is(err, foundry.ErrDoesNotExist)` |
| `transaction.atomic` | `foundry.Atomic` |

## Vistas y URLs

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

Las plantillas usan la sintaxis de Django: herencia, `{% url %}`, filtros,
`{{ post.Author.Name }}` y `{% for post in author.posts.all %}`.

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

## Formularios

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

## Señales y comandos propios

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

## Pruebas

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

## Lo que cambia de verdad

- **Errores en lugar de excepciones.** Cada llamada que puede fallar devuelve un `error`.
- **Tipos en compilación.** Un campo mal escrito en un struct no compila; en las cadenas de `Filter` sigue fallando al ejecutar.
- **Hay que compilar.** `runserver` lo hace por ti; en producción despliegas un binario.
- **El `shell` no es un intérprete.** Evalúa consultas sobre los modelos, no código Go arbitrario.
- **Sin paquetes de PyPI.** Lo que en Django instalarías suele estar en `contrib`; lo demás se escribe en Go.
- **Bases de datos:** PostgreSQL, MySQL, MariaDB y SQLite. No hay Oracle ni SQL Server.
- **MariaDB** no admite índices por expresión, y MySQL y MariaDB no admiten `GroupByRollup` ni `GroupByCube`.
