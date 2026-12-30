# Static files and manifests

`contrib/staticfiles` discovers static files, collects them into
`Settings.StaticRoot` and can produce content-addressed copies plus a manifest.

With `Debug` enabled, `runserver` serves files straight from `StaticFilesDirs` and
each app's `static/` directory, so `collectstatic` is only needed for production.

## 1. Collect

```go
result, err := staticfiles.Collect(ctx, settings, staticfiles.Options{
    Clear:   true,
    Verbose: true,
})
```

Finders run in order (STATICFILES_DIRS, then app `static/` directories); the
first finder wins. Duplicate destination paths are reported and skipped.

CLI:

```sh
go run . collectstatic --clear
```

## 2. Hashed files and manifest

```go
result, err := staticfiles.Collect(ctx, settings, staticfiles.Options{
    Hashed: true,
})
manifest, err := staticfiles.LoadManifest("staticfiles/staticfiles.json")
url := manifest.URL("css/app.css") // css/app.<hash>.css
```

Or:

```sh
go run . collectstatic --hashed
go run . collectstatic --manifest=manifest.json
```

- Original files are still copied.
- A hashed copy (`name.<12 hex>.ext`) is written next to each original.
- `staticfiles.json` contains `{"paths":{"css/app.css":"css/app.<hash>.css"}}`.
- Dry runs do not write hashed files or a manifest.

## 2.1 Precompressed assets

Add `--precompress` (or `Options{Precompress: true}`) to write gzip `.gz`
siblings for compressible assets (CSS, JS, JSON, SVG, HTML, XML, maps, text,
WASM and similar types). With `--hashed` both the original and hashed copies get
a `.gz` sibling. Dry runs do not write compressed files.

```sh
go run . collectstatic --hashed --precompress
```

`web.StaticServer` checks for an existing `.br` variant first, then `.gz`, based
on `Accept-Encoding` quality values, sets `Content-Encoding` and
`Vary: Accept-Encoding`, and falls back to the identity file. Existing `.br`
files copied into `StaticRoot` are served without requiring an encoder. Served
files still go through `http.ServeContent` with `*os.File`, preserving
`io.ReaderFrom`/sendfile for large assets. Symlinked variants cannot escape
`StaticRoot`.

## 3. Template integration

```go
engine.StaticManifest = manifest
```

```html
<link rel="stylesheet" href="{% static "css/app.css" %}">
```

`{% static %}` returns the hashed path when the manifest contains the name and
the plain path otherwise. Serve the collected directory with long cache headers
from a CDN or reverse proxy; keep the manifest available to every app instance.

## 4. Operational notes

- Run `collectstatic` during the build/release step, not at request time.
- Store `StaticRoot` outside the release directory when using a rolling deploy.
- Upload the collected directory and manifest to object storage/CDN.
- `serve` mounts `StaticRoot` outside session/CSRF/auth middleware, so static
  responses do not create CSRF cookies or load users; they still receive
  security headers, host validation and `Cache-Control`.
- `--clear` removes stale files; use it in clean builds or immutable releases.
