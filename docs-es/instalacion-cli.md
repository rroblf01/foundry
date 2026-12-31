---
description: Instalación de Foundry, creación de proyectos y apps, estructura de archivos y referencia de todos los comandos de gestión.
---

# Instalación, estructura y comandos

Foundry es un módulo Go sin dependencias externas. Solo necesitas **Go 1.27 o superior**; no hay cgo, servicios que instalar ni paquetes de terceros.

## Instalar y crear un proyecto

```bash title="Terminal"
# Opción 1: ejecutar el generador sin instalarlo
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.20.0 startproject mysite

# Opción 2: instalar el binario en $GOBIN
go install github.com/rroblf01/foundry/v3/cmd/foundry@v3.20.0
foundry startproject mysite

cd mysite
go run . check
go run . migrate
go run . runserver
```

Para añadir una aplicación a un proyecto existente usa el generador `foundry` (no es un comando del proyecto, por eso no aparece en `go run . help`):

```bash title="Terminal"
# con el binario instalado
foundry startapp articulos

# o sin instalarlo
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.20.0 startapp articulos
```

Esto crea `articulos/apps.go`, `articulos/models.go`, `articulos/views.go`, `articulos/urls.go`, `articulos/admin.go`, `articulos/migrations/doc.go` y `articulos/templates/articulos/index.html`. El generador no edita `main.go`, `urls.go` ni `settings.go` para una app normal: añade el import a `main.go`, incluye `"example.com/mysite/articulos"` en `InstalledApps` y monta `articulos.URLs` en `urls.go`.

Para un CRUD server-rendered listo para usar con `--crud`:

```sh
foundry startapp items --crud
go run . migrate
go run . runserver   # /items/
```

`--crud` genera el modelo `Item`, migración, registro en el admin, plantillas accesibles de listado/detalle/formulario/borrado, hoja de estilos CRUD y un router `views.CRUD`. En proyectos creados con `startproject` conecta la app automáticamente en `settings.go` y `urls.go`; la CLI imprime las dos líneas manuales si esos archivos ya estaban personalizados.

## Archivos y responsabilidades

| Ruta | Qué contiene | Cuándo editarla |
| --- | --- | --- |
| `main.go` | Punto de entrada: configura el engine de plantillas y llama a `foundry.Execute(Settings)`. | Al añadir inicializaciones globales o plugins. |
| `settings.go` | `foundry.Settings`: secreto, base de datos, middleware, plantillas, estáticos, i18n, seguridad. | Al cambiar la configuración del proyecto. |
| `urls.go` | Rutas raíz con `foundry.Patterns`, `foundry.Path` e `Include`. | Al añadir vistas, admin o API. |
| `templates/` | Plantillas compartidas (`base.html`). | Para el layout público. |
| `blog/` | App de ejemplo: `models.go`, `views.go`, `urls.go`, `admin.go`, `templates/`, `static/`, `migrations/`. | Para tu dominio. |
| `blog/migrations/` | Migraciones Go generadas por `makemigrations`. | Revisa siempre las migraciones destructivas. |
| `staticfiles/` | Salida de `collectstatic`. | Generada automáticamente; no editar a mano. |
| `db.sqlite3` | Base de datos de desarrollo con SQLite. | Añádela a `.gitignore`; usa PostgreSQL/MySQL en producción. |

`main.go` generado:

```go title="main.go"
package main

import (
    "path/filepath"

    "github.com/rroblf01/foundry/v3"
    "github.com/rroblf01/foundry/v3/contrib/staticfiles"
    "github.com/rroblf01/foundry/v3/templates"
    "github.com/rroblf01/foundry/v3/views"

    _ "example.com/mysite/blog"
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
```

`settings.go` generado lee `FOUNDRY_SECRET_KEY`, `FOUNDRY_DEBUG`,
`FOUNDRY_ALLOWED_HOSTS` (separados por comas), `FOUNDRY_DATABASE_PATH`,
`FOUNDRY_TIME_ZONE`, `FOUNDRY_LANGUAGE_CODE`, `FOUNDRY_STATIC_URL` y
`FOUNDRY_STATIC_ROOT`; `urls.go` monta `/healthz` y `/readyz`. Construye un
binario de producción con:

