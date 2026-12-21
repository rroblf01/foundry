---
description: Resultados de rendimiento de Foundry: peticiones por segundo con wrk, latencia y consumo de RAM IDLE y bajo carga para el ejemplo del blog con SQLite.
---

# Benchmark HTTP y consumo de memoria

Peticiones por segundo, latencia y RSS de un servidor Foundry real ejecutando el ejemplo del blog con SQLite. Todas las cifras se obtuvieron con `wrk` y el script reproducible `tools/bench_http.py`.

**Configuración:** `wrk -t4 -c100 -d10s` · Go 1.27.5 · Foundry v3.13.0 · SQLite con 20 posts · Linux x86_64 · loopback.

## Resultados

| Endpoint | Peticiones/s | Latencia media | p50 | p99 | Máx. | RSS IDLE | RSS medio en carga | RSS pico |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `GET /healthz` (JSON liveness) | **138.788,55** | 0,92 ms | 0,478 ms | 4,31 ms | 30,43 ms | 23,5 MiB | 35,9 MiB | 40,0 MiB |
| `GET /blog/` (20 posts SQLite + plantilla) | **33.396,74** | 3,04 ms | 3,18 ms | 8,22 ms | 23,53 ms | 24,8 MiB | 39,2 MiB | 40,9 MiB |

Transferencia: 41,96 MB/s en `/healthz` y 148,20 MB/s en `/blog/`. Los resultados JSON completos están en [assets/benchmarks.json](assets/benchmarks.json).

### Throughput

El endpoint ligero supera las 138.000 peticiones/s; la vista completa con consulta ORM, renderizado de 20 artículos y escape HTML supera las 33.000 peticiones/s en un solo proceso (4,9× la medición inicial de 6.820 req/s).

### Memoria en IDLE

23,5 MiB para el servidor recién arrancado con `/healthz` warm-up y 24,8 MiB cuando ya se compiló y ejecutó la plantilla del blog.

### Memoria bajo carga

La media durante los 10 segundos de `wrk` es 35,9–39,2 MiB y el pico muestreado cada 20 ms es 40,0–40,9 MiB. El GC de Go conserva parte del heap; no es un límite máximo.

## Entorno y metodología

### Entorno

- CPU: AMD Ryzen 5 3600 6-Core Processor, 12 hilos visibles.
- SO: Linux 6.18.68-1-lts x86_64.
- Go: `go1.27.5 linux/amd64`; binario construido con `go build` estándar.
- Aplicación: `examples/blog` de Foundry v3.13.0.
- Servidor: `foundry serve --addr 127.0.0.1:18080`.
- Base de datos: SQLite local con 20 posts publicados.
- Middleware del ejemplo: Security, Session, CSRF, Messages y Authentication.
- Cliente de carga: `wrk` en la misma máquina, por loopback.

### Metodología

- Un proceso servidor nuevo para cada endpoint, para que la línea base de IDLE sea representativa.
- `wrk -t4 -c100 -d10s --latency URL`: 4 hilos, 100 conexiones concurrentes durante 10 segundos.
- Warm-up: una petición GET para cargar rutas/plantillas; después `settle` de 1 segundo sin tráfico.
- **IDLE:** mediana de 7 lecturas de `VmRSS` en `/proc/<pid>/status` sin tráfico.
- **En marcha:** muestreo de RSS cada 20 ms durante el test; se reportan media aritmética y pico.
- `/healthz`: handler de liveness que devuelve JSON (mide sobre todo la pila HTTP/middleware).
- `/blog/`: vista real que consulta los 20 posts publicados, los ordena por fecha y renderiza la plantilla `blog/index.html`.

!!! note "Optimizaciones aplicadas"
    Estas cifras incluyen mejoras en Foundry y son reproducibles con el script incluido: reutilización de contexto en bucles de plantilla, omisión de `forloop` cuando no se usa, caché de acceso a campos y de formato/parseo de fechas con límite de 4096 entradas, buffers reutilizados en vistas y sesiones, resolución de rutas sin recompilar expresiones regulares, ordenación sin reflexión y un caché acotado de filas SQLite decodificadas (máximo 2048 filas y 32 tablas) que se invalida ante cualquier escritura.

!!! warning "Son cifras de referencia de este entorno"
    El rendimiento real depende de CPU, red, base de datos, plantillas, middleware, concurrencia y tamaño de los datos. Repite el benchmark en tu hardware con el script incluido.

## Reproducir el benchmark

El script `tools/bench_http.py` orquesta `wrk` y muestrea la memoria del proceso servidor. Está incluido en el repositorio y no tiene dependencias Python externas.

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

Para medir `/healthz`, repite el paso 4 con `--path /healthz` sobre un proceso recién arrancado. También puedes lanzar `wrk` directamente si no necesitas el muestreo de RSS:

```bash title="Terminal"
wrk -t4 -c100 -d10s --latency http://127.0.0.1:18080/blog/
```

Salida del script durante la medición registrada:

```text title="Salida de tools/bench_http.py"
/healthz: 138788.55 req/s, latencia media 0.92 ms, p99 4.31 ms, RSS idle 23.5 MiB, RSS carga media 35.9 MiB, pico 40.0 MiB
/blog/: 33396.74 req/s, latencia media 3.04 ms, p99 8.22 ms, RSS idle 24.8 MiB, RSS carga media 39.2 MiB, pico 40.9 MiB
```

El script también puede ejecutarse con `--json` para guardar todos los campos, y el repositorio incluye además los benchmarks internos de Go para ORM, formularios, migraciones y admin:

```bash title="Terminal"
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations \
  -run '^$' -bench . -benchtime=1x -count=1
```

Consulta el script en [tools/bench_http.py](https://github.com/rroblf01/foundry/blob/main/tools/bench_http.py) y los datos en [assets/benchmarks.json](assets/benchmarks.json).
