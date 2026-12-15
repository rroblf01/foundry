# API guide

Foundry's `api` package provides a DRF-style JSON layer: serializers, view
sets, a router, pagination, filters, bearer authentication and OpenAPI.

## 1. Serializer

```go
serializer, err := api.NewSerializer[Post]()
if err != nil {
    log.Fatal(err)
}
model, err := serializer.Save(ctx, map[string]any{
    "title":     "Hello",
    "body":      "World",
    "published": true,
}, nil, false)
payload := serializer.Serialize(model)
```

- JSON names are snake_case (`CreatedAt` → `created_at`).
- Primary keys, `AutoField`, `auto_now` and `auto_now_add` fields are
  read-only.
- Foreign keys serialize as their target primary key; send the key back to
  update them.
- Scalar fields and foreign keys are exposed. Many-to-many fields are handled
  by the underlying `ModelForm` when present in the form, but the JSON
  serializer does not read or write M2M collections yet.
- Validation reuses `forms.ModelForm`, including choices, relations and model
  validators.

## 2. ViewSet and router

```go
serializer, _ := api.NewSerializer[Post]()
viewset := &api.ViewSet[Post]{
    Serializer:     serializer,
    Queryset:       func(r *web.Request) *orm.QuerySet[Post] { return orm.Objects[Post]() },
    PerPage:        20,
    FilterFields:   []string{"Published", "Author"},
    SearchFields:   []string{"Title", "Body"},
    OrderingFields: []string{"Title", "CreatedAt"},
}

router := api.NewRouter("api")
if err := router.Register("posts", viewset); err != nil {
    log.Fatal(err)
}
root := foundry.Patterns(router.URLs())
```

Routes:

| Method | Path | Action |
|---|---|---|
| `GET` | `/api/posts/` | list |
| `POST` | `/api/posts/` | create |
| `GET` | `/api/posts/{id}/` | retrieve |
| `PUT`/`PATCH` | `/api/posts/{id}/` | update |
| `DELETE` | `/api/posts/{id}/` | delete |

List responses are `{"count", "next", "previous", "results"}`. Query
parameters:

- `page`, `page_size` (clamped by `MaxPerPage`, default 100).
- `search`: `icontains` OR across `SearchFields`.
- `ordering`: comma-separated allowed fields; `-field` is descending.
- Any name in `FilterFields` is an exact filter (`?published=true`,
  `?author=3`). Integer, float and boolean values are converted before the
  query.

`ViewSet.LookupField`/`LookupParam` support non-`ID` detail routes.
`ViewSet.Permission` runs after authentication and can implement tenant or
object checks.

## 3. Authentication

```go
auth := &api.JWTAuth{
    Secret: []byte(os.Getenv("JWT_SECRET")),
    Issuer: "example",
    TTL:    24 * time.Hour,
}
token, _ := auth.Issue("user-42", map[string]any{"role": "editor"})
viewset.Authenticator = auth
```

Send `Authorization: Bearer <token>`. `JWTAuth` implements HS256
issue/verify with `sub`, `iat`, `exp` and `iss`; `StaticTokenAuth` maps opaque
tokens to subjects. `api.RequireAuth(auth, handler)` protects non-ViewSet
handlers. The authenticated `*api.Principal` lives in the request context
(`api.PrincipalFromContext`).

## 4. OpenAPI

```go
document := router.OpenAPI(api.OpenAPIOptions{
    Title:   "Example API",
    Version: "1.0.0",
    Servers: []string{"https://example.com"},
})
root.Handle("/openapi.json", http.HandlerFunc(router.OpenAPIHandler(api.OpenAPIOptions{})))
```

The document includes collection/detail paths, query parameters, paginated
list responses, model schemas, error responses and the `bearerAuth` security
scheme when any ViewSet requires authentication. `OpenAPIHandler` serves JSON
with `X-Content-Type-Options: nosniff` and standard HTML-safe JSON escaping;
Foundry does not bundle a Swagger UI. If you mount one, serve a self-hosted UI
with a CSP, and protect or disable `/openapi.json` in production when the API
surface should not be public.

## 5. Limits

- The serializer targets model fields; arbitrary computed properties can be
  added by post-processing `Serialize` output.
- Nested writes are not supported: send foreign keys, not nested objects.
- `PUT` and `PATCH` both keep absent fields unchanged.
- The API is JSON-only; multipart uploads should use forms or a dedicated
  handler.
