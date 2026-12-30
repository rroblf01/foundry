---
description: Crea una aplicación web funcional con Foundry desde cero: proyecto, modelos, migraciones, vistas, plantillas, admin y shell.
---

# Primer proyecto en 10 minutos

> Crea una aplicación web funcional con Foundry desde cero: proyecto, modelos, migraciones, vistas, plantillas, admin y shell.

!!! abstract "Archivos que vas a crear o modificar"
    - `main.go` — punto de entrada: `foundry.Execute(Settings)` y comandos CLI.
    - `settings.go` — configuración: `SecretKey`, `Debug`, base SQLite, middleware y plantillas.
    - `urls.go` — rutas raíz: blog, login/logout y admin.
    - `blog/models.go` — modelo `Post` con tags `foundry` y `Meta`.
    - `blog/views.go` — vistas `Index` y `Detail` del blog generado.
    - `blog/urls.go` — rutas del blog y nombres `blog:index`, `blog:detail`.
    - `blog/admin.go` — registro del `Post` en el panel de administración.
    - `templates/base.html` — layout HTML compartido con bloque `content`.
    - `blog/templates/blog/index.html` — listado de entradas con `{% for %}` y `{% empty %}`.
    - `blog/templates/blog/detail.html` — detalle de una entrada.
    - `blog/migrations/0001_initial.go` — migración inicial generada por `startproject`.

## 1. Requisitos e instalación

Solo necesitas **Go 1.27 o superior**. Foundry no añade dependencias externas a tu `go.mod`: SQLite, PostgreSQL, MySQL y todas las utilidades están dentro del módulo.

```bash
# genera un proyecto completo en ./mysite
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.19.0 startproject mysite

cd mysite
go mod tidy
```

La estructura imita a Django:

```text
mysite/
├── main.go          # equivalente a manage.py
├── settings.go      # configuración del proyecto
├── urls.go          # rutas raíz
├── templates/       # plantillas compartidas
└── blog/
    ├── apps.go      # registro de la app
    ├── models.go
    ├── views.go
    ├── urls.go
    ├── admin.go
    ├── migrations/
    ├── templates/
    └── static/
```

## 2. Preparar la base de datos y el admin

El proyecto recién creado incluye un blog con `Post`, su migración inicial y el admin conectado. Ejecuta los comandos desde la raíz del proyecto:

```bash
go run . check           # valida settings y modelos
go run . migrate         # crea las tablas
go run . installadmin    # crea la tabla de historial del admin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver       # sirve en http://127.0.0.1:8000/blog/
```

Abre `http://127.0.0.1:8000/blog/`, entra en `/admin/` e inicia sesión con el usuario creado. Ya tienes un blog público, autenticación y panel de administración operativos. `/healthz` y `/readyz` son los endpoints de salud.

### Añadir un CRUD

```sh
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.19.0 startapp items --crud
go run . migrate
go run . runserver
```

`startapp --crud` genera el modelo `Item`, migración, registro en el admin,
plantillas accesibles de listado/detalle/formulario/borrado, hoja de estilos y
un router `views.CRUD` en `/items/`. En proyectos creados con `startproject`
la app se conecta automáticamente en `settings.go` y `urls.go`; si esos
archivos están personalizados, la CLI imprime las dos líneas manuales.

### Configuración de producción

El `settings.go` generado lee secretos, modo debug, hosts permitidos, ruta de
SQLite, zona horaria, idioma y rutas estáticas desde variables de entorno
`FOUNDRY_*`. Compila y sirve sin comandos de desarrollo:

```sh
go run . collectstatic
go build -trimpath -tags production -ldflags="-s -w" -o mysite .
FOUNDRY_DEBUG=false FOUNDRY_SECRET_KEY="$(openssl rand -base64 48)" \
  FOUNDRY_ALLOWED_HOSTS=example.com ./mysite serve --addr :8000
```

La etiqueta `production` excluye `runserver`, `testserver`, `test`, `dbshell`
y `shell`.

## 3. Tu primer modelo

Los modelos son structs Go que embeben `foundry.Model` y describen los campos con el tag `foundry`. `Meta` define tabla, orden y opciones.

```go
type Nota struct {
    foundry.Model
    Titulo    string    `foundry:"CharField,max_length=180"`
    Contenido string    `foundry:"TextField,blank"`
    Publicada bool      `foundry:"BooleanField,default=false"`
    Creada    time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (Nota) Meta() foundry.Meta {
    return foundry.Meta{TableName: "blog_notas", Ordering: []string{"-Creada"}}
}

func init() {
    foundry.Register[Nota]()
}
```

Genera y aplica la migración:

```bash
go run . makemigrations
go run . showmigrations
go run . migrate
go run . shell -c 'Nota.Objects.Count()'
```

## 4. Vistas y plantillas

