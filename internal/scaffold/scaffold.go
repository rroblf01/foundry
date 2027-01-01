// Package scaffold generates Foundry projects and applications.
package scaffold

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"go/format"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rroblf01/foundry/v3/forms"
)

// ProjectOptions configures StartProject.
type ProjectOptions struct {
	Dir            string
	Name           string
	Module         string
	FoundryVersion string
	ReplaceFoundry string
}

// AppOptions configures StartApp.
type AppOptions struct {
	ProjectDir string
	Name       string
	Module     string
	// CRUD generates a ready-to-run Item model, migration, CRUD routes,
	// templates, admin registration and accessible stylesheet.
	CRUD bool
}

var identifierPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// StartProject creates a new Foundry project with a sample blog application.
func StartProject(options ProjectOptions) error {
	name := strings.TrimSpace(options.Name)
	if name == "" {
		return fmt.Errorf("scaffold: project name is required")
	}
	if !identifierPattern.MatchString(strings.ReplaceAll(name, "-", "_")) {
		return fmt.Errorf("scaffold: invalid project name %q", name)
	}
	dir := options.Dir
	if dir == "" {
		dir = name
	}
	module := strings.TrimSpace(options.Module)
	if module == "" {
		module = name
	}
	version := options.FoundryVersion
	if version == "" {
		version = "v3.21.0"
	}
	secret, err := randomSecret()
	if err != nil {
		return err
	}
	databasePassword, err := randomSecret()
	if err != nil {
		return err
	}
	vars := map[string]string{
		"password":  databasePassword,
		"module":    module,
		"project":   name,
		"secret":    secret,
		"version":   version,
		"forms_css": forms.DefaultCSS,
	}

	goMod := fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire github.com/rroblf01/foundry/v3 %s\n", module, version)
	if options.ReplaceFoundry != "" {
		absolute, err := filepath.Abs(options.ReplaceFoundry)
		if err != nil {
			return err
		}
		goMod += "\nreplace github.com/rroblf01/foundry/v3 => " + filepath.ToSlash(absolute) + "\n"
	}
	files := map[string]string{
		"go.mod":                          goMod,
		".gitignore":                      render(projectGitignore, vars),
		"main.go":                         render(projectMain, vars),
		"settings.go":                     render(projectSettings, vars),
		"urls.go":                         render(projectURLs, vars),
		"README.md":                       render(projectREADME, vars),
		"Dockerfile":                      projectDockerfile,
		".dockerignore":                   projectDockerignore,
		"compose.yaml":                    projectCompose,
		".env":                            render(projectEnv, vars),
		"templates/base.html":             render(projectBaseTemplate, vars),
		"blog/apps.go":                    render(blogApps, vars),
		"blog/models.go":                  render(blogModels, vars),
		"blog/views.go":                   blogViews,
		"blog/urls.go":                    blogURLs,
		"blog/admin.go":                   blogAdmin,
		"blog/migrations/0001_initial.go": blogMigration,
		"blog/templates/blog/index.html":  render(blogIndexTemplate, vars),
		"blog/templates/blog/detail.html": blogDetailTemplate,
		"blog/static/blog/style.css":      blogStyle,
	}
	return writeProject(dir, files)
}