```sh
FOUNDRY_DEBUG=false FOUNDRY_SECRET_KEY="$(openssl rand -base64 48)" \
  FOUNDRY_ALLOWED_HOSTS=example.com \
  go build -trimpath -tags production -ldflags="-s -w" -o mysite .
go run . collectstatic
./mysite serve --addr :8000
```

La etiqueta `production` elimina los comandos de desarrollo (`runserver`,
`testserver`, `test`, `dbshell`, `shell`) del binario.

## Comandos principales

Todos los comandos de proyecto se ejecutan con `go run . <comando>` (o con el binario compilado). La lista completa está disponible con `go run . help`.

| Comando | Uso | Notas |
| --- | --- | --- |
| `check [--deploy]` | Valida settings, modelos, checks de apps y seguridad de producción. | `--deploy` avisa de `Debug`, `SecretKey`, HSTS, cookies seguras y cabeceras. |
| `runserver [addr:port]` | Servidor de desarrollo. Con `Debug`, recompila y reinicia al cambiar el código; `--noreload` lo desactiva. | No usar en producción. |
| `serve [flags]` | Servidor de producción con TLS, timeouts, estáticos, body limit y rate limit. | Ver tabla de flags abajo. |
| `migrate [app]` | Aplica migraciones. Acepta `--plan`, `--lint`, `--fake`, `--fake-initial`, `--unapply`, `--rollback N`, `--lock-timeout=D`, `--statement-timeout=D`. | Bloqueo entre procesos con `foundry_migration_lock`; los timeouts se mapean a `ApplyOptions.LockWait`/`StatementTimeout`. |
| `makemigrations [app]` | Genera migraciones Go desde los modelos. Acepta `--empty`, `--merge`, `--run-python`, `--squash`, `--no-optimize`, `--check`, `--name`. | Revisa el archivo generado antes de commitear. |
| `showmigrations [app]` | Lista migraciones aplicadas y pendientes. `--plan` y `--graph` muestran plan y grafo. | El grafo detecta ramas y ciclos. |
| `sqlmigrate <app> <name>` | Imprime el SQL de una migración sin aplicarla. | Útil para revisar `AlterField` o índices. |
| `optimizemigration <app> <name>` | Optimiza y reescribe una migración; `--check` solo informa. | Conserva `<name>.go.bak`. |
| `shell [-c line]` | Shell interactivo con modelos precargados o una línea con `-c`. | Ej.: `go run . shell -c 'Post.Objects.Count()'`. |
| `createsuperuser` | Crea un usuario administrador: `--username`, `--email`, `--password`; `--noinput` lee `FOUNDRY_SUPERUSER_USERNAME`/`_EMAIL`/`_PASSWORD`. | Añade `LoginRateLimit` y contraseña robusta en producción. |
| `changepassword [username]` | Cambia la contraseña de un usuario. | Invalida sus sesiones por hash de autenticación. |
| `installadmin` | Crea la tabla de historial del admin. | Solo hace falta sin migraciones; `migrate` la crea. |
| `collectstatic` | Copia estáticos de apps y `StaticFilesDirs` a `StaticRoot`. | `--clear`, `--dry-run`, `--hashed`, `--precompress`, `--manifest=staticfiles.json`. |
| `test` | Ejecuta `go test` desde el proyecto. | Acepta argumentos de `go test`. |
| `testserver` | Carga fixtures y levanta un servidor para pruebas manuales. | `--fixture=posts.json`. |
| `dumpdata` / `loaddata` | Exporta e importa fixtures. | `--format=json|xml|yaml` (autodetección al cargar), claves naturales, M2M y transacciones; `dumpdata --exclude app[.Model]` (`-e`) omite modelos. |
| `inspectdb` | Genera modelos Go a partir de una base SQLite existente. | Útil para adoptar esquemas existentes. |
| `dbshell` | Abre `sqlite3`, `psql` o `mysql` contra la base configurada. | Usa las credenciales de `settings.go`. |
| `flush [--no-input]` | Borra todos los datos, conservando esquema, historial de migraciones y permisos. | Pide confirmación. |
| `sqlflush` | Imprime el SQL que ejecutaría `flush`. | No modifica nada. |
| `diffsettings` | Muestra la configuración en uso con los secretos ocultos. | Para depurar. |
| `sendtestemail direccion` | Envía un correo de prueba con el backend configurado. | Comprueba SMTP. |
| `findstatic nombre` | Muestra qué archivo sirve una ruta estática. | `--first` se detiene en el primero. |
| `startapp nombre [--crud]` | Crea una app desde dentro del proyecto. | Igual que `foundry startapp`. |
| `clearsessions` | Elimina sesiones caducadas de la base de datos. | Programable por cron. |
| `sqlsequencereset` | Genera SQL para reiniciar secuencias PostgreSQL. | Para fixtures que fijan PKs. |
| `createcachetable [--dry-run] [tabla ...]` | Crea las tablas de la caché en base de datos. | Con `CacheBackend: "database"`. |
| `remove_stale_contenttypes` | Elimina content types y permisos de modelos borrados. | `--noinput` para CI. |
| `makemessages` / `compilemessages` | Extrae y compila catálogos `.po`/`.mo`. | Ver la página de internacionalización. |

