---
description: Prepara Foundry para producción: settings seguros, serve con TLS, proxy inverso, contenedores, systemd, Kubernetes, health checks, métricas y trazas OTLP.
---

# Despliegue y observabilidad

> Prepara Foundry para producción: settings seguros, serve con TLS, proxy inverso, contenedores, systemd, Kubernetes, health checks, métricas y trazas OTLP.

!!! abstract "Archivos que vas a crear o modificar"
    - `settings.go` — configuración de producción leída de variables de entorno.
    - `main.go` — punto de entrada con `foundry.Execute(Settings)`.
    - `urls.go` — rutas `/healthz`, `/readyz` y `/metrics`.
    - `Dockerfile` — imagen multi-etapa sin root con binario estático.
    - `deploy/systemd/foundry.service` — unidad systemd endurecida.
    - `deploy/kubernetes/` — Deployment, Service, Ingress, HPA, PDB y Job de migración.
    - `docker-compose.yml` — composición local con PostgreSQL y el resto de servicios de integración.

## Docker desde un proyecto nuevo

`foundry startproject` genera un `Dockerfile`, un `compose.yaml` con PostgreSQL y
un `.env` con secretos aleatorios:

```sh
docker compose up --build
docker compose run --rm web createsuperuser
```

La aplicación escucha en http://localhost:8080. Antes de exponerla, pon tu dominio
en `FOUNDRY_ALLOWED_HOSTS` y sitúa TLS por delante.

## 1. Settings de producción

```go
settings := foundry.Settings{
    SecretKey:    os.Getenv("FOUNDRY_SECRET_KEY"),
    Debug:        false,
    AllowedHosts: []string{"example.com"},
    Databases: map[string]foundry.Database{
        "default": {
            Engine:   foundry.EnginePostgres,
            Name:     os.Getenv("DB_NAME"),
            User:     os.Getenv("DB_USER"),
            Password: os.Getenv("DB_PASSWORD"),
            Host:     os.Getenv("DB_HOST"),
            Port:     5432,
            Options:  map[string]string{"sslmode": "require"},
        },
    },
    TimeZone:     "UTC",
    UseTZ:        true,
    LanguageCode: "es",
    StaticURL:    "/static/",
    StaticRoot:   "/app/staticfiles",
}
```

Valida antes de desplegar:

```bash
go run . check --deploy
go run . migrate --plan
go run . migrate --lint
go run . migrate
go run . collectstatic --hashed --precompress
```

`check --deploy` comprueba SecretKey, Debug, HSTS, cookies seguras, redirección SSL y cabeceras. Mantén los secretos en variables de entorno o un gestor de secretos.

## 2. Servidor y proxy inverso

Cuando `foundry serve` se ejecuta en un contenedor con límite cgroup v2 (`memory.max`) o v1 (`memory.limit_in_bytes`) finito, configura automáticamente el límite suave de memoria de Go (`debug.SetMemoryLimit`) al 90% del límite del contenedor. Se omite si `GOMEMLIMIT` o `GOGC` están definidos explícitamente, si el runtime ya tiene un límite suave o si el cgroup no tiene límite finito. Define `GOMEMLIMIT` para desactivarlo o ajustarlo manualmente.

```bash
foundry serve --addr :8443 \
  --tls-cert /etc/tls/fullchain.pem \
  --tls-key /etc/tls/key.pem
```

Compila el binario de producción con `-tags production` para excluir los comandos y utilidades de desarrollo (`runserver`, `testserver`, `test`, `dbshell` y `shell`) del artefacto:

```sh
go build -trimpath -tags production -ldflags="-s -w" -o foundry .
```

`serve` ofrece TLS 1.2+, timeouts de lectura/cabeceras/idle, graceful shutdown, archivos estáticos y middleware configurable. Delante de un proxy inverso reenvía `Host`, `X-Forwarded-Proto` y `X-Forwarded-For`; no hagas buffering en endpoints SSE/WebSocket. En desarrollo usa `runserver`; nunca en producción.

## 3. Health checks, métricas y trazas

```go
exporter := observability.NewExporter()
exporter.Endpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
exporter.ServiceName = "miapp"
registry := middleware.NewMetricsRegistry()

root := foundry.Patterns(
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler())),
    foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
        "database": func(ctx context.Context) error {
            conn, err := orm.Connection(ctx, "default")
            if err != nil { return err }
            return conn.Ping(ctx)
        },
    }))),
    foundry.Path("metrics", web.Adapt(registry.Handler())),
)

var handler http.Handler = root
handler = middleware.RequestID{}.Process(handler)
handler = middleware.AccessLog{}.Process(handler)
handler = exporter.Tracing().Process(handler)
handler = exporter.Metrics().Process(handler)
handler = middleware.Metrics{Observe: registry.Observe}.Process(handler)
handler = middleware.Recoverer{}.Process(handler)
_ = handler
```

`/healthz` prueba que el proceso vive; `/readyz` comprueba dependencias y devuelve JSON con 503 si falla alguna. `middleware.Metrics` expone contadores e histogramas en formato Prometheus. `observability.Exporter` envía trazas y métricas OTLP/HTTP JSON, propaga W3C `traceparent` y reintenta con buffer ante fallos. Los logs estructurados y la auditoría completan la observabilidad.

