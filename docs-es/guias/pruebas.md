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

# Benchmarks (plantillas, middleware, ORM, caché, admin 1M, formularios, migraciones)
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations ./templates \
  -run '^$' -bench . -benchtime=1x
go test ./benchmarks ./orm ./templates -run '^$' -bench . -benchmem -count=5

# Lint y grafo de migraciones
go run . migrate --lint
go run . showmigrations --graph
```

`TestAllocationBudgets` en `benchmarks/alloc_test.go` falla si las rutas calientes de plantillas/middleware/caché/ORM superan límites holgados de asignaciones; el benchmark del ORM con observador desactivado confirma que no hay asignaciones extra. Para validar contra Btrady y PostgreSQL 17 usa el `replace` local y `go test ./...`/`go test ./market -bench` como se describe en `docs/testing.md#benchmarks`; el método y resultados están en `docs/improvements/benchmarks.md`.

La integración real usa una matriz de PostgreSQL 14/15/16/17 con `pgvector` y extensiones `hstore`/`citext`/`ltree`/`pg_trgm`, PostGIS 14/15/16/17 (oráculo de uniones geométricas), MariaDB 10.11/11 y MySQL 8.0/8.4. El umbral de cobertura del repositorio es 68% y la CI ejecuta matrices de bases de datos, almacenamiento, protocolos de autenticación, caché, accesibilidad, producción con TLS, fuzzing, cobertura y benchmarks.

La suite Playwright + axe de `tools/a11y` cubre el admin y el CRUD público server-rendered (`/posts/`): listado/búsqueda, alta, errores de validación, detalle/edición, confirmación de borrado, rechazo CSRF y reglas axe WCAG. La CI compila con `-tags production`, verifica que `runserver` y `shell` no estén disponibles en el binario de producción y ejecuta la matriz completa de servicios externos en GitHub Actions.

### Pila local de integración

`docker-compose.yml` levanta todos los servicios: PostgreSQL 17 con `pgvector`, PostGIS 16, MariaDB 11, MySQL 8.4, Redis, Memcached, Mailpit, MinIO, S3Mock, mock-oauth2-server, SimpleSAMLphp y OpenLDAP. El script espera cada servicio y siembra el fixture LDAP:

```bash
tools/integration.sh up     # o make integration-up
tools/integration.sh test   # o make integration-test
tools/integration.sh down   # o make integration-down (borra volúmenes)
```

Las pruebas de integración se omiten limpiamente si falta su variable `TEST_*`. Define `TEST_REQUIRE_SERVICES=TEST_DATABASE_URL,TEST_MYSQL_URL` (lista separada por comas) para convertir en fallo la ausencia de una dependencia requerida; la CI lo activa en todos los jobs con servicios.

### Integraciones de protocolo reales

Las pruebas de protocolo están condicionadas por variables de entorno y se omiten si no hay servidor. Cubren envío SMTP con Mailpit, subida/descarga S3, multipart y URLs prefirmadas contra S3Mock y contra MinIO real, descubrimiento OAuth/OIDC + PKCE contra mock-oauth2-server, login SAML SP-initiated contra SimpleSAMLphp, búsqueda/bind LDAP más bind directo por DN contra OpenLDAP y contadores concurrentes reales en Redis/Memcached y `DatabaseCache`. Los comandos `docker run`, la pila `docker compose` y las variables `TEST_*` están documentados en `docs/testing.md` (sección *Protocol integration tests*).

```bash
# Ejemplos de ejecución
TEST_S3_ENDPOINT=http://127.0.0.1:9090 TEST_S3_BUCKET=foundry-test \
  go test ./files -run TestS3StorageIntegration -v
TEST_OIDC_ISSUER=http://127.0.0.1:18081/default \
  go test ./contrib/auth -run TestSocialLoginOIDCIntegration -v
TEST_SAML_IDP_URL=http://127.0.0.1:18082 \
  TEST_SAML_SP_ENTITY_ID=http://127.0.0.1:18083/sp \
  TEST_SAML_SP_ACS_URL=http://127.0.0.1:18083/sp/acs \
  go test ./contrib/auth -run TestSAMLSimpleSAMLphpIntegration -v
TEST_LDAP_URL=ldap://127.0.0.1:1389 TEST_LDAP_BASE_DN=dc=example,dc=com \
  TEST_LDAP_BIND_DN=cn=admin,dc=example,dc=com TEST_LDAP_BIND_PASSWORD=admin \
  TEST_LDAP_USERNAME=alice TEST_LDAP_PASSWORD=secret \
  go test ./contrib/auth -run TestLDAPBackendIntegration -v
```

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