// StartApp adds a skeleton application to an existing project. It does not
// edit settings or urls for a plain app; the caller wires it explicitly. With
// CRUD enabled it wires the new app into generated settings.go/urls.go when
// those files match the startproject layout.
func StartApp(options AppOptions) error {
	name := strings.TrimSpace(options.Name)
	if !identifierPattern.MatchString(name) {
		return fmt.Errorf("scaffold: invalid app name %q", name)
	}
	module := strings.TrimSpace(options.Module)
	if module == "" {
		var err error
		module, err = ModulePath(options.ProjectDir)
		if err != nil {
			return err
		}
	}
	dir := options.ProjectDir
	if dir == "" {
		dir = "."
	}
	vars := map[string]string{"module": module, "app": name}
	files := map[string]string{
		path.Join(name, "apps.go"):              render(appApps, vars),
		path.Join(name, "models.go"):            render(appModels, vars),
		path.Join(name, "views.go"):             render(appViews, vars),
		path.Join(name, "urls.go"):              render(appURLs, vars),
		path.Join(name, "admin.go"):             render(appAdmin, vars),
		path.Join(name, "migrations", "doc.go"): appMigrations,
	}
	if options.CRUD {
		files[path.Join(name, "models.go")] = render(appCRUDModels, vars)
		files[path.Join(name, "views.go")] = render(appCRUDViews, vars)
		files[path.Join(name, "urls.go")] = render(appCRUDURLs, vars)
		files[path.Join(name, "admin.go")] = render(appCRUDAdmin, vars)
		files[path.Join(name, "migrations", "0001_initial.go")] = render(appCRUDMigration, vars)
		for relative, template := range appCRUDTemplates {
			files[path.Join(name, "templates", name, relative)] = render(template, vars)
		}
		files[path.Join(name, "static", name, "crud.css")] = forms.DefaultCSS
	} else {
		files[path.Join(name, "templates", name, "index.html")] = render(appTemplate, vars)
	}
	if err := writeProject(dir, files); err != nil {
		return err
	}
	if options.CRUD {
		if err := wireCRUDApp(dir, module, name); err != nil {
			return err
		}
	}
	return nil
}

// wireCRUDApp adds the generated CRUD app to settings.go and urls.go when they
// follow the startproject layout. Existing custom projects are left untouched
// and still receive the manual wiring instructions from the CLI.
func wireCRUDApp(dir, module, name string) error {
	entry := `"` + module + "/" + name + `"`
	settingsPath := filepath.Join(dir, "settings.go")
	if data, err := os.ReadFile(settingsPath); err == nil {
		text := string(data)
		if !strings.Contains(text, entry) {
			installed := regexp.MustCompile(`(?s)(InstalledApps:\s*\[\]string\{)(.*?)(\})`)
			if match := installed.FindStringSubmatchIndex(text); match != nil {
				inside := strings.TrimSpace(text[match[4]:match[5]])
				replacement := entry
				if inside != "" {
					if strings.HasSuffix(inside, ",") {
						replacement = inside + " " + entry
					} else {
						replacement = inside + ", " + entry
					}
				}
				text = text[:match[4]] + replacement + text[match[5]:]
				if err := os.WriteFile(settingsPath, []byte(text), 0o644); err != nil {
					return err
				}
			}
		}
	}
	urlsPath := filepath.Join(dir, "urls.go")
	if data, err := os.ReadFile(urlsPath); err == nil {
		text := string(data)
		if !strings.Contains(text, entry) {
			importBlock := regexp.MustCompile(`(?s)(import \(\n.*?)(\n\))`)
			if match := importBlock.FindStringSubmatchIndex(text); match != nil {
				insertAt := match[4]
				text = text[:insertAt] + "\n\t" + entry + text[insertAt:]
			}
		}
		includePattern := regexp.MustCompile(`(?m)^(\s*)foundry\.Include\("blog/", blog\.URLs\),`)
		include := `foundry.Include("` + name + `/", ` + name + `.URLs),`
		if loc := includePattern.FindStringSubmatchIndex(text); loc != nil && !strings.Contains(text, include) {
			indent := text[loc[2]:loc[3]]
			insertAt := loc[1]
			text = text[:insertAt] + "\n" + indent + include + text[insertAt:]
		}
		if err := os.WriteFile(urlsPath, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ModulePath reads the module path from go.mod in dir.
func ModulePath(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("scaffold: read go.mod: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module ")), nil
		}
	}
	return "", fmt.Errorf("scaffold: go.mod has no module line")
}

