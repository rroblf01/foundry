---
description: Prepare Foundry for production: secure settings, serve with TLS, reverse proxy, containers, systemd, Kubernetes, health checks, metrics, and OTLP traces.
---

# Deployment and observability

> Prepare Foundry for production: secure settings, serve with TLS, reverse proxy, containers, systemd, Kubernetes, health checks, metrics and OTLP traces.

!!! abstract "Files that you are going to create or modify"
    - `settings.go` — production configuration read from environment variables.
    - `main.go` — entry point with `foundry.Execute(Settings)`.
    - `urls.go` — paths `/healthz`, `/readyz` and `/metrics`.
    - `Dockerfile` — multi-stage image without root with static binary.
    - `deploy/systemd/foundry.service` — hardened systemd unit.
    - `deploy/kubernetes/` — Deployment, Service, Ingress, HPA, PDB and Migration Job.
    - `docker-compose.yml` — Local composition with PostgreSQL and the other integration services.

## Docker from a new project

`foundry startproject` writes a `Dockerfile`, a `compose.yaml` with PostgreSQL and
a `.env` with random secrets:

```sh
docker compose up --build
docker compose run --rm web createsuperuser
```

The application listens on http://localhost:8080. Set `FOUNDRY_ALLOWED_HOSTS` to
your domain before exposing it, and put TLS in front of it.

## 1. Production settings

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

Validate before deploying:

```bash
go run . check --deploy
go run . migrate --plan
go run . migrate --lint
go run . migrate
go run . collectstatic --hashed --precompress
```

`check --deploy` checks SecretKey, Debug, HSTS, secure cookies, SSL redirection, and headers. Keep secrets in environment variables or a secrets manager.

## 2. Server and reverse proxy

When `foundry serve` runs in a container with a finite cgroup v2 (`memory.max`)
or v1 (`memory.limit_in_bytes`) limit, it automatically sets the Go soft memory
limit (`debug.SetMemoryLimit`) to 90% of the container limit. It is skipped when
`GOMEMLIMIT` or `GOGC` is set explicitly, when the runtime already has a soft
limit, or when the cgroup has no finite limit. Set `GOMEMLIMIT` to opt out or
tune it manually.

```bash
foundry serve --addr :8443 \
  --tls-cert /etc/tls/fullchain.pem \
  --tls-key /etc/tls/key.pem
```

Build the production binary with `-tags production` to exclude development
commands and utilities (`runserver`, `testserver`, `test`, `dbshell` and
`shell`) from the artifact:

```sh
go build -trimpath -tags production -ldflags="-s -w" -o foundry .
```

`serve` offers TLS 1.2+, read/header/idle timeouts, graceful shutdown, static
files, and configurable middleware. Behind a reverse proxy, forward `Host`,
`X-Forwarded-Proto` and `X-Forwarded-For`; do not buffer SSE/WebSocket endpoints.
Use `runserver` in development; never in production.

## 3. Health checks, metrics, and traces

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

`/healthz` proves that the process is alive; `/readyz` checks dependencies and returns JSON with 503 if any fail. `middleware.Metrics` exposes counters and histograms in Prometheus format. `observability.Exporter` sends OTLP/HTTP JSON traces and metrics, propagates W3C `traceparent`, and retries with buffering in the event of failures. Structured logs and auditing complete the observability.

### Slow queries, N+1 and internal metrics

`orm.SetQueryObserver` (or `foundry.SetQueryObserver`) registers a query and
connection-event hook; it is disabled by default with no allocation cost.
`QueryEvent` receives the model, table, redacted SQL shape via `db.RedactSQL`
(literals and placeholders replaced with `?`), duration, rows, `PoolWait` and
`begin`/`commit`/`rollback`/`connect`/`close` events; never retain arguments or
sensitive values.

`middleware.SlowQuery` uses the hook to log slow queries (`Threshold`, default
500ms) and warn about N+1 patterns (`NPlusOneThreshold`, default 10), with an
optional `Explain` callback rate-limited by `ExplainInterval`. It is skipped in
production when `Debug=false` unless `AllowInProduction: true`.

`observability.StatsHandler` exposes cache bytes/entries/evictions and database
pool wait/usage. `observability.Exporter` can publish the same providers as
OTLP gauges (`exporter.Caches`, `exporter.Databases`):
`foundry.cache.{entries,bytes,evictions,hits,misses}` and
`foundry.db.pool.{wait_count,wait_duration,in_use,idle,max_open,...}`. The
template engine can enable optional stats with `engine.EnableTemplateStats(true)`
and read `engine.Stats()`.

Graceful shutdown uses `foundry.NewDrain()`: `ReadinessHandlerWithDrain`
returns 503 while draining, SSE/WebSocket handlers watch
`web.DrainDone(r.Context())`, and in-flight requests finish within
`ShutdownTimeout`. Pass `Drain` in `ProductionOptions` and register `OnStart`
to close rooms or release your own resources.

## 4. Docker, systemd, and Kubernetes

```bash
# Multi-stage image, non-root, CGO_ENABLED=0 (APP defaults to examples/blog)
docker build --build-arg APP=. -t ghcr.io/example/miapp:latest .
docker run --rm -e DATABASE_URL=... ghcr.io/example/miapp:latest migrate

# systemd and Kubernetes: recipes included in the repository
sudo install -m 0644 deploy/systemd/foundry.service /etc/systemd/system/
kubectl apply -k deploy/kubernetes
```

The final image uses Alpine 3.20 with CA certs, tzdata, user 65532 and port 8080. The systemd unit applies `ProtectSystem=strict`, `NoNewPrivileges` and explicit write directories. The Kubernetes manifests include Deployment with two replicas, Service, Ingress, HPA, PDB, Migration Job, and probes to `/healthz` and `/readyz`.

## 5. Operational checklist

- `gofmt`, `go vet`, `go test -race ./...` and `check --deploy` clean.
- Migrations reviewed with `--plan`/`--lint`; backups tested before destructive changes.
- TLS and proxy headers configured; `AllowedHosts`, `SecretKey` and secure cookies enabled.
- Static files in CDN/proxy and data uploaded in persistent volume or object (S3).
- Scraped metrics, sent traces, centralized logs, and readiness alerts.
- Documented and tested binary rollback and database restoration procedure.

## 6. More examples: Docker and systemd

### Multi-stage Dockerfile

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

### systemd service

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

### Check health and metrics

```bash title="Terminal"
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/metrics | head
```

