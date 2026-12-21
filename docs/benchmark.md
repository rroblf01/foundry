---
description: Foundry performance results: requests per second with wrk, latency and RAM consumption IDLE and under load for the blog example with SQLite.
---

# HTTP benchmark and memory consumption

Requests per second, latency and RSS from a real Foundry server running the blog example with SQLite. All figures were obtained with `wrk` and the `tools/bench_http.py` reproducible script.

**Configuration:** `wrk -t4 -c100 -d10s` · Go 1.27.5 · Foundry v3.13.0 · SQLite with 20 posts · Linux x86_64 · loopback.

## Results

| Endpoint | Requests/s | Average latency | p50 | p99 | Max. | RSS IDLE | Medium RSS on load | RSS peak |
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

### Around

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
These figures include improvements in Foundry and are reproducible with the included script: context reuse in template loops, skipping `forloop` when not used, field access and date formatting/parsing cache with limit of 4096 entries, reused buffers in views and sessions, path resolution without recompiling regular expressions, reflectionless sorting, and a bounded cache of decoded SQLite rows (maximum 2048 rows and 32 tables) that is invalidated by any writing.

!!! warning "These are reference figures for this environment"
Actual performance depends on CPU, network, database, templates, middleware, concurrency, and data size. Repeat the benchmark on your hardware with the included script.

## Play the benchmark

The `tools/bench_http.py` script orchestrates `wrk` and samples the memory of the server process. It is included in the repository and has no external Python dependencies.

```bash title="Terminal"
# 1. Preparar el ejemplo del blog
cd examples/blog
rm -f db.sqlite3
go build -o /tmp/foundry-blog .
go run . migrate
go run . installadmin

# 2. Crear 20 posts publicados (aquí con el shell del proyecto)
{ for i in $(seq 1 20); do
    echo "Post.Objects.Create(map[string]any{\"Title\": \"Post $i\", \"Slug\": \"post-$i\", \"Body\": \"Contenido de prueba\", \"Published\": true})"
  done; echo exit; } | go run . shell >/dev/null

# 3. Arrancar el servidor de producción
/tmp/foundry-blog serve --addr 127.0.0.1:18080 &
SERVER_PID=$!
for i in $(seq 1 50); do curl -fsS http://127.0.0.1:18080/healthz && break; sleep 0.2; done

# 4. Medir (wrk + RSS desde /proc; ejecutar desde examples/blog)
python3 ../../tools/bench_http.py \
  --base-url http://127.0.0.1:18080 \
  --path /blog/ \
  --pid "$SERVER_PID" \
  --threads 4 --connections 100 --duration 10 \
  --json /tmp/bench-blog.json

# 5. Detener el servidor
kill "$SERVER_PID"
```

To measure `/healthz`, repeat step 4 with `--path /healthz` on a newly started process. You can also launch `wrk` directly if you don't need RSS sampling:

```bash title="Terminal"
wrk -t4 -c100 -d10s --latency http://127.0.0.1:18080/blog/
```

Script output during recorded measurement:

```text title="Salida de tools/bench_http.py"
/healthz: 138788.55 req/s, latencia media 0.92 ms, p99 4.31 ms, RSS idle 23.5 MiB, RSS carga media 35.9 MiB, pico 40.0 MiB
/blog/: 33396.74 req/s, latencia media 3.04 ms, p99 8.22 ms, RSS idle 24.8 MiB, RSS carga media 39.2 MiB, pico 40.9 MiB
```

The script can also be run with `--json` to save all fields, and the repository also includes Go's internal benchmarks for ORM, forms, migrations, and admin:

```bash title="Terminal"
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations \
  -run '^$' -bench . -benchtime=1x -count=1
```

See the script in [tools/bench_http.py](https://github.com/rroblf01/foundry/blob/main/tools/bench_http.py) and the data in [assets/benchmarks.json](assets/benchmarks.json).