func writeProject(dir string, files map[string]string) error {
	for relative, content := range files {
		target := filepath.Join(dir, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if strings.HasSuffix(relative, ".go") {
			formatted, err := format.Source([]byte(content))
			if err != nil {
				return fmt.Errorf("scaffold: format %s: %w", relative, err)
			}
			content = string(formatted)
		}
		mode := os.FileMode(0o644)
		if filepath.Base(target) == ".env" {
			mode = 0o600
		}
		if err := os.WriteFile(target, []byte(content), mode); err != nil {
			return err
		}
	}
	return nil
}

func render(template string, vars map[string]string) string {
	out := template
	for key, value := range vars {
		out = strings.ReplaceAll(out, "{{"+key+"}}", value)
	}
	return out
}

func randomSecret() (string, error) {
	var raw [40]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

const projectGitignore = `# Local database and collected static files
db.sqlite3
staticfiles/

# Secrets for compose.yaml
.env

# Build artifacts
/{{project}}
*.test
`

const projectDockerfile = `# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
# The application, its templates and its static files; no C library needed.
RUN go mod download && \
    CGO_ENABLED=0 go build -mod=mod -trimpath -tags production -ldflags="-s -w" -o /out/bin/app . && \
    mkdir -p /out/app && \
    find . -type d -name templates -exec sh -c 'mkdir -p "/out/app/$1" && cp -R "$1/." "/out/app/$1/"' _ {} \; && \
    FOUNDRY_STATIC_ROOT=/out/app/staticfiles /out/bin/app collectstatic

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 65532 foundry && adduser -S -u 65532 -G foundry foundry
COPY --from=build /out/bin/app /usr/local/bin/app
COPY --from=build /out/app/ /app/
WORKDIR /app
USER foundry
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/app"]
CMD ["serve", "--addr", ":8080"]
`

const projectDockerignore = `.git
.env
db.sqlite3
staticfiles
`

const projectCompose = `# docker compose up --build, then open http://localhost:8080/blog/
# Create a user with: docker compose run --rm web createsuperuser
x-app: &app
  build: .
  environment:
    FOUNDRY_SECRET_KEY: ${FOUNDRY_SECRET_KEY:?set it in .env}
    FOUNDRY_DEBUG: "false"
    FOUNDRY_ALLOWED_HOSTS: ${FOUNDRY_ALLOWED_HOSTS:-localhost,127.0.0.1}
    FOUNDRY_DATABASE_URL: postgres://app:${POSTGRES_PASSWORD:?set it in .env}@db:5432/app?sslmode=disable

services:
  db:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: app
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?set it in .env}
      POSTGRES_DB: app
    volumes:
      - data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U app"]
      interval: 2s
      retries: 30

  migrate:
    <<: *app
    command: ["migrate"]
    depends_on:
      db:
        condition: service_healthy

  web:
    <<: *app
    ports:
      - "8080:8080"
    depends_on:
      migrate:
        condition: service_completed_successfully

volumes:
  data:
`

const projectEnv = `# Read by docker compose. Keep this file out of version control.
FOUNDRY_SECRET_KEY={{secret}}
POSTGRES_PASSWORD={{password}}
`

const projectMain = `package main

import (
	"path/filepath"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/contrib/staticfiles"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"

	_ "{{module}}/blog"
)

func main() {
	engine := templates.New("templates")
	engine.AppDirs = true
	engine.StaticURL = Settings.StaticURL
	if manifest, err := staticfiles.LoadManifest(filepath.Join(Settings.StaticRoot, "staticfiles.json")); err == nil {
		engine.StaticManifest = manifest
	}
	views.Engine = engine
	URLs.SetURLResolver(engine)

	foundry.Execute(Settings)
}
`

const projectSettings = `package main

import (
	"os"
	"strings"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/contrib/debugtoolbar"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envList(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// database is SQLite unless FOUNDRY_DATABASE_URL names a PostgreSQL or MySQL
// server, as compose.yaml does.
func database() foundry.Database {
	if url := envOr("FOUNDRY_DATABASE_URL", ""); url != "" {
		return foundry.Database{DSN: url}
	}
	return foundry.Database{Engine: foundry.EngineSQLite, Path: envOr("FOUNDRY_DATABASE_PATH", "db.sqlite3")}
}

var sessionManager = sessions.NewCookieManager(envOr("FOUNDRY_SECRET_KEY", "{{secret}}"))

var Settings = foundry.Settings{
	SecretKey:    envOr("FOUNDRY_SECRET_KEY", "{{secret}}"),
	Debug:        envOr("FOUNDRY_DEBUG", "true") == "true",
	AllowedHosts: envList("FOUNDRY_ALLOWED_HOSTS"),

	InstalledApps: []string{"{{module}}/blog"},

	Databases: map[string]foundry.Database{"default": database()},

	Middleware: []foundry.Middleware{
		middleware.Security{},
		debugtoolbar.Middleware{}, // queries and timing at the foot of each page, only with Debug
		middleware.Common{}, // redirects /admin to /admin/, like APPEND_SLASH
		middleware.Session{Manager: sessionManager},
		middleware.CSRF{},
		middleware.Messages{},
		middleware.Authentication{},
	},

	Templates: []foundry.TemplateDir{
		{Dir: "templates", AppDirs: true},
	},

	TimeZone:     envOr("FOUNDRY_TIME_ZONE", "UTC"),
	UseTZ:        true,
	LanguageCode: envOr("FOUNDRY_LANGUAGE_CODE", "en-us"),

	StaticURL:  envOr("FOUNDRY_STATIC_URL", "/static/"),
	StaticRoot: envOr("FOUNDRY_STATIC_ROOT", "staticfiles"),

	RootHandler: URLs,
}
`
const projectURLs = `package main

import (
	"context"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"

	"{{module}}/blog"
)

var URLs = foundry.Patterns(
	foundry.Path("healthz", web.Adapt(foundry.LivenessHandler()), "healthz"),
	foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
		"database": func(ctx context.Context) error {
			connection, err := orm.Connection(ctx, "default")
			if err != nil {
				return err
			}
			return connection.Ping(ctx)
		},
	})), "readyz"),

	foundry.Include("blog/", blog.URLs),

	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),

	foundry.Include("admin/", admin.URLs()),
)

func init() {
	// Manage users and groups in the admin, as Django does by default.
	if err := admin.RegisterAuth(); err != nil {
		panic(err)
	}
}
`
const projectBaseTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{% block title %}{{ project }}{% endblock %}</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 46rem; margin: 3rem auto; padding: 0 1rem; color: #1d2327; }
    nav { display: flex; gap: 1rem; align-items: center; margin-bottom: 2rem; }
    nav a { color: #2271b1; text-decoration: none; }
    .messages { margin: 1rem 0; }
    .message { padding: .6rem .8rem; background: #eef6ff; border-left: 4px solid #2271b1; margin-bottom: .4rem; }
    .message.success { background: #edfaef; border-color: #1a7f37; }
    .message.error { background: #fff0f0; border-color: #b00020; }
    article { margin-bottom: 2rem; }
    .muted { color: #646970; }
    footer { margin-top: 4rem; color: #646970; font-size: .9rem; }
{{forms_css}}
  </style>
  {% block extra_head %}{% endblock %}
</head>
<body>
<nav>
  <strong><a href="/blog/">Blog</a></strong>
  <a href="/admin/">Admin</a>
  <span style="flex:1"></span>
  {% if user.IsAuthenticated %}<span class="muted">{{ user.Username }}</span>
    <form method="post" action="/accounts/logout/" style="display:inline">{% csrf_token %}<button type="submit">Log out</button></form>
  {% else %}<a href="/accounts/login/">Log in</a>{% endif %}
</nav>
{% for message in messages %}<div class="message {{ message.tags }}">{{ message }}</div>{% endfor %}
<main>{% block content %}{% endblock %}</main>
<footer>Powered by Foundry</footer>
</body>
</html>
`

const projectREADME = `# {{project}}

A Foundry project generated with ` + "`foundry startproject`" + `.

## Quick start

` + "```sh" + `
go run . check
go run . migrate
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
` + "```" + `

For production, set FOUNDRY_SECRET_KEY and FOUNDRY_DEBUG=false (and FOUNDRY_ALLOWED_HOSTS), build with ` + "`go build -trimpath -tags production -ldflags=\"-s -w\" -o {{project}} .`" + `, run ` + "`collectstatic`" + `, then use ` + "`./{{project}} serve --addr :8000`" + ` (optionally with ` + "`--tls-cert`" + ` and ` + "`--tls-key`" + `). Health endpoints are ` + "`/healthz`" + ` and ` + "`/readyz`" + `.

Open http://127.0.0.1:8000/blog/ for the sample application and http://127.0.0.1:8000/admin/ for the admin.

## Docker

` + "```sh" + `
docker compose up --build
docker compose run --rm web createsuperuser
` + "```" + `

This builds the Dockerfile and starts the application on
http://localhost:8080/blog/ with PostgreSQL. ` + "`.env`" + ` holds its secrets.

## Add an app with CRUD

` + "```sh" + `
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.21.0 startapp items --crud
go run . migrate
` + "```" + `

` + "`--crud`" + ` generates an Item model, migration, admin registration, accessible
form/list/detail/delete templates and a views.CRUD router. On projects created
by startproject it also wires the app into settings.go and urls.go; the CLI
prints the two lines to add when those files were customised. Visit
http://127.0.0.1:8000/items/ after starting the server.

## Environment

settings.go reads FOUNDRY_SECRET_KEY, FOUNDRY_DEBUG, FOUNDRY_ALLOWED_HOSTS
(comma separated), FOUNDRY_DATABASE_URL (PostgreSQL or MySQL), FOUNDRY_DATABASE_PATH, FOUNDRY_TIME_ZONE,
FOUNDRY_LANGUAGE_CODE, FOUNDRY_STATIC_URL and FOUNDRY_STATIC_ROOT.

## Layout

` + "```" + `
main.go       management entry point (like manage.py)
settings.go   configuration
urls.go       root URL patterns
blog/         sample application (models, views, admin, migrations)
templates/    project templates
` + "```" + `

## Development

` + "```sh" + `
go run . makemigrations
go run . migrate
go run . shell
go run . showmigrations
go run . test
` + "```" + `
`

const appCRUDModels = `package {{app}}

import "github.com/rroblf01/foundry/v3"

// Item is a starter model generated by startapp --crud. Rename or extend it
// as needed and regenerate migrations with makemigrations.
type Item struct {
	foundry.Model
	Title       string ` + "`foundry:\"CharField,max_length=120\"`" + `
	Description string ` + "`foundry:\"TextField,blank\"`" + `
	Done        bool   ` + "`foundry:\"BooleanField,default=false\"`" + `
}

func (Item) Meta() foundry.Meta {
	return foundry.Meta{TableName: "{{app}}_items", Ordering: []string{"-ID"}, VerboseName: "item"}
}

func init() { foundry.Register[Item]() }
`

const appCRUDViews = `package {{app}}

// The list, detail, create, update and delete views are composed in urls.go
// with views.CRUD. Add custom handlers or override the templates as needed.
`

const appCRUDURLs = `package {{app}}

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

// URLs is a complete model CRUD generated by startapp --crud.
var URLs = views.CRUD[Item](views.CRUDOptions[Item]{
	Namespace:    "{{app}}",
	Queryset:     func(*web.Request) *orm.QuerySet[Item] { return foundry.Objects[Item]() },
	PerPage:      20,
	SearchFields: []string{"Title", "Description"},
})
`

const appCRUDAdmin = `package {{app}}

import "github.com/rroblf01/foundry/v3/contrib/admin"

func init() {
	_ = admin.Register[Item](admin.Options{
		ListDisplay:  []string{"ID", "Title", "Done"},
		ListFilter:   []string{"Done"},
		SearchFields: []string{"Title", "Description"},
		Ordering:     []string{"-ID"},
	})
}
`

const appCRUDMigration = `package migrations

import "github.com/rroblf01/foundry/v3/migrations"

func init() {
	migrations.Register("{{app}}", "0001_initial", []migrations.Operation{
		migrations.CreateModel{
			Name:  "Item",
			Table: "{{app}}_items",
			Fields: []migrations.FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
				{Name: "Title", Column: "title", Type: "CharField", SQLType: "varchar(120)", MaxLength: 120},
				{Name: "Description", Column: "description", Type: "TextField", SQLType: "text"},
				{Name: "Done", Column: "done", Type: "BooleanField", SQLType: "boolean", HasDefault: true, Default: false},
			},
		},
	})
}
`

var appCRUDTemplates = map[string]string{
	"list.html": `{% extends "base.html" %}
{% block title %}{{app}} items{% endblock %}
{% block content %}
<div class="crud-container">
  <header class="crud-header">
    <h1>{{app}} items</h1>
    <div class="crud-actions"><a class="button" href="{% url "{{app}}:create" %}">Add item</a></div>
  </header>
  <form class="crud-search" method="get" role="search">
    <div class="search-field">
      <label for="crud-search-q">Search</label>
      <input id="crud-search-q" type="search" name="q" value="{{ q }}">
    </div>
    <button class="button secondary" type="submit">Search</button>
  </form>
  <table class="crud-table">
    <thead><tr><th scope="col">ID</th><th scope="col">Title</th><th scope="col">Done</th><th scope="col">Actions</th></tr></thead>
    <tbody>
    {% for item in object_list %}
      <tr>
        <td><a href="{% url "{{app}}:detail" item.ID %}">{{ item.ID }}</a></td>
        <td>{{ item.Title }}</td>
        <td>{% if item.Done %}Yes{% else %}No{% endif %}</td>
        <td class="crud-actions">
          <a class="button secondary" href="{% url "{{app}}:update" item.ID %}">Edit</a>
          <a class="button danger" href="{% url "{{app}}:delete" item.ID %}">Delete</a>
        </td>
      </tr>
    {% empty %}
      <tr><td colspan="4" class="muted">No items yet.</td></tr>
    {% endfor %}
    </tbody>
  </table>
  {% if is_paginated %}
  <nav class="pager" aria-label="Pagination">
    {% if page_obj.HasPrev %}<a class="button secondary" href="?page={{ page_obj.PreviousPageNumber }}">Previous</a>{% endif %}
    <span>Page {{ page_obj.Number }} of {{ paginator.NumPages }}</span>
    {% if page_obj.HasNext %}<a class="button secondary" href="?page={{ page_obj.NextPageNumber }}">Next</a>{% endif %}
  </nav>
  {% endif %}
</div>
{% endblock %}
`,
	"detail.html": `{% extends "base.html" %}
{% block title %}{{ object.Title }}{% endblock %}
{% block content %}
<div class="crud-container">
  <header class="crud-header">
    <h1>{{ object.Title }}</h1>
    <div class="crud-actions">
      <a class="button" href="{% url "{{app}}:update" object.ID %}">Edit</a>
      <a class="button danger" href="{% url "{{app}}:delete" object.ID %}">Delete</a>
      <a class="button secondary" href="{% url "{{app}}:list" %}">Back</a>
    </div>
  </header>
  <dl><dt>ID</dt><dd>{{ object.ID }}</dd><dt>Description</dt><dd>{{ object.Description }}</dd><dt>Done</dt><dd>{% if object.Done %}Yes{% else %}No{% endif %}</dd></dl>
</div>
{% endblock %}
`,
	"form.html": `{% extends "base.html" %}
{% block title %}{% if object %}Edit item{% else %}Add item{% endif %}{% endblock %}
{% block content %}
<div class="crud-container">
  <header class="crud-header">
    <h1>{% if object %}Edit item {{ object.ID }}{% else %}Add item{% endif %}</h1>
    <a class="button secondary" href="{% url "{{app}}:list" %}">Back</a>
  </header>
  {{ form.NonFieldErrors|safe }}
  <form method="post" enctype="{{ form.Enctype }}">
    {% csrf_token %}
    {% for field in form.BoundFields %}
    <div class="form-row{% if field.HasErrors %} has-error{% endif %}">
      {{ field.LabelTag|safe }}
      {{ field.Widget|safe }}
      {% if field.Help %}<p class="help">{{ field.Help }}</p>{% endif %}
      {% if field.HasErrors %}<ul class="errorlist">{% for error in field.Errors %}<li>{{ error }}</li>{% endfor %}</ul>{% endif %}
    </div>
    {% endfor %}
    <div class="crud-actions"><button class="button" type="submit">Save</button></div>
  </form>
</div>
{% endblock %}
`,
	"confirm_delete.html": `{% extends "base.html" %}
{% block title %}Delete {{ object.Title }}{% endblock %}
{% block content %}
<div class="crud-container">
  <header class="crud-header"><h1>Delete {{ object.Title }}?</h1></header>
  <p>This action cannot be undone.</p>
  <form method="post">
    {% csrf_token %}
    <div class="crud-actions">
      <button class="button danger" type="submit">Delete</button>
      <a class="button secondary" href="{% url "{{app}}:detail" object.ID %}">Cancel</a>
    </div>
  </form>
</div>
{% endblock %}
`,
}

const blogApps = `package blog

import (
	"github.com/rroblf01/foundry/v3"

	_ "{{module}}/blog/migrations"
)

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "{{module}}/blog",
		Label:       "blog",
		Path:        "blog",
		VerboseName: "Blog",
	})
}
`

const blogModels = `package blog

import (
	"time"

	"github.com/rroblf01/foundry/v3"
)

// Post is the sample blog entry.
type Post struct {
	foundry.Model
	Title     string    ` + "`foundry:\"CharField,max_length=200\"`" + `
	Slug      string    ` + "`foundry:\"SlugField,unique\"`" + `
	Body      string    ` + "`foundry:\"TextField,blank\"`" + `
	Published bool      ` + "`foundry:\"BooleanField,default=false\"`" + `
	Created   time.Time ` + "`foundry:\"DateTimeField,auto_now_add\"`" + `
}

func (Post) Meta() foundry.Meta {
	return foundry.Meta{
		TableName:   "blog_posts",
		Ordering:    []string{"-Created"},
		VerboseName: "post",
	}
}
`

const blogViews = `package blog

import (
	"net/http"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

func Index(w http.ResponseWriter, r *web.Request) {
	posts, err := foundry.Objects[Post]().
		Filter("Published", true).
		OrderBy("-Created").
		All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	views.Render(w, r, "blog/index.html", foundry.D{
		"title": "Blog",
		"posts": posts,
	})
}

func Detail(w http.ResponseWriter, r *web.Request) {
	post, err := foundry.Objects[Post]().Get(r.Context(), "Slug", r.Param("slug"))
	if !views.GetObjectOr404(w, r, err) {
		return
	}
	views.Render(w, r, "blog/detail.html", foundry.D{
		"title": post.Title,
		"post":  post,
	})
}
`

const blogURLs = `package blog

import "github.com/rroblf01/foundry/v3"

var URLs = foundry.Patterns(
	foundry.Path("", Index, "blog:index"),
	foundry.Path("<slug:slug>/", Detail, "blog:detail"),
)
`

const blogAdmin = `package blog

import "github.com/rroblf01/foundry/v3/contrib/admin"

func init() {
	_ = admin.Register[Post](admin.Options{
		ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
		ListFilter:   []string{"Published"},
		SearchFields: []string{"Title", "Body"},
		Ordering:     []string{"-Created"},
	})
}
`

const blogMigration = `package migrations

import "github.com/rroblf01/foundry/v3/migrations"

func init() {
	migrations.Register("blog", "0001_initial", []migrations.Operation{
		migrations.CreateModel{
			Name:  "Post",
			Table: "blog_posts",
			Fields: []migrations.FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
				{Name: "Title", Column: "title", Type: "CharField", SQLType: "varchar(200)", MaxLength: 200},
				{Name: "Slug", Column: "slug", Type: "SlugField", SQLType: "varchar(50)", Unique: true},
				{Name: "Body", Column: "body", Type: "TextField", SQLType: "text"},
				{Name: "Published", Column: "published", Type: "BooleanField", SQLType: "boolean", HasDefault: true, Default: false},
				{Name: "Created", Column: "created", Type: "DateTimeField", SQLType: "timestamp with time zone", AutoNowAdd: true},
			},
		},
	})
}
`

const blogIndexTemplate = `{% extends "base.html" %}
{% block title %}Blog{% endblock %}
{% block content %}
<h1>Blog</h1>
{% for post in posts %}
<article>
  <h2><a href="{% url "blog:detail" post.Slug %}">{{ post.Title }}</a></h2>
  <p class="muted">{{ post.Created }}</p>
  <p>{{ post.Body }}</p>
</article>
{% empty %}
<p>No posts yet. Create one from the <a href="/admin/">admin</a> or the shell command.</p>
{% endfor %}
{% endblock %}
`

const blogDetailTemplate = `{% extends "base.html" %}
{% block title %}{{ post.Title }}{% endblock %}
{% block content %}
<article>
  <h1>{{ post.Title }}</h1>
  <p class="muted">{{ post.Created }}</p>
  <p>{{ post.Body }}</p>
</article>
<p><a href="{% url "blog:index" %}">Back to the blog</a></p>
{% endblock %}
`

const blogStyle = `article h2 { margin-bottom: .2rem; }
`

const appApps = `package {{app}}

import (
	"github.com/rroblf01/foundry/v3"

	_ "{{module}}/{{app}}/migrations"
)

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "{{module}}/{{app}}",
		Label:       "{{app}}",
		Path:        "{{app}}",
		VerboseName: "{{app}}",
	})
}
`

const appModels = `package {{app}}

// Models for {{app}} go here. Register each model in init so migrations,
// admin, fixtures and the shell can discover it, for example:
//
//	type Item struct {
//		foundry.Model
//		Name string // foundry:"CharField,max_length=120"
//	}
//
//	func (Item) Meta() foundry.Meta {
//		return foundry.Meta{TableName: "{{app}}_items"}
//	}
//
//	func init() {
//		foundry.Register[Item]()
//	}
`

const appViews = `package {{app}}

import (
	"net/http"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

func Index(w http.ResponseWriter, r *web.Request) {
	views.Render(w, r, "{{app}}/index.html", foundry.D{"title": "{{app}}"})
}
`

const appURLs = `package {{app}}

import "github.com/rroblf01/foundry/v3"

var URLs = foundry.Patterns(
	foundry.Path("", Index, "{{app}}:index"),
)
`

const appAdmin = `package {{app}}

// Admin registrations for {{app}} go here.
`

const appMigrations = `// Package migrations holds the database migrations of the application.
package migrations
`

const appTemplate = `{% extends "base.html" %}
{% block title %}{{app}}{% endblock %}
{% block content %}
<h1>{{app}}</h1>
<p>Your new application is ready.</p>
{% endblock %}
`
