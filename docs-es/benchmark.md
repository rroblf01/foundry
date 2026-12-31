---
description: Resultados de rendimiento de Foundry: peticiones por segundo con wrk, latencia y consumo de RAM IDLE y bajo carga para el ejemplo del blog con SQLite.
---

# Benchmark HTTP y consumo de memoria

Peticiones por segundo, latencia y RSS de un servidor Foundry real ejecutando el ejemplo del blog con SQLite. Todas las cifras se obtuvieron con `wrk` y el script reproducible `tools/bench_http.py`.

**Configuración:** `wrk -t4 -c100 -d10s` · Go 1.27.5 · Foundry v3.13.0 · SQLite con 20 posts · Linux x86_64 · loopback.

!!! info "Línea base histórica"
    Estas cifras se registraron en **Foundry v3.13.0**. Las versiones posteriores incluyen más mejoras de rendimiento (v3.16–v3.19); vuelve a ejecutar el script incluido sobre la versión actual para obtener cifras actualizadas en tu hardware.

## Comparación con Django

El mismo blog (20 artículos en SQLite, las mismas plantillas y middleware, respuestas
de 12.012 bytes en ambos) con Foundry y con Django 6.1.4, cada uno en un contenedor
limitado a 2 CPU, con `wrk -t2 -c50 -d10s`:

| Servidor | Ruta | Peticiones/s | p50 | p99 | Memoria en reposo | Memoria pico |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Foundry | `/healthz` | 55.230 | 0,87 ms | 3,17 ms | 9,7 MiB | 17,1 MiB |
| Foundry | `/blog/` | 6.629 | 7,74 ms | 24,01 ms | 9,8 MiB | 25,9 MiB |
| Django (gunicorn) | `/healthz` | 3.466 | 12,25 ms | 78,74 ms | 155,0 MiB | 172,0 MiB |
| Django (gunicorn) | `/blog/` | 435 | 98,31 ms | 401,56 ms | 156,6 MiB | 178,4 MiB |

Django corre con gunicorn, 5 procesos `gthread` de 4 hilos, `DEBUG=False` y
conexiones persistentes. Es una sola medición, en una máquina y con el generador de
carga en ella; la memoria de Django depende del número de procesos, y Foundry
guarda en caché las filas de SQLite ya decodificadas. Con una base de datos en red o
vistas con más lógica propia, la diferencia será otra. Repítela con:

```bash
python3 tools/bench_django/run.py
```

## Resultados

| Endpoint | Peticiones/s | Latencia media | p50 | p99 | Máx. | RSS IDLE | RSS medio en carga | RSS pico |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `GET /healthz` (JSON liveness) | **138.788,55** | 0,92 ms | 0,478 ms | 4,31 ms | 30,43 ms | 23,5 MiB | 35,9 MiB | 40,0 MiB |
| `GET /blog/` (20 posts SQLite + plantilla) | **33.396,74** | 3,04 ms | 3,18 ms | 8,22 ms | 23,53 ms | 24,8 MiB | 39,2 MiB | 40,9 MiB |

Transferencia: 41,96 MB/s en `/healthz` y 148,20 MB/s en `/blog/`. Los resultados JSON completos están en [assets/benchmarks.json](assets/benchmarks.json).

### Rendimiento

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
    Estas cifras reflejan **Foundry v3.13.0** y son reproducibles con el script incluido: reutilización de contexto en bucles de plantilla, omisión de `forloop` cuando no se usa, caché de acceso a campos y de formato/parseo de fechas con límite de 4096 entradas, buffers reutilizados en vistas y sesiones, resolución de rutas sin recompilar expresiones regulares, ordenación sin reflexión y un caché acotado de filas SQLite decodificadas (máximo 2048 filas y 32 tablas) que se invalida ante cualquier escritura.

!!! warning "Son cifras de referencia de este entorno"
    El rendimiento real depende de CPU, red, base de datos, plantillas, middleware, concurrencia y tamaño de los datos. Repite el benchmark en tu hardware con el script incluido.

## Comparativa: Django + Daphne frente a Foundry

La comparativa se registró el **2026-12-21** a partir del árbol de desarrollo
del repositorio en esa fecha (consulta los metadatos en
[assets/benchmark-django.json](assets/benchmark-django.json)). Se ejecutan dos
aplicaciones equivalentes que sirven los mismos datos y respuestas: una con **Django 6.1.4 + Daphne 4.2.3 + Channels 4.3.2**
(Python 3.14.10) y otra con un **binario de producción de Foundry** construido
con `go build -trimpath -tags production -ldflags="-s -w"` (Go 1.27.5).

Ambas exponen los mismos endpoints por loopback y SQLite con 100 productos
(80 activos):

| Endpoint | Trabajo realizado |
| --- | --- |
| `GET /healthz` | Respuesta JSON de liveness, sin base de datos |
| `GET /` | Consulta 20 productos activos y renderiza una plantilla HTML |
| `GET /api/productos/` | Consulta count y 20 productos activos y devuelve JSON |
| `WS /ws/echo/` | Echo de mensajes WebSocket de texto |

