---
description: Procesa trabajos en segundo plano, guarda archivos en S3, envía correo con proveedores HTTP y usa caché y búsqueda.
---

# Servicios de aplicación

> Procesa trabajos en segundo plano, guarda archivos en S3, envía correo con proveedores HTTP y usa caché y búsqueda.

!!! abstract "Archivos que vas a crear o modificar"
    - `main.go` — instala el queue con `queue.Install(ctx)` y arranca workers/scheduler.
    - `jobs.go` — registra handlers de trabajos y tareas periódicas.
    - `settings.go` — base de datos, credenciales SMTP/S3 y caché.
    - `tools/` — scripts operativos y el benchmark `tools/bench_http.py`.
    - `media/` — almacenamiento local si no se usa S3.

## 1. Jobs persistentes

```go
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil { log.Fatal(err) }

id, err := queue.Enqueue(ctx, "enviar-bienvenida", []byte(payload),
    jobs.MaxAttempts(5),
    jobs.RunAt(time.Now().Add(time.Minute)),
)
_ = id

worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "enviar-bienvenida": func(ctx context.Context, payload []byte) error {
        return enviarBienvenida(ctx, payload)
    },
})
go func() {
    if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
        log.Println("worker:", err)
    }
}()

// Tareas periódicas
if err := queue.AddSchedule(ctx, "digest-diario", 24*time.Hour, nil, time.Now()); err != nil {
    log.Fatal(err)
}
scheduler := &jobs.Scheduler{Queue: queue, PollInterval: time.Minute}
go func() {
    ticker := time.NewTicker(time.Minute)
    defer ticker.Stop()
    for {
        if _, err := scheduler.RunOnce(ctx); err != nil {
            log.Println("scheduler:", err)
        }
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
        }
    }
}()
```

PostgreSQL reserva trabajo con `FOR UPDATE SKIP LOCKED` y SQLite usa una transacción de escritura, por lo que varios workers son seguros. Los fallos reintentan con backoff exponencial (1s, 2s,... hasta 1h) hasta `MaxAttempts`; `Worker.OnError`, `Worker.RunOnce` y `Worker.Backoff` permiten controlar errores, pruebas y la política de reintentos. Los estados de un trabajo son `pending`, `running`, `done` y `failed`. Las tablas son `foundry_jobs` y `foundry_jobs_schedules`, creadas por `Queue.Install`.

Para tareas que deben ejecutarse en un solo nodo usa `jobs.Singleton` con un `LeaseStore` (`NewInMemoryLeaseStore`, `NewDBLeaseStore(conn)` o `NewRedisLeaseStore(client)`; `DBLeaseStore.Install(ctx)` crea su tabla). Renueva el lease mientras corre, cancela el contexto y devuelve `jobs.ErrLeaseLost` si lo pierde, y expone un `FencingToken` monotónico para proteger escrituras; `TTL` por defecto es `jobs.DefaultLease` (5 minutos). `Singleton.Run` devuelve `ran=false` cuando otro nodo tiene el lease.

## 2. Almacenamiento y S3

```go
storage := files.NewS3Storage("mi-bucket", "eu-west-1", accessKey, secretKey)
storage.Prefix = "uploads"
storage.BaseURL = "https://cdn.example.com/uploads"
files.DefaultStorage = storage

// MinIO / compatible:
storage.Endpoint = "http://127.0.0.1:9000"
storage.PathStyle = true

// Subida directa en streaming (nombre almacenado, bytes, error):
key, written, err := files.StreamToStorage(storage, "uploads", r.Body)
_, _ = key, written
```

El almacenamiento local en disco o memoria también implementa `files.Storage`. S3 usa SigV4 sin SDK externo (admite tokens de sesión), guarda con hash y devuelve la clave con prefijo, y soporta `PresignedURL` (GET/PUT/HEAD hasta 7 días) y subidas multiparte (`UploadMultipart`; `Save` cambia automáticamente por encima de `MultipartThreshold`, 64 MiB por defecto, con `PartSize` de 8 MiB). `Open`, `Delete`, `Exists` y `URL` usan la clave devuelta; `Path` devuelve un error porque los objetos S3 no tienen ruta local.

### Procesamiento de imágenes

`files` también incluye redimensionado y miniaturas con la biblioteca estándar para JPEG, PNG y GIF:

```go
thumb, format, err := files.Thumbnail(content, 320)
banner, format, err := files.Resize(content, files.ResizeOptions{
    Width: 1200, Height: 400, Fit: "cover", Format: "jpeg", Quality: 82,
})
```

`Fit` admite `contain` (por defecto, conserva la proporción dentro del recuadro), `cover` (recorta para llenar) y `fill` (estira). `ImageDimensions` devuelve ancho, alto y formato sin decodificar la imagen completa.

## 3. Email

```go
email.DefaultBackend = &email.SendGrid{APIKey: os.Getenv("SENDGRID_KEY")}
// &email.Mailgun{APIKey: key, Domain: "mg.example.com"}
// &email.Postmark{ServerToken: token}
// Backends incluidos: console, SMTP, locmem y HTTP.

msg := &email.Message{
    From:    "Equipo <equipo@example.com>",
    To:      []string{"user@example.com"},
    Cc:      []string{"copia@example.com"},
    ReplyTo: []string{"soporte@example.com"},
    Subject: "Hola",
    Text:    "Contenido",
    HTML:    "<p>Contenido</p>",
}
err := email.Send(ctx, msg)
```