### Consultas lentas, N+1 y métricas internas

`orm.SetQueryObserver` (o `foundry.SetQueryObserver`) registra un hook de consultas y eventos de conexión; está desactivado por defecto y sin coste de asignaciones. `QueryEvent` recibe modelo, tabla, forma SQL redactada con `db.RedactSQL` (literales y placeholders sustituidos por `?`), duración, filas, `PoolWait` y eventos `begin`/`commit`/`rollback`/`connect`/`close`; nunca conserves argumentos ni valores sensibles.

`middleware.SlowQuery` usa el hook para registrar consultas lentas (`Threshold`, por defecto 500ms) y avisar de patrones N+1 (`NPlusOneThreshold`, por defecto 10), con `Explain` opcional limitado por `ExplainInterval`. Se omite en producción cuando `Debug=false` salvo `AllowInProduction: true`.

`observability.StatsHandler` expone bytes/entradas/expulsiones de caché y esperas/uso del pool de base de datos. `observability.Exporter` puede publicar los mismos proveedores como gauges OTLP (`exporter.Caches`, `exporter.Databases`): `foundry.cache.{entries,bytes,evictions,hits,misses}` y `foundry.db.pool.{wait_count,wait_duration,in_use,idle,max_open,...}`. El motor de plantillas puede activar estadísticas opcionales con `engine.EnableTemplateStats(true)` y leer `engine.Stats()`.

El apagado ordenado usa `foundry.NewDrain()`: `ReadinessHandlerWithDrain` devuelve 503 durante el drenado, los handlers SSE/WebSocket observan `web.DrainDone(r.Context())` y las peticiones en curso terminan dentro de `ShutdownTimeout`. Pasa `Drain` en `ProductionOptions` y registra `OnStart` para cerrar salas o recursos propios.

## 4. Docker, systemd y Kubernetes

```bash
# Imagen multi-etapa, sin root, CGO_ENABLED=0 (APP por defecto examples/blog)
docker build --build-arg APP=. -t ghcr.io/example/miapp:latest .
docker run --rm -e DATABASE_URL=... ghcr.io/example/miapp:latest migrate

# systemd y Kubernetes: recetas incluidas en el repositorio
sudo install -m 0644 deploy/systemd/foundry.service /etc/systemd/system/
kubectl apply -k deploy/kubernetes
```

La imagen final usa Alpine 3.20 con CA certs, tzdata, usuario 65532 y puerto 8080. La unidad systemd aplica `ProtectSystem=strict`, `NoNewPrivileges` y directorios de escritura explícitos. Los manifiestos Kubernetes incluyen Deployment con dos réplicas, Service, Ingress, HPA, PDB, Job de migración y probes a `/healthz` y `/readyz`.

## 5. Checklist operativo

- `gofmt`, `go vet`, `go test -race ./...` y `check --deploy` limpios.
- Migraciones revisadas con `--plan`/`--lint`; backups probados antes de cambios destructivos.
- TLS y cabeceras de proxy configurados; `AllowedHosts`, `SecretKey` y cookies seguras activos.
- Archivos estáticos en CDN/proxy y datos subidos en volumen persistente u objeto (S3).
- Métricas scrapeadas, trazas enviadas, logs centralizados y alertas sobre readiness.
- Procedimiento de rollback de binario y restauración de base de datos documentado y probado.

## 6. Más ejemplos: Docker y systemd

### Dockerfile multi-etapa

```dockerfile title="Dockerfile"
# syntax=docker/dockerfile:1

ARG GO_VERSION=1.27
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
ARG APP=examples/blog
COPY . .
RUN cd "/src/${APP}" && \
    CGO_ENABLED=0 go build -trimpath -tags production -ldflags="-s -w" -o /out/foundry . && \
    mkdir -p /out/runtime && \
    find . -type d \( -name templates -o -name static \) -print0 | \
      while IFS= read -r -d "" dir; do \
        mkdir -p "/out/runtime/${dir}" && cp -R "${dir}/." "/out/runtime/${dir}/"; \
      done

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 65532 foundry && \
    adduser -S -u 65532 -G foundry foundry
COPY --from=build /out/foundry /usr/local/bin/foundry
COPY --from=build /out/runtime/ /app/
WORKDIR /app
RUN chown -R foundry:foundry /app
USER foundry
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/foundry"]
CMD ["serve", "--addr", ":8080"]
```

### Servicio systemd

```ini title="deploy/systemd/foundry.service"
[Unit]
Description=Foundry application
Documentation=https://github.com/rroblf01/foundry
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=foundry
Group=foundry
WorkingDirectory=/opt/foundry
EnvironmentFile=-/etc/foundry/foundry.env
ExecStart=/opt/foundry/foundry serve --addr 127.0.0.1:8080
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=3
TimeoutStopSec=30
KillSignal=SIGTERM
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/opt/foundry/data /opt/foundry/staticfiles /opt/foundry/media
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
CapabilityBoundingSet=
AmbientCapabilities=
LockPersonality=true
MemoryDenyWriteExecute=true

[Install]
WantedBy=multi-user.target
```

### Comprobar salud y métricas

```bash title="Terminal"
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/metrics | head
```