### Flags de `serve`

```bash title="Terminal"
go run . serve \
  --addr :8443 \
  --tls-cert /etc/tls/fullchain.pem \
  --tls-key /etc/tls/key.pem \
  --read-header-timeout 5s \
  --read-timeout 30s \
  --idle-timeout 120s \
  --shutdown-timeout 10s \
  --max-body-bytes 10485760 \
  --static-max-age 1h \
  --rate-limit 60 --rate-window 1m
```

`--rate-limit-trust-proxy` usa el primer `X-Forwarded-For` cuando hay un proxy inverso confiable. `--write-timeout` queda en 0 por defecto para permitir SSE y streaming.

## Comandos propios

Registra tus comandos desde una función `init` de cualquier paquete que importe el proyecto. Se ejecutan con `go run . <nombre>` y aparecen en `go run . help`, como los `management/commands` de Django. Si devuelven un error, se muestra y el proceso termina con estado 1.

```go title="shop/commands.go"
func init() {
    foundry.RegisterCommand(foundry.Command{
        Name:    "restock",
        Usage:   "restock [units]",
        Summary: "Restock the products that ran out.",
        Run: func(ctx context.Context, env *foundry.CommandEnv, args []string) error {
            n, err := foundry.Objects[Product]().Filter("Stock", 0).Update(ctx, "Stock", 10)
            if err != nil {
                return err
            }
            fmt.Fprintf(env.Out, "%d products restocked\n", n)
            return nil
        },
    })
}
```

## Flujo diario y calidad

```bash title="Terminal"
# desarrollo
go test ./... -count=1
go vet ./...
go run . check
go run . migrate --plan

# antes de commitear / release
gofmt -l .
go test -race ./... -count=1
go mod tidy -diff
go run . check --deploy
```

La regla de **cero dependencias** se comprueba con `deps_test.go`: `go.mod` no debe contener líneas `require`/`replace` y ningún import puede apuntar a un módulo externo.

## Variables de entorno recomendadas

Aunque `settings.go` es código Go, en producción conviene leer los secretos del entorno:

```go title="settings.go"
SecretKey:    os.Getenv("FOUNDRY_SECRET_KEY"),
Debug:        os.Getenv("FOUNDRY_DEBUG") == "true",
Databases: map[string]foundry.Database{
    "default": {
        Engine:   foundry.EnginePostgres,
        Name:     os.Getenv("DB_NAME"),
        User:     os.Getenv("DB_USER"),
        Password: os.Getenv("DB_PASSWORD"),
        Host:     os.Getenv("DB_HOST"),
        Port:     5432,
        Options:  map[string]string{"sslmode": os.Getenv("DB_SSLMODE")},
    },
},
```

!!! tip "Errores de configuración"
    `foundry.Configure` falla al arrancar si `SecretKey` está vacío, si `Debug=false` y la clave tiene menos de 32 caracteres, si falta la base `"default"` o si algún middleware es `nil`. Ejecuta `go run . check` tras cambiar `settings.go`.
