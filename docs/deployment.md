# Deployment guide

Foundry builds to a single static binary. This guide covers the container,
systemd and Kubernetes recipes shipped in `deploy/`.

## 1. Container image

The repository `Dockerfile` builds any application module in the tree and runs
it as an unprivileged user:

```sh
docker build -t ghcr.io/example/foundry:latest .
# or build your own module
docker build --build-arg APP=. -t ghcr.io/example/app:latest .
```

- `APP` defaults to `examples/blog`; set it to your module directory.
- The build uses `CGO_ENABLED=0`, `-trimpath` and stripped symbols.
- The runtime image includes CA certificates and tzdata, copies the
  application's `templates`/`static` directories, runs as UID/GID 65532, and
  exposes port 8080.
- Override the command for migrations: `docker run --rm IMAGE migrate`.
- `-e`/`--env-file` provide secrets; never bake them into the image.

## 2. Application settings

Read deployment values at startup:

```go
settings := foundry.Settings{
    SecretKey:    os.Getenv("FOUNDRY_SECRET_KEY"),
    Debug:        false,
    AllowedHosts: []string{"app.example.com"},
    Databases: map[string]foundry.Database{
        "default": {Engine: foundry.EnginePostgres, DSN: os.Getenv("DATABASE_URL")},
    },
    TimeZone:     envOr("FOUNDRY_TIME_ZONE", "UTC"),
    LanguageCode: "en-us",
    StaticURL:    "/static/",
    StaticRoot:   "/app/staticfiles",
}
```

Run `go run . check --deploy` in CI and fail on errors. Keep `Debug=false` and
source `FOUNDRY_SECRET_KEY`/`DATABASE_URL` from a secret manager. In containers
with a finite cgroup v2/v1 memory limit, `serve` automatically applies a soft Go
memory limit of 90% unless `GOMEMLIMIT`/`GOGC` is set; see
[Production](production.md#2-serving).

## 3. Health and readiness

Wire both endpoints into the root URL configuration:

```go
root := foundry.Patterns(
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler()), "healthz"),
    foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
        "database": func(ctx context.Context) error {
            conn, err := orm.Connection(ctx, "default")
            if err != nil {
                return err
            }
            return conn.Ping(ctx)
        },
    })), "readyz"),
)
```

- `/healthz` proves the process is alive.
- `/readyz` checks dependencies and returns JSON plus 503 when one fails.
- Point Kubernetes liveness at `/healthz` and readiness at `/readyz`.
- Keep checks cheap and bounded; never run migrations from a probe.
- For zero-downtime restarts, share a `web.Drain`, mount
  `foundry.ReadinessHandlerWithDrain`, and watch `web.DrainDone` in custom
  streaming handlers; `serve` starts the drain on SIGTERM before graceful
  shutdown. See [Realtime](realtime.md#5-presence-replay-and-graceful-drain).

## 4. systemd

```sh
sudo useradd --system --home /opt/foundry --shell /usr/sbin/nologin foundry
sudo install -d -o foundry -g foundry /opt/foundry/{data,staticfiles,media}
sudo install -m 0644 deploy/systemd/foundry.service /etc/systemd/system/
sudo install -m 0600 deploy/systemd/foundry.env.example /etc/foundry/foundry.env
sudo systemctl daemon-reload
sudo systemctl enable --now foundry
```

Edit `/etc/foundry/foundry.env` first. The unit uses `ProtectSystem=strict`,
`NoNewPrivileges`, a read-only system and explicit `ReadWritePaths`. Adjust
paths if your app writes elsewhere.

## 5. Kubernetes

```sh
kubectl apply -k deploy/kubernetes
kubectl -n foundry create job --from=cronjob/foundry-migrate foundry-migrate-$(date +%s)
kubectl -n foundry rollout status deployment/foundry
```

Before the first rollout:
1. Create the namespace and secret (`secret.example.yaml` is a placeholder).
2. Replace the image in `deployment.yaml` and `migrate-job.yaml`.
3. Apply the ConfigMap/Secret/ServiceAccount.
4. Run the migration Job and confirm success.
5. Apply the Deployment, Service, Ingress, HPA and PDB.

The Deployment runs two replicas by default, `maxUnavailable: 0`, non-root,
read-only root filesystem, dropped capabilities and an `emptyDir` at `/tmp`.
Probes target `/healthz` and `/readyz`. The PDB keeps one pod available during
drains; the HPA scales on CPU.

## 6. Operational checklist

- Run `migrate --plan`/`--lint` in CI; run `migrate` as a release step.
- Back up PostgreSQL/MySQL and uploaded files before destructive migrations.
- Use `serve` behind a TLS proxy; keep `Security{}` and CSRF enabled.
- Scrape metrics and ship structured access logs/audit entries.
- Test rollback with the previous image and a database restore.
- Keep uploaded files on object storage or a persistent volume, not the
  container filesystem.
