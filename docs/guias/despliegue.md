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
go run . collectstatic
```

`check --deploy` checks SecretKey, Debug, HSTS, secure cookies, SSL redirection, and headers. Keep secrets in environment variables or a secrets manager.

## 2. Server and reverse proxy

```bash
foundry serve --addr :8443 \
  --tls-cert /etc/tls/fullchain.pem \
  --tls-key /etc/tls/key.pem
```

`serve` offers TLS 1.2+, read/header/idle timeouts, graceful shutdown, static files, and configurable middleware. In front of a reverse proxy, it forwards `Host`, `X-Forwarded-Proto`, and `X-Forwarded-For`; do not buffer SSE/WebSocket endpoints. In development, use `runserver`; never in production.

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

## 4. Docker, systemd, and Kubernetes

```bash
# Imagen multi-etapa, sin root, CGO_ENABLED=0 (APP por defecto examples/blog)
docker build --build-arg APP=. -t ghcr.io/example/miapp:latest .
docker run --rm -e DATABASE_URL=... ghcr.io/example/miapp:latest migrate

# systemd y Kubernetes: recetas incluidas en el repositorio
sudo install -m 0644 deploy/systemd/foundry.service /etc/systemd/system/
kubectl apply -k deploy/kubernetes
```

The final image is distroless with CA certs, tzdata, user 65532, and port 8080. The systemd unit applies `ProtectSystem=strict`, `NoNewPrivileges` and explicit write directories. The Kubernetes manifests include Deployment with two replicas, Service, Ingress, HPA, PDB, Migration Job, and probes to `/healthz` and `/readyz`.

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
FROM golang:1.27 AS build
WORKDIR /src
COPY . .
ARG APP=.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./$APP

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/app /app/app
COPY --from=build /src/$APP /app/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/app"]
CMD ["serve", "--addr", ":8080"]
```

### systemd service

```ini title="deploy/systemd/foundry.service"
[Unit]
Description=Foundry application
After=network.target

[Service]
User=foundry
Group=foundry
WorkingDirectory=/opt/foundry
EnvironmentFile=/etc/foundry/foundry.env
ExecStart=/opt/foundry/app serve --addr :8080
Restart=on-failure
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/opt/foundry/data /opt/foundry/media /opt/foundry/staticfiles

[Install]
WantedBy=multi-user.target
```

### Check health and metrics

```bash title="Terminal"
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/metrics | head
```

