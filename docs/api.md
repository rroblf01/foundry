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
- Many-to-many fields serialize as a list of related primary keys and accept a
  list of IDs. `{"id": 3}` is accepted as another way to send a key.
- Nested relation writes are off until you allow them, per relation and field:

  ```go
  err := serializer.AllowNested("owner", api.NestedWrite{
      Create: true, Update: true,
      Fields: []string{"name", "email"},
      Authorize: func(ctx context.Context, existing any) error { return nil },
  })
  ```

  Objects may then create or update the related row in the same transaction,
  setting only those fields; other keys are rejected.
- `SaveWithFiles(ctx, input, uploaded, existing)` binds multipart files;
  `SerializeWithContext`/`SerializeManyWithContext` use the request context
  for M2M lookups.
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

`ViewSet.Pagination` selects the list strategy:

- `"page"` (default): page number pagination with `count`.
- `"cursor"`: opaque keyset cursor on `CursorField` (defaults to the lookup
  field, usually the primary key). Responses contain `next`, `previous` and
  `results`; pass the returned `cursor` query parameter to continue. The cursor
  field should be unique and immutable.
- `"none"`: no pagination, returning `{"results": [...]}`.

`ViewSet.Throttle` limits requests per authenticated principal subject (or
client IP) with a fixed window. Set `Throttle.Cache` to a shared cache backend
for multi-instance enforcement; rejected requests receive `429` and
`Retry-After`.

`Router.Version` prefixes every registered route (for example `"v1"` produces
`/api/v1/posts/`); `RegisterVersion("v2", "posts", viewset)` mounts an explicit
version alongside. Versioned responses include `X-API-Version`.

`ViewSet.LookupField`/`LookupParam` support non-`ID` detail routes.
`ViewSet.Permission` runs after authentication and can implement tenant or
object checks.

## 2.1 Multipart and form requests

Create and update endpoints accept `application/json`,
`application/x-www-form-urlencoded` and `multipart/form-data`. Use multipart
for `FileField`/`ImageField` columns; files are saved through the configured
storage and validation reuses the model form rules. Patches that omit a file
field keep the stored path, and `MaxBodyBytes` caps JSON/multipart bodies
(default 32 MiB).

## 2.2 XML, YAML and browsable API

ViewSet responses negotiate JSON (default), XML, YAML and HTML (`?format=xml`
or `Accept: application/xml`; `application/yaml`, `text/html`). XML and YAML
request bodies are accepted on create/update with the corresponding
`Content-Type`. A browser-style `Accept: text/html` receives a browsable HTML
API with a response viewer, format links and an interactive JSON submit form.
Set `ViewSet.Renderers` to restrict formats or `DisableBrowsableAPI` to reject
HTML responses. Errors use the same negotiated format when produced by the
ViewSet.

Composite-key foreign keys serialize as key arrays and accept arrays in JSON,
XML or YAML (`"ref": ["acme", "a1"]`); single-key relations remain scalar.

## 2.3 GraphQL

The zero-dependency `graphql` package provides schemas, resolvers, variables,
aliases, fragments, directives, mutations and an HTTP handler:

```go
schema := graphql.NewSchema()
postType := graphql.ModelObject[Post]("Post")
schema.RegisterType(postType)
schema.QueryField("post", postType, func(ctx context.Context, _ any, args map[string]any, _ graphql.ResolveInfo) (any, error) {
    return orm.Objects[Post]().Get(ctx, "ID", args["id"])
}, graphql.Argument{Name: "id", Type: graphql.NonNull(graphql.ID)})
root := foundry.Patterns(foundry.Path("graphql/", web.Adapt(schema.Handler())))
```

GET requests use `?query=...&variables=...&operationName=...`; POST accepts
`application/json` (`query`, `variables`, `operationName`) or
`application/graphql`. `ModelObject[T]` builds object fields from a registered
model with scalar, ID, JSON and M2M/list mappings.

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

### CSRF and bearer-token APIs

Generated projects install `middleware.CSRF` globally, so unsafe requests
(`POST`, `PUT`, `PATCH`, `DELETE`) need a CSRF token even when they send a
bearer token. For stateless API routes, exempt the API prefix while keeping
CSRF protection on browser-facing forms:

```go
middleware.CSRF{Exempt: func(r *http.Request) bool {
    return strings.HasPrefix(r.URL.Path, "/api/")
}}
```

`Exempt` receives the request after the CSRF cookie and context token are
prepared, and only skips verification for matching requests. Custom middleware
stacks can use `csrf.ProtectWithExempt` directly. Only exempt routes that rely
on bearer tokens or another non-cookie authenticator; cookie-authenticated
routes must keep CSRF verification.

## 4. OpenAPI and Swagger UI

```go
openAPI := api.OpenAPIOptions{
    Title:   "Example API",
    Version: "1.0.0",
    Servers: []string{"https://example.com"},
}
docsEnabled := os.Getenv("API_DOCS") == "true"
root := foundry.Patterns(
    router.URLs(),
    foundry.Path("openapi.json", router.OpenAPIHandler(openAPI)),
    foundry.Path("docs/", router.SwaggerUIHandler(api.SwaggerUIOptions{
        Enabled: docsEnabled,
        Title:   "Example API docs",
        SpecURL: "/openapi.json",
    })),
)
```

The document includes collection/detail paths, query parameters, paginated
list responses, model schemas, error responses and the `bearerAuth` security
scheme when any ViewSet requires authentication. `OpenAPIHandler` serves JSON
with `X-Content-Type-Options: nosniff` and standard HTML-safe JSON escaping.

Swagger UI is optional and **disabled by default**: `SwaggerUIOptions.Enabled`
controls whether `/docs/` and its assets are served. When false the handler
returns `404`; when true it serves a self-hosted page using embedded Swagger UI
assets (`swagger-ui.css`, `swagger-ui-bundle.js` and the standalone preset)
through the same handler (`?asset=...`), with no CDN or external network
request. Mount the route behind authentication or a feature flag when API
documentation should not be public. The HTML uses external script tags (no
inline scripts), so a strict `script-src 'self'` CSP works; if your CSP blocks
Swagger UI's style injection, allow its stylesheet origin/self as needed.

## 5. Limits

- The serializer targets model fields; arbitrary computed properties can be
  added by post-processing `Serialize` output.
- `PUT` and `PATCH` both keep absent fields unchanged.
- Nested updates require a single-column primary key; composite-key targets
  must be updated through their own endpoints.
- Cursor tokens are opaque but not signed; tampering can only affect
  pagination and invalid values return `400`.
- File uploads accept multipart forms; the API does not support multipart
  nested-relation payloads inside one file field.
- XML and YAML share the JSON serializer validation and limits; browsable HTML
  is a response viewer and submit form, not a full admin replacement.
