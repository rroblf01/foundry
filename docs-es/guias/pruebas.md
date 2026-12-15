---
description: Escribe pruebas aisladas con SQLite, PostgreSQL o MySQL, carga fixtures, usa factories y ejecuta fuzzing, benchmarks y checks de migraciones.
---

# Pruebas, fixtures y calidad

> Escribe pruebas aisladas con SQLite, PostgreSQL o MySQL, carga fixtures, usa factories y ejecuta fuzzing, benchmarks y checks de migraciones.

!!! abstract "Archivos que vas a crear o modificar"
    - `blog/models_test.go` — pruebas del modelo y del ORM con `testcase.New(t)`.
    - `blog/views_test.go` — pruebas HTTP con `testclient.New(handler)`.
    - `testdata/fixture.json` — fixtures para `env.LoadFixtureData` o `go run . loaddata`.
    - `internal/.../_test.go` — tests unitarios de paquetes internos.
    - `Makefile` — objetivos `test`, `test-race`, `coverage`, `fuzz-smoke` y `verify`.

## 1. Entornos de prueba aislados

```go
func TestCrearPost(t *testing.T) {
    env := testcase.New(t) // SQLite aislado por test, se limpia al terminar
    post := &Post{Title: "Hola", Slug: "hola", Published: true}
    if err := foundry.Create(env.Ctx, post); err != nil { t.Fatal(err) }
    total, err := foundry.Objects[Post]().Count(env.Ctx)
    if err != nil || total != 1 { t.Fatalf("total=%d err=%v", total, err) }
}
```

Opciones de entorno: `WithSQLite(path)`, `WithPostgres(dsn)`, `WithPostgresFromEnv()`, `WithMySQL(dsn)`, `WithMySQLAdmin(adminDSN)`, `WithMySQLFromEnv()`, `WithModels(...)`, `WithMigrations(...)`, `WithoutSchema()`. El entorno crea un esquema/base temporal, lo instala como base por defecto y lo elimina al acabar. `environment.Transaction(t, func(ctx){...})` ejecuta con rollback e incluso revierte si hay pánico.

## 2. Fixtures y factories

```json
[
  {"model":"blog.Post","pk":10,"fields":{"Title":"Hola","Slug":"hola","Published":true}}
]
```

```go
env := testcase.New(t)
env.LoadFixtureData(t, []byte(fixtureJSON))

factory := testcase.NewFactory(t, func(p *Post, seq int) {
    p.Title = fmt.Sprintf("Post %d", seq)
    p.Slug = fmt.Sprintf("post-%d", seq)
})
post := factory.Create(env.Ctx, func(p *Post) { p.Published = true })
lote := factory.CreateMany(env.Ctx, 5)
factory.Reset()
```

Los fixtures soportan claves naturales, relaciones y M2M, transacciones y reset de secuencias; `dumpdata` los exporta. Las factories van de la mano con `testcase.Set(&post, "Title", "nuevo")` para campos de tipos complejos.

## 3. Testclient y checks

```go
client := testclient.New(handler)
resp := client.Get("/blog/")
if resp.StatusCode != 200 { t.Fatalf("status=%d", resp.StatusCode) }
resp = client.Post("/accounts/login/", map[string]string{"username": "admin", "password": "pw"})
// El cliente conserva cookies, sigue redirecciones opcionalmente y resuelve CSRF.
```

```bash
go vet ./...
go test -race -count=1 ./...
go test -coverprofile=/tmp/cover.out ./...
go run . check
```

`testclient` soporta cookies, redirecciones, CSRF y login de sesión. Los checks del proyecto incluyen configuración, modelos, campos y admin; `check --deploy` valida seguridad de producción.

## 4. Fuzzing, benchmarks y migraciones

```bash
# Fuzzers SQLite y binding de formularios
go test ./db/sqlite -run '^$' -fuzz FuzzParseSQL -fuzztime=30s
go test ./db/sqlite -run '^$' -fuzz FuzzDecodeRecord -fuzztime=30s

# Benchmarks (incluye changelist admin con 1M de filas)
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations \
  -run '^$' -bench . -benchtime=1x

# Lint y grafo de migraciones
go run . migrate --lint
go run . showmigrations --graph
```

La integración real usa PostgreSQL 16, PostGIS 16 (oráculo de uniones geométricas), MariaDB 11 y MySQL 8. El umbral de cobertura del repositorio es 68% y la CI ejecuta los 7 jobs más fuzzing y accesibilidad.

## 5. Más ejemplos: test HTTP completo

```go title="blog/views_test.go"
package blog

import (
    "net/http"
    "testing"

    "github.com/rroblf01/foundry/v3/testcase"
    "github.com/rroblf01/foundry/v3/testclient"
)

func TestBlogIndex(t *testing.T) {
    env := testcase.New(t)
    post := &Post{Title: "Hola", Slug: "hola", Body: "Contenido", Published: true}
    if err := foundry.Create(env.Ctx, post); err != nil {
        t.Fatal(err)
    }

    handler := foundry.Patterns(foundry.Include("blog/", URLs))
    client := testclient.New(handler)
    resp := client.Get("/blog/")
    if resp.StatusCode != http.StatusOK {
        t.Fatalf("status = %d", resp.StatusCode)
    }
    if !strings.Contains(resp.Body.String(), "Hola") {
        t.Fatalf("body = %s", resp.Body.String())
    }
}
```

### Ejecutar el conjunto completo

```bash title="Terminal"
go test ./... -count=1
go test -race ./... -count=1
go test -coverprofile=/tmp/cover.out ./...
go run . check
go run . check --deploy
```

!!! tip "SQLite por defecto, PostgreSQL/MySQL cuando haga falta"
    `testcase.New(t)` usa SQLite aislado y rápido. Para integrar con PostgreSQL o MySQL añade las opciones `WithPostgresFromEnv()`/`WithMySQLFromEnv()` y define las variables de entorno en CI.

