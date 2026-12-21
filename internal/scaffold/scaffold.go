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
		version = "v3.13.0"
	}
	secret, err := randomSecret()
	if err != nil {
		return err
	}
	vars := map[string]string{
		"module":  module,
		"project": name,
		"secret":  secret,
		"version": version,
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
// edit settings or urls; the caller wires it explicitly.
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
		path.Join(name, "apps.go"):                       render(appApps, vars),
		path.Join(name, "models.go"):                     render(appModels, vars),
		path.Join(name, "views.go"):                      render(appViews, vars),
		path.Join(name, "urls.go"):                       render(appURLs, vars),
		path.Join(name, "admin.go"):                      render(appAdmin, vars),
		path.Join(name, "migrations", "doc.go"):          appMigrations,
		path.Join(name, "templates", name, "index.html"): render(appTemplate, vars),
	}
	return writeProject(dir, files)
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
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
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

# Build artifacts
/{{project}}
*.test
`

const projectMain = `package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"

	_ "{{module}}/blog"
)

func main() {
	engine := templates.New("templates")
	engine.AppDirs = true
	views.Engine = engine
	URLs.SetURLResolver(engine)

	foundry.Execute(Settings)
}
`

const projectSettings = `package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

var sessionManager = sessions.NewCookieManager("{{secret}}")

var Settings = foundry.Settings{
	SecretKey: "{{secret}}",
	Debug:     true,

	InstalledApps: []string{"{{module}}/blog"},

	Databases: map[string]foundry.Database{
		"default": {
			Engine: foundry.EngineSQLite,
			Path:   "db.sqlite3",
		},
	},

	Middleware: []foundry.Middleware{
		middleware.Security{},
		middleware.Session{Manager: sessionManager},
		middleware.CSRF{},
		middleware.Messages{},
		middleware.Authentication{},
	},

	Templates: []foundry.TemplateDir{
		{Dir: "templates", AppDirs: true},
	},

	TimeZone:     "UTC",
	UseTZ:        true,
	LanguageCode: "en-us",

	StaticURL:  "/static/",
	StaticRoot: "staticfiles",

	RootHandler: URLs,
}
`

const projectURLs = `package main

import (
	"github.com/rroblf01/foundry/v3"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/auth"

	"{{module}}/blog"
)

var URLs = foundry.Patterns(
	foundry.Include("blog/", blog.URLs),

	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),

	foundry.Include("admin/", admin.URLs()),
)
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
  </style>
</head>
<body>
<nav>
  <strong><a href="/blog/">Blog</a></strong>
  <a href="/admin/">Admin</a>
  <span style="flex:1"></span>
  {% if user %}<span class="muted">{{ user.Username }}</span>
    <form method="post" action="/accounts/logout/" style="display:inline">{% csrf_token %}<button type="submit">Log out</button></form>
  {% else %}<a href="/accounts/login/">Log in</a>{% endif %}
</nav>
{% for message in messages %}<div class="message {{ message.Level }}">{{ message.Text }}</div>{% endfor %}
<main>{% block content %}{% endblock %}</main>
<footer>Powered by Foundry</footer>
</body>
</html>
`

const projectREADME = "# {{project}}\n\nA Foundry project generated with `foundry startproject`.\n\n## Quick start\n\n```sh\ngo run . check\ngo run . migrate\ngo run . installadmin\ngo run . createsuperuser --username admin --email admin@example.com --password admin\ngo run . runserver\n```\n\nFor production, use `go run . serve --addr :8000` (optionally with `--tls-cert` and `--tls-key`).\n\nOpen http://127.0.0.1:8000/blog/ for the sample application and http://127.0.0.1:8000/admin/ for the admin.\n\n## Layout\n\n```\nmain.go       management entry point (like manage.py)\nsettings.go   configuration\nurls.go       root URL patterns\nblog/         sample application (models, views, admin, migrations)\ntemplates/    project templates\n```\n\n## Development\n\n```sh\ngo run . makemigrations\ngo run . migrate\ngo run . shell\ngo run . showmigrations\n```\n"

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
		VerboseName:  "Posts",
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