Los proveedores validan el mensaje, soportan texto/HTML, CC/BCC, Reply-To y adjuntos, y devuelven error en respuestas no 2xx. `Endpoint` sobrescribe la URL de la API para proxies y pruebas. SMTP (`email.SMTPBackend`) incluye TLS (STARTTLS o TLS implícito) y reutilización de conexión; `email.NewAsyncBackend` ofrece envío asíncrono y `email.SendTemplated` plantillas localizadas.

## 4. Caché y búsqueda

```go
store := cache.NewLocMemCache("")
_ = store.Set(ctx, "clave", "valor", 5*time.Minute)
value, ok := store.Get(ctx, "clave")
_, _ = value, ok
ns := cache.NewNamespaceCache(store, "productos:")
_ = ns.Set(ctx, "lista", data, time.Minute)
_ = ns.Clear(ctx)

// Búsqueda portable, SQLite FTS5 o PostgreSQL full-text
resultados, err := search.Filter(foundry.Objects[Post](), "go", "Title", "Body").All(ctx)
posts, err := search.PostgresRanked[Post](ctx, "go", "Title", "Body")
total, err := search.PostgresCount[Post](ctx, "go")
sqlitePosts, err := search.SQLiteRanked[Post](ctx, "go", "Title", "Body")
```

La caché soporta memoria, archivo, base de datos, memcached y redis, con expiración, namespaces, tags, contadores atómicos, invalidación generacional y operaciones bulk. `LocMemCache.MaxBytes` acota memoria con evicción LRU; `TieredCache` combina L1 local y L2 remoto con promoción opcional (`Promote`), degradación ante fallos L2 (`StrictL2` para propagarlos), invalidación Pub/Sub (`SubscribeInvalidation`) y `GetOrSetDistributed` con locks Redis y singleflight local. El cliente Redis tiene pool de conexiones, AUTH/ACL, TLS, selección de base de datos, pipeline, Pub/Sub, scripts Lua y locks con token (`TryLock`/`Unlock`/`Extend`). `RedisCache` admite URLs `redis://`/`rediss://` y usa `SCAN`+`DEL` acotado por prefijo en `Clear`; su `IncrementWindow` implementa con Lua ventanas atómicas usadas por `RateLimit`, `Throttle` y los límites de login. `middleware.PageCache` y `middleware.CacheMiddleware` cubren páginas completas.

La búsqueda portable usa `icontains` OR; con campos vacíos recorre todos los campos de texto (`CharField`, `TextField`, `SlugField`, `EmailField`, `URLField`). SQLite soporta tablas virtuales FTS5 con `MATCH`, `bm25()`, `snippet()`, `highlight()`, tokenizers configurables y `search.SQLiteRanked`; PostgreSQL usa `to_tsvector`/`plainto_tsquery`/`ts_rank` con validación de campos, y `PostgresRankedConfig`/`PostgresCountConfig` permiten elegir otro diccionario (por ejemplo `english` o `spanish`). `MySQLRanked`/`MySQLCount` usan `MATCH ... AGAINST (... IN NATURAL LANGUAGE MODE)` sobre índices FULLTEXT. Para tablas sin FTS5, `search.PortableRanked[T]` filtra con `icontains` y ordena con `search.Rank`, que también reordena un slice ya cargado.

## 5. Más ejemplos: integrar jobs y caché en `main.go`

```go title="main.go"
func main() {
    connection, err := orm.Connection(context.Background(), "default")
    if err != nil {
        log.Fatal(err)
    }
    queue := jobs.NewQueue(connection)
    if err := queue.Install(context.Background()); err != nil {
        log.Fatal(err)
    }

    worker := jobs.NewWorker(queue, map[string]jobs.Handler{
        "enviar-correo": enviarCorreoHandler,
        "procesar-imagen": procesarImagenHandler,
    })
    go worker.Run(context.Background())

    foundry.Execute(Settings)
}
```

```go title="jobs.go"
func encolarBienvenida(ctx context.Context, userID int64) error {
    queue := jobs.NewQueue(mustConnection(ctx))
    payload, _ := json.Marshal(map[string]any{"user_id": userID})
    _, err := queue.Enqueue(ctx, "enviar-correo", payload,
        jobs.MaxAttempts(5),
        jobs.RunAt(time.Now().Add(30*time.Second)),
    )
    return err
}
```

```go title="settings.go"
email.DefaultBackend = &email.SMTPBackend{
    Host:     os.Getenv("SMTP_HOST"),
    Port:     587,
    Username: os.Getenv("SMTP_USER"),
    Password: os.Getenv("SMTP_PASSWORD"),
}
cache.Default = cache.NewLocMemCache("")
```

!!! tip "Probar un handler sin worker"
    Usa `worker.RunOnce(ctx)` en un test o comando CLI; devuelve si procesó un trabajo y errores de la cola/worker. Los fallos del handler se reintentan hasta `MaxAttempts` y se reportan a `Worker.OnError`. Para tareas periódicas usa `queue.AddSchedule` y llama a `scheduler.RunOnce(ctx)` desde tu bucle o cron.
