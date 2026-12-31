---
description: Foundry performance results: requests per second with wrk, latency and RAM consumption IDLE and under load for the blog example with SQLite.
---

# HTTP benchmark and memory consumption

Requests per second, latency and RSS from a real Foundry server running the blog example with SQLite. All figures were obtained with `wrk` and the `tools/bench_http.py` reproducible script.

**Configuration:** `wrk -t4 -c100 -d10s` · Go 1.27.5 · Foundry v3.13.0 · SQLite with 20 posts · Linux x86_64 · loopback.

!!! info "Historical baseline"
    These figures were recorded on **Foundry v3.13.0**. Later releases include additional performance work (v3.16–v3.19); rerun the included script on the current release for up-to-date numbers on your hardware.

## Compared with Django

The same blog (20 posts in SQLite, the same templates and middleware, 12,012-byte
responses from both) served by Foundry and by Django 6.1.4, each in a container
limited to 2 CPUs, with `wrk -t2 -c50 -d10s`:

| Server | Path | Requests/s | p50 | p99 | Idle memory | Peak memory |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Foundry | `/healthz` | 55,230 | 0.87 ms | 3.17 ms | 9.7 MiB | 17.1 MiB |
| Foundry | `/blog/` | 6,629 | 7.74 ms | 24.01 ms | 9.8 MiB | 25.9 MiB |
| Django (gunicorn) | `/healthz` | 3,466 | 12.25 ms | 78.74 ms | 155.0 MiB | 172.0 MiB |
| Django (gunicorn) | `/blog/` | 435 | 98.31 ms | 401.56 ms | 156.6 MiB | 178.4 MiB |

Django runs under gunicorn with 5 `gthread` workers of 4 threads, `DEBUG=False` and
persistent connections. This is one run, on one machine that also generated the
load; Django's memory depends on the number of workers, and Foundry caches decoded
SQLite rows. With a networked database or views doing more work of their own the
difference will be another. Repeat it with:

```bash
python3 tools/bench_django/run.py
```

## Results

| Endpoint | Requests/s | Average latency | p50 | p99 | Max. | RSS IDLE | Average RSS under load | RSS peak |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `GET /healthz` (JSON liveness) | **138,788.55** | 0.92ms | 0.478ms | 4.31ms | 30.43ms | 23.5 MiB | 35.9 MiB | 40.0 MiB |
| `GET /blog/` (20 SQLite posts + template) | **33,396.74** | 3.04ms | 3.18ms | 8.22ms | 23.53ms | 24.8 MiB | 39.2 MiB | 40.9 MiB |

Transfer: 41.96 MB/s on `/healthz` and 148.20 MB/s on `/blog/`. The full JSON results are in [assets/benchmarks.json](assets/benchmarks.json).

### Throughput

The lightweight endpoint exceeds 138,000 requests/s; the full view with ORM query, 20-item rendering and HTML escaping exceeds 33,000 requests/s in a single process (4.9× the initial measurement of 6,820 req/s).

### Memory in IDLE

23.5 MiB for the server just started with `/healthz` warm-up and 24.8 MiB when the blog template has already been compiled and run.

### Memory under load

The average over the 10 seconds of `wrk` is 35.9–39.2 MiB and the peak sampled every 20 ms is 40.0–40.9 MiB. Go's GC preserves part of the heap; It is not a maximum limit.

## Environment and methodology

### Environment

- CPU: AMD Ryzen 5 3600 6-Core Processor, 12 visible threads.
- OS: Linux 6.18.68-1-lts x86_64.
- Go: `go1.27.5 linux/amd64`; binary built with `go build` standard.
- Application: Foundry `examples/blog` v3.13.0.
- Server: `foundry serve --addr 127.0.0.1:18080`.
- Database: Local SQLite with 20 published posts.
- Example middleware: Security, Session, CSRF, Messages and Authentication.
- Upload client: `wrk` on the same machine, via loopback.

### Methodology

- A new server process for each endpoint, so that the IDLE baseline is representative.
- `wrk -t4 -c100 -d10s --latency URL`: 4 threads, 100 concurrent connections for 10 seconds.
- Warm-up: a GET request to load routes/templates; after `settle` of 1 second without traffic.
- **IDLE:** median of 7 `VmRSS` readings in `/proc/<pid>/status` without traffic.
- **Ongoing:** RSS sampling every 20 ms during the test; arithmetic mean and peak are reported.
- `/healthz`: liveness handler that returns JSON (mainly measures the HTTP/middleware stack).
- `/blog/`: real view that consults the 20 published posts, orders them by date and renders the `blog/index.html` template.