Se verificó que las respuestas JSON de `/healthz` y `/api/productos/` son
idénticas y que el HTML de `/` es idéntico tras normalizar espacios. Ambas usan
SQLite con las mismas 100 filas. Django usa su middleware y apps por defecto
generados por `startproject` (Security, Session, Common, CSRF, Authentication,
Messages, Clickjacking, admin/auth) con `DEBUG=False`; Foundry usa el middleware
del proyecto generado (Security, Session, CSRF, Messages, Authentication) y
`FOUNDRY_DEBUG=false`. La variante `Django-min` usa vistas async sin middleware
como cota superior optimizada, aunque no ofrece las mismas capas de middleware.

**Metodología:** `wrk -t4 -c100 -d8s --latency`; mediana de 3 rondas con un
proceso nuevo por ronda y endpoint. El RSS se muestrea cada 20 ms desde
`/proc/<pid>/status`; el arranque se mide desde el lanzamiento del proceso
hasta el primer `200` en `/healthz`. Los datos completos están en
[assets/benchmark-django.json](assets/benchmark-django.json).

### Resultados HTTP (mediana de 3 rondas)

| Framework | Endpoint | Peticiones/s | Latencia media | p99 | RSS idle | RSS medio en carga | RSS pico | Arranque |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Django + Daphne | `/healthz` | 374,57 | 261,17 ms | 335,61 ms | 79,8 MiB | 95,0 MiB | 97,5 MiB | 0,38 s |
| Django + Daphne | `/` | 204,13 | 472,21 ms | 607,58 ms | 82,0 MiB | 115,3 MiB | 120,4 MiB | 0,38 s |
| Django + Daphne | `/api/productos/` | 213,51 | 453,18 ms | 586,93 ms | 81,3 MiB | 114,7 MiB | 120,2 MiB | 0,40 s |
| Django-min async | `/healthz` | 1.144,25 | 86,83 ms | 148,42 ms | 73,9 MiB | 99,7 MiB | 102,8 MiB | 0,33 s |
| Django-min async | `/` | 298,17 | 326,92 ms | 432,60 ms | 78,4 MiB | 116,6 MiB | 121,6 MiB | 0,34 s |
| Django-min async | `/api/productos/` | 316,11 | 308,75 ms | 434,86 ms | 77,8 MiB | 116,1 MiB | 120,5 MiB | 0,33 s |
| **Foundry** | `/healthz` | **122.148,19** | **1,09 ms** | **5,19 ms** | **21,7 MiB** | **35,5 MiB** | **40,5 MiB** | **0,01 s** |
| **Foundry** | `/` | **20.398,77** | **4,89 ms** | **9,39 ms** | **24,9 MiB** | **38,7 MiB** | **40,7 MiB** | **0,01 s** |
| **Foundry** | `/api/productos/` | **15.870,07** | **6,29 ms** | **12,04 ms** | **24,7 MiB** | **37,8 MiB** | **39,6 MiB** | **0,01 s** |

### Resumen comparativo

| Endpoint | Foundry vs Django+Daphne peticiones/s | Foundry vs Django-min peticiones/s | Reducción RSS idle vs Django |
| --- | ---: | ---: | ---: |
| `/healthz` | **326,1×** | **106,7×** | **3,7× menos** |
| `/` | **99,9×** | **68,4×** | **3,3× menos** |
| `/api/productos/` | **74,3×** | **50,2×** | **3,3× menos** |

El arranque hasta la primera respuesta fue unas 32–36× más rápido con
Foundry. Bajo carga, Foundry usó aproximadamente 2,5–3,2× menos RSS medio y
2,5–3× menos RSS pico.

### Echo WebSocket

Cliente WebSocket en Node, payload de ~170 bytes, esperando respuesta por cada
echo:

| Escenario | Django + Daphne | Foundry |
| --- | ---: | ---: |
| 1 conexión, 1.000 mensajes | 2.446 msg/s · 0,356 ms media · 0,752 ms p99 | **17.409 msg/s** · **0,055 ms media** · **0,147 ms p99** |
| 20 conexiones, 1.000 mensajes | 3.991 msg/s · 4,361 ms media · 5,597 ms p99 | **23.737 msg/s** · **0,620 ms media** · **2,192 ms p99** |

!!! warning "Interpretación"
    Son resultados de aplicación en una sola máquina Linux (AMD Ryzen 5 3600,
    12 CPUs lógicas, loopback, sin TLS ni proxy inverso). Daphne ejecuta un
    único proceso Python/ASGI con event loop, mientras Foundry usa un binario
    nativo Go con `net/http` y goroutines multinúcleo; la diferencia refleja
    tanto el framework como la arquitectura de runtime/servidor. Repite la
    comparativa en el hardware objetivo y con la base de datos objetivo antes
    de dimensionar producción.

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

El script también puede ejecutarse con `--json` para guardar todos los campos, y el repositorio incluye además los benchmarks internos de Go para plantillas, middleware, ORM, caché, formularios, migraciones y admin:

```bash title="Terminal"
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations ./templates \
  -run '^$' -bench . -benchtime=1x -count=1
```

Para comparar revisiones usa `-benchmem -count=5` con la máquina ociosa y conserva la salida; `TestAllocationBudgets` impone techos de asignaciones en `go test`. Consulta la [guía de pruebas](guias/pruebas.md) para perfiles internos y la validación con PostgreSQL 17; las notas recientes de rendimiento están en [improvements/benchmarks.md](https://github.com/rroblf01/foundry/blob/main/docs/improvements/benchmarks.md).

Consulta el script en [tools/bench_http.py](https://github.com/rroblf01/foundry/blob/main/tools/bench_http.py) y los datos en [assets/benchmarks.json](assets/benchmarks.json).
