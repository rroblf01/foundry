---
description: Expose your models as a JSON REST API with serializers, ViewSets, router, JWT authentication, filters, pagination, and OpenAPI.
---

# JSON API

> Expose your models as a JSON REST API with serializers, ViewSets, router, JWT authentication, filters, pagination, and OpenAPI.

!!! abstract "Files that you are going to create or modify"
    - `blog/api.go` — serializer, `ViewSet[Post]`, router and OpenAPI/Swagger UI handlers.
    - `urls.go` — mounts `router.URLs()`, `/openapi.json` and `/docs/`.
    - `settings.go` — global middleware and source of the JWT secret.
    - `blog/models.go` — exposed model and validation reused by `ModelForm`.

## 1. Serializer

```go
serializer, err := api.NewSerializer[Post]()
if err != nil { log.Fatal(err) }

// Create or update from a map (snake_case keys or field names)
post, err := serializer.Save(ctx, map[string]any{
    "title": "Hello Go", "body": "Content", "published": true,
}, nil, false)

payload := serializer.Serialize(post)
```

The JSON names are `snake_case`; the PKs, `AutoField`, `auto_now`, and `auto_now_add` are read-only. Foreign keys are serialized as their PK, and validation reuses `ModelForm`.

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
if err := router.Register("posts", viewset); err != nil { log.Fatal(err) }
root := router.URLs()
```

Generated routes: `GET/POST /api/posts/` and `GET/PUT/PATCH/DELETE /api/posts/<id>/`. The list returns `{"count","next","previous","results"}`; parameters `?page`, `?page_size`, `?search=`, `?ordering=` and exact filters of `FilterFields`. Type conversion (int/float/bool) is automatic.

## 3. Bearer authentication

```go
jwtAuth := &api.JWTAuth{
    Secret: []byte(os.Getenv("JWT_SECRET")),
    Issuer: "mi-app",
    TTL:    24 * time.Hour,
}
token, err := jwtAuth.Issue("user-42", map[string]any{"role": "editor"})
viewset.Authenticator = jwtAuth

// Protect individual handlers:
protected := api.RequireAuth(jwtAuth, func(w http.ResponseWriter, r *web.Request) {
    // use api.PrincipalFromContext(r.Context())
})
```

Send `Authorization: Bearer <token>`. HS256 tokens include `sub`, `iat`, `exp`, and `iss`; `StaticTokenAuth` serves opaque tokens for internal integrations. The authenticated principal remains in `api.PrincipalFromContext`.

### CSRF and APIs with bearer

The generated projects install `middleware.CSRF` globally, so insecure requests (`POST`, `PUT`, `PATCH`, `DELETE`) need a CSRF token even if they send a bearer token. For stateless API routes, exempt the `/api/` prefix while keeping CSRF in browser forms:

```go
middleware.CSRF{Exempt: func(r *http.Request) bool {
    return strings.HasPrefix(r.URL.Path, "/api/")
}}
```

`Exempt` receives the request after preparing the cookie and the context token, and only skips verification when it returns `true`. In your own middleware stacks, you can use `csrf.ProtectWithExempt` directly. Only exempt routes that use bearer tokens or another authenticator that does not depend on cookies.

## 4. OpenAPI and Swagger UI

```go
openapi := api.OpenAPIOptions{Title: "Mi API", Version: "1.0.0"}
docsEnabled := os.Getenv("API_DOCS") == "true"
root := foundry.Patterns(
    router.URLs(),
    foundry.Path("openapi.json", router.OpenAPIHandler(openapi)),
    foundry.Path("docs/", router.SwaggerUIHandler(api.SwaggerUIOptions{
        Enabled: docsEnabled,
        Title:   "Documentación de mi API",
        SpecURL: "/openapi.json",
    })),
)
```

`ViewSet` responses negotiate JSON (default), XML, YAML and HTML (`?format=xml` or `Accept: application/xml`/`application/yaml`/`text/html`). XML and YAML request bodies are accepted on creates and updates with their `Content-Type`; a browser request receives the browsable HTML API with a response viewer, format links and an interactive form. `ViewSet.Renderers` restricts formats and `DisableBrowsableAPI` rejects HTML. Composite-key relations serialize as key arrays.

The dependency-free `graphql` package provides schemas, resolvers, variables, aliases, fragments, directives, mutations and an HTTP handler (`graphql.NewSchema()`, `graphql.ModelObject[T]`, `schema.Handler()`). `GET` requests use `?query=...&variables=...&operationName=...` and `POST` accepts JSON (`query`, `variables`, `operationName`) or `application/graphql`.

The OpenAPI 3.0 document includes collection and detail paths, query parameters, paginated response, model schemas, errors and `bearerAuth` security when a ViewSet requires authentication. `SwaggerUIOptions.Enabled` decides whether `/docs/` is shown or returns `404`. The Swagger UI uses embedded and self-hosted assets (no CDN), with external scripts compatible with `script-src 'self'`; you can protect the path with authentication or a configuration flag. Nested writes accept objects for simple-key FK/O2O/M2M relations in a transaction; composite-key relations use arrays and composite-key nested writes use dedicated endpoints.

## 5. More examples: complete setup and requests with curl

### `blog/api.go`

```go title="blog/api.go"
func NuevoRouterAPI() *api.Router {
    serializer, err := api.NewSerializer[Post]()
    if err != nil {
        panic(err)
    }
    jwtAuth := &api.JWTAuth{
        Secret:  []byte(os.Getenv("JWT_SECRET")),
        Issuer:  "mi-app",
        TTL:     24 * time.Hour,
    }
    viewset := &api.ViewSet[Post]{
        Serializer:     serializer,
        Queryset:       func(r *web.Request) *orm.QuerySet[Post] { return orm.Objects[Post]() },
        PerPage:        20,
        FilterFields:   []string{"Published"},
        SearchFields:   []string{"Title", "Body"},
        OrderingFields: []string{"Title", "Created"},
        Authenticator:  jwtAuth,
        Permission: func(r *web.Request, p *api.Principal) bool {
            return p != nil && p.Subject != ""
        },
    }
    router := api.NewRouter("api")
    if err := router.Register("posts", viewset); err != nil {
        panic(err)
    }
    return router
}
```

```go title="urls.go"
apiRouter := blog.NuevoRouterAPI()
openAPI := api.OpenAPIOptions{Title: "Blog API", Version: "1.0.0"}
root := foundry.Patterns(
    foundry.Path("openapi.json", apiRouter.OpenAPIHandler(openAPI)),
    foundry.Path("docs/", apiRouter.SwaggerUIHandler(api.SwaggerUIOptions{
        Enabled: os.Getenv("API_DOCS") == "true",
        SpecURL: "/openapi.json",
    })),
    foundry.Include("", apiRouter.URLs()),
)
```

### Requests with token

```bash title="Terminal"
# Generate a token from the shell or an internal tool
TOKEN=$(go run . shell -c '...') # or issue the JWT in your login handler

curl -H "Authorization: Bearer $TOKEN" \
  "http://127.0.0.1:8000/api/posts/?search=go&ordering=-created"

curl -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"title":"Hola API","slug":"hola-api","published":true}' \
  http://127.0.0.1:8000/api/posts/
```