!!! note "Optimizations applied"
    These figures reflect **Foundry v3.13.0** and are reproducible with the included script: context reuse in template loops, skipping `forloop` when not used, field access and date formatting/parsing cache with limit of 4096 entries, reused buffers in views and sessions, path resolution without recompiling regular expressions, reflectionless sorting, and a bounded cache of decoded SQLite rows (maximum 2048 rows and 32 tables) that is invalidated by any writing.

!!! warning "These are reference figures for this environment"
    Actual performance depends on CPU, network, database, templates, middleware, concurrency, and data size. Repeat the benchmark on your hardware with the included script.

## Comparison: Django + Daphne vs Foundry

This comparison runs two equivalent applications serving identical data and
responses: one with **Django 6.1.4 + Daphne 4.2.3 + Channels 4.3.2**
(Python 3.14.10) and one with a **Foundry production binary** built using
`go build -trimpath -tags production -ldflags="-s -w"` (Go 1.27.5).

The comparison was recorded on **2026-12-21** from the repository development
tree at that time (see the metadata in
[assets/benchmark-django.json](assets/benchmark-django.json)). Both applications
expose the same endpoints over loopback and SQLite with 100 products (80 active):

| Endpoint | Work performed |
| --- | --- |
| `GET /healthz` | JSON liveness response, no database |
| `GET /` | Query 20 active products, render an HTML template |
| `GET /api/productos/` | Query count and 20 active products, return JSON |
| `WS /ws/echo/` | Echo WebSocket text messages |

The JSON responses of `/healthz` and `/api/productos/` were verified to be
identical, and `/` HTML is identical after whitespace normalization. Both use
SQLite with the same 100 seeded rows. Django uses its generated default
middleware and apps (Security, Session, Common, CSRF, Authentication, Messages,
Clickjacking, admin/auth) with `DEBUG=False`; Foundry uses the generated
project middleware (Security, Session, CSRF, Messages, Authentication) and
`FOUNDRY_DEBUG=false`. A second Django variant (`Django-min`) uses async views
without middleware as an optimized upper bound, although it does not provide
the same middleware features.

**Method:** `wrk -t4 -c100 -d8s --latency`; median of 3 rounds with a fresh
process per round and endpoint. RSS is sampled every 20 ms from
`/proc/<pid>/status`; startup is measured from process launch until the first
`200` on `/healthz`. Full values are in
[assets/benchmark-django.json](assets/benchmark-django.json).

### HTTP results (median of 3 rounds)

| Framework | Endpoint | Requests/s | Avg latency | p99 | RSS idle | Avg RSS under load | Peak RSS | Startup |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Django + Daphne | `/healthz` | 374.57 | 261.17 ms | 335.61 ms | 79.8 MiB | 95.0 MiB | 97.5 MiB | 0.38 s |
| Django + Daphne | `/` | 204.13 | 472.21 ms | 607.58 ms | 82.0 MiB | 115.3 MiB | 120.4 MiB | 0.38 s |
| Django + Daphne | `/api/productos/` | 213.51 | 453.18 ms | 586.93 ms | 81.3 MiB | 114.7 MiB | 120.2 MiB | 0.40 s |
| Django-min async | `/healthz` | 1,144.25 | 86.83 ms | 148.42 ms | 73.9 MiB | 99.7 MiB | 102.8 MiB | 0.33 s |
| Django-min async | `/` | 298.17 | 326.92 ms | 432.60 ms | 78.4 MiB | 116.6 MiB | 121.6 MiB | 0.34 s |
| Django-min async | `/api/productos/` | 316.11 | 308.75 ms | 434.86 ms | 77.8 MiB | 116.1 MiB | 120.5 MiB | 0.33 s |
| **Foundry** | `/healthz` | **122,148.19** | **1.09 ms** | **5.19 ms** | **21.7 MiB** | **35.5 MiB** | **40.5 MiB** | **0.01 s** |
| **Foundry** | `/` | **20,398.77** | **4.89 ms** | **9.39 ms** | **24.9 MiB** | **38.7 MiB** | **40.7 MiB** | **0.01 s** |
| **Foundry** | `/api/productos/` | **15,870.07** | **6.29 ms** | **12.04 ms** | **24.7 MiB** | **37.8 MiB** | **39.6 MiB** | **0.01 s** |

### Comparison summary