Una vista es una función `func(http.ResponseWriter, *foundry.Request)`. El motor de plantillas usa la sintaxis de Django y escapa HTML por defecto.

```go
func listaNotas(w http.ResponseWriter, r *foundry.Request) {
    notas, err := foundry.Objects[Nota]().Filter("Publicada", true).OrderBy("-Creada").All(r.Context())
    if err != nil {
        web.ServerError(w, r, err)
        return
    }
    views.Render(w, r, "notas/lista.html", foundry.D{
        "notas": notas,
        "titulo": "Notas publicadas",
    })
}

func detalleNota(w http.ResponseWriter, r *foundry.Request) {
    id, _ := r.ParamInt("id")
    nota, err := foundry.Objects[Nota]().Get(r.Context(), "ID", id)
    if errors.Is(err, foundry.ErrDoesNotExist) {
        web.NotFound(w, r)
        return
    }
    if err != nil {
        web.ServerError(w, r, err)
        return
    }
    views.Render(w, r, "notas/detalle.html", foundry.D{"nota": nota})
}
```

```html
<h1>{{ titulo }}</h1>
{% for nota in notas %}
  <article>
    <h2><a href="{% url 'nota_detalle' nota.ID %}">{{ nota.Titulo }}</a></h2>
    <p>{{ nota.Contenido|truncatechars:140 }}</p>
  </article>
{% empty %}
  <p>Todavía no hay notas publicadas.</p>
{% endfor %}
```

Registra las rutas en `urls.go` con `foundry.Path` y `foundry.Patterns`. Los convertidores validan el tipo de parámetro (`<int:id>`) antes de llamar a la vista.

```go
root := foundry.Patterns(
    foundry.Path("notas/", listaNotas, "nota_lista"),
    foundry.Path("notas/<int:id>/", detalleNota, "nota_detalle"),
)
```

## 5. Admin en un archivo

```go
func init() {
    _ = admin.Register[Nota](admin.Options{
        VerboseName:       "Nota",
        VerboseNamePlural: "Notas",
        ListDisplay:  []string{"Titulo", "Publicada", "Creada"},
        ListFilter:   []string{"Publicada"},
        SearchFields: []string{"Titulo", "Contenido"},
        Ordering:     []string{"-Creada"},
    })
}
```

Recarga el admin: ya puedes buscar, filtrar, crear, editar, borrar y auditar notas. El historial guarda diffs y permite revertir cambios.

## 6. Shell interactivo y validación

```bash
go run . shell
# >>> Nota.Objects.Create(map[string]any{"Titulo": "Hola", "Publicada": true})
# >>> Nota.Objects.Filter("Publicada", true).Count()
# >>> exit
```

Ejecuta las pruebas del proyecto y los checks:

```bash
go test ./...
go run . check
```

!!! note ""
    **Consejo:** para añadir una app nueva usa `foundry startapp tareas` (o `go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.19.0 startapp tareas`); creará el directorio con `apps.go`, `models.go`, `views.go`, `urls.go`, `admin.go`, plantillas y migraciones.

## 7. Más ejemplos: configuración y una página nueva

### `settings.go` explicado

```go title="settings.go"
var sessionManager = sessions.NewCookieManager("cambia-este-secreto-en-produccion")

var Settings = foundry.Settings{
    SecretKey: "cambia-este-secreto", // usa una variable de entorno en producción
    Debug:     true,                  // false en producción (check --deploy)
    InstalledApps: []string{"mysite/blog"},
    Databases: map[string]foundry.Database{
        "default": {Engine: foundry.EngineSQLite, Path: "db.sqlite3"},
    },
    Middleware: []foundry.Middleware{
        middleware.Security{},
        middleware.Session{Manager: sessionManager},
        middleware.CSRF{},
        middleware.Messages{},
        middleware.Authentication{},
    },
    Templates:  []foundry.TemplateDir{{Dir: "templates", AppDirs: true}},
    StaticURL:  "/static/",
    StaticRoot: "staticfiles",
    RootHandler: URLs,
}
```

### Añadir una app nueva

```bash title="Terminal"
foundry startapp articulos
# o sin instalar el binario:
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.19.0 startapp articulos
```

Esto crea `articulos/apps.go`, `articulos/models.go`, `articulos/views.go`, `articulos/urls.go`, `articulos/admin.go`, `articulos/templates/articulos/index.html` y `articulos/migrations/doc.go`. Después añade su import a `main.go`, `"mysite/articulos"` a `InstalledApps` en `settings.go` y monta `foundry.Include("articulos/", articulos.URLs)` en `urls.go` (importando `"mysite/articulos"`).

### Probar la ruta pública

```bash title="Terminal"
go run . runserver
# en otra terminal
curl -i http://127.0.0.1:8000/blog/
```

