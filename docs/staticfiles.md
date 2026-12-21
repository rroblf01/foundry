# Static files and manifests

`contrib/staticfiles` discovers static files, collects them into
`Settings.StaticRoot` and can produce content-addressed copies plus a manifest.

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