| Endpoint | Foundry vs Django+Daphne req/s | Foundry vs Django-min req/s | RSS idle reduction vs Django |
| --- | ---: | ---: | ---: |
| `/healthz` | **326.1×** | **106.7×** | **3.7× less** |
| `/` | **99.9×** | **68.4×** | **3.3× less** |
| `/api/productos/` | **74.3×** | **50.2×** | **3.3× less** |

Startup to first response was about 32–36× faster with Foundry. Under load,
Foundry used roughly 2.5–3.2× less RSS on average and 2.5–3× less peak RSS.

### WebSocket echo

Node WebSocket client, ~170-byte payload, waiting for each echo response:

| Scenario | Django + Daphne | Foundry |
| --- | ---: | ---: |
| 1 connection, 1,000 messages | 2,446 msg/s · 0.356 ms avg · 0.752 ms p99 | **17,409 msg/s** · **0.055 ms avg** · **0.147 ms p99** |
| 20 connections, 1,000 messages | 3,991 msg/s · 4.361 ms avg · 5.597 ms p99 | **23,737 msg/s** · **0.620 ms avg** · **2.192 ms p99** |

!!! warning "Interpretation"
    These are application-level results on one Linux machine (AMD Ryzen 5 3600,
    12 logical CPUs, loopback, no TLS or reverse proxy). Daphne runs a single
    Python/ASGI process with an event loop, while Foundry uses a native Go
    binary with `net/http` and multi-core goroutines; the difference therefore
    reflects both framework and runtime/server architecture. Repeat the
    comparison on the target deployment hardware and with the target database
    before sizing production capacity.

## Play the benchmark

The `tools/bench_http.py` script orchestrates `wrk` and samples the memory of the server process. It is included in the repository and has no external Python dependencies.

```bash title="Terminal"
# 1. Prepare the blog example
cd examples/blog
rm -f db.sqlite3
go build -o /tmp/foundry-blog .
go run . migrate
go run . installadmin

# 2. Create 20 published posts (here with the project shell)
{ for i in $(seq 1 20); do
    echo "Post.Objects.Create(map[string]any{\"Title\": \"Post $i\", \"Slug\": \"post-$i\", \"Body\": \"Contenido de prueba\", \"Published\": true})"
  done; echo exit; } | go run . shell >/dev/null

# 3. Start the production server
/tmp/foundry-blog serve --addr 127.0.0.1:18080 &
SERVER_PID=$!
for i in $(seq 1 50); do curl -fsS http://127.0.0.1:18080/healthz && break; sleep 0.2; done

# 4. Measure (wrk + RSS from /proc; run from examples/blog)
python3 ../../tools/bench_http.py \
  --base-url http://127.0.0.1:18080 \
  --path /blog/ \
  --pid "$SERVER_PID" \
  --threads 4 --connections 100 --duration 10 \
  --json /tmp/bench-blog.json

# 5. Stop the server
kill "$SERVER_PID"
```

To measure `/healthz`, repeat step 4 with `--path /healthz` on a newly started process. You can also launch `wrk` directly if you don't need RSS sampling:

```bash title="Terminal"
wrk -t4 -c100 -d10s --latency http://127.0.0.1:18080/blog/
```

Script output during recorded measurement:

```text title="Output of tools/bench_http.py"
/healthz: 138788.55 req/s, average latency 0.92 ms, p99 4.31 ms, RSS idle 23.5 MiB, RSS average load 35.9 MiB, peak 40.0 MiB
/blog/: 33396.74 req/s, average latency 3.04 ms, p99 8.22 ms, RSS idle 24.8 MiB, RSS average load 39.2 MiB, peak 40.9 MiB
```

The script can also be run with `--json` to save all fields, and the repository also includes Go's internal benchmarks for templates, middleware, ORM, cache, forms, migrations, and admin:

```bash title="Terminal"
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations ./templates \
  -run '^$' -bench . -benchtime=1x -count=1
```

For comparison runs use `-benchmem -count=5` on an idle machine and keep the
output of each revision; `TestAllocationBudgets` enforces allocation ceilings
in regular `go test` runs. See [Testing](testing.md#benchmarks) for profiles
and the PostgreSQL 17 validation commands; recent performance notes are in
[improvements/benchmarks.md](improvements/benchmarks.md).

See the script in [tools/bench_http.py](https://github.com/rroblf01/foundry/blob/main/tools/bench_http.py) and the data in [assets/benchmarks.json](assets/benchmarks.json).
