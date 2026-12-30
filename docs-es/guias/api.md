---
description: Expón tus modelos como una API REST JSON con serializers, ViewSets, router, autenticación JWT, filtros, paginación y OpenAPI.
---

# API JSON

> Expón tus modelos como una API REST JSON con serializers, ViewSets, router, autenticación JWT, filtros, paginación y OpenAPI.

!!! abstract "Archivos que vas a crear o modificar"
    - `blog/api.go` — serializer, `ViewSet[Post]`, router y handlers OpenAPI/Swagger UI.
    - `urls.go` — monta `router.URLs()`, `/openapi.json` y `/docs/`.
    - `settings.go` — middleware global y origen del secreto JWT.
    - `blog/models.go` — modelo expuesto y validación reutilizada por `ModelForm`.

## 1. Serializer

```go
serializer, err := api.NewSerializer[Post]()
if err != nil { log.Fatal(err) }

// Crear o actualizar desde un mapa (claves snake_case o nombres de campo)
post, err := serializer.Save(ctx, map[string]any{
    "title": "Hola Go", "body": "Contenido", "published": true,
}, nil, false)

payload := serializer.Serialize(post)
```

Los nombres JSON son `snake_case`; las PK, `AutoField`, `auto_now` y `auto_now_add` son de solo lectura. Las claves foráneas se serializan como su PK y la validación reutiliza `ModelForm`.

## 2. ViewSet y router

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

Rutas generadas: `GET/POST /api/posts/` y `GET/PUT/PATCH/DELETE /api/posts/<id>/`. La lista devuelve `{"count","next","previous","results"}`; parámetros `?page`, `?page_size`, `?search=`, `?ordering=` y filtros exactos de `FilterFields`. La conversión de tipos (int/float/bool) es automática.

## 3. Autenticación bearer

```go
jwtAuth := &api.JWTAuth{
    Secret: []byte(os.Getenv("JWT_SECRET")),
    Issuer: "mi-app",
    TTL:    24 * time.Hour,
}
token, err := jwtAuth.Issue("user-42", map[string]any{"role": "editor"})
viewset.Authenticator = jwtAuth

// Proteger handlers sueltos:
protected := api.RequireAuth(jwtAuth, func(w http.ResponseWriter, r *web.Request) {
    // usa api.PrincipalFromContext(r.Context())
})
```

Envía `Authorization: Bearer <token>`. Los tokens HS256 incluyen `sub`, `iat`, `exp` e `iss`; `StaticTokenAuth` sirve tokens opacos para integraciones internas. El principal autenticado queda en `api.PrincipalFromContext`.

### CSRF y APIs con bearer

Los proyectos generados instalan `middleware.CSRF` de forma global, por lo que las peticiones inseguras (`POST`, `PUT`, `PATCH`, `DELETE`) necesitan token CSRF aunque envíen un bearer token. Para rutas API sin estado, exime el prefijo `/api/` manteniendo CSRF en formularios del navegador:

```go
middleware.CSRF{Exempt: func(r *http.Request) bool {
    return strings.HasPrefix(r.URL.Path, "/api/")
}}
```

`Exempt` recibe la petición después de preparar la cookie y el token de contexto, y solo omite la verificación cuando devuelve `true`. En pilas de middleware propias puedes usar `csrf.ProtectWithExempt` directamente. Exime únicamente rutas que usen bearer tokens u otro autenticador que no dependa de cookies.

## 4. OpenAPI y Swagger UI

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

Las respuestas de `ViewSet` negocian JSON (por defecto), XML, YAML y HTML (`?format=xml` o `Accept: application/xml`/`application/yaml`/`text/html`). Los cuerpos XML y YAML se aceptan en altas y ediciones con su `Content-Type`; una petición de navegador recibe la API HTML navegable con visor de respuesta, enlaces de formato y formulario interactivo. `ViewSet.Renderers` restringe formatos y `DisableBrowsableAPI` rechaza HTML. Las relaciones de clave compuesta se serializan como arrays de claves.

El paquete sin dependencias `graphql` ofrece esquemas, resolvers, variables, alias, fragmentos, directivas, mutaciones y handler HTTP (`graphql.NewSchema()`, `graphql.ModelObject[T]`, `schema.Handler()`). Las peticiones `GET` usan `?query=...&variables=...&operationName=...` y los `POST` aceptan JSON (`query`, `variables`, `operationName`) o `application/graphql`.

El documento OpenAPI 3.0 incluye rutas de colección y detalle, parámetros de consulta, respuesta paginada, schemas del modelo, errores y seguridad `bearerAuth` cuando algún ViewSet requiere autenticación. `SwaggerUIOptions.Enabled` decide si `/docs/` se muestra o devuelve `404`. La Swagger UI usa assets embebidos y autoalojados (sin CDN), con scripts externos compatibles con `script-src 'self'`; puedes proteger la ruta con autenticación o un flag de configuración. Las escrituras anidadas de relaciones FK/O2O/M2M de clave simple se activan por relación y campo con `Serializer.AllowNested` y se aplican en una transacción; las relaciones de clave compuesta usan arrays y las escrituras anidadas de clave compuesta usan endpoints propios.

## 5. Más ejemplos: montaje completo y peticiones con curl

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

### Peticiones con token

```bash title="Terminal"
# Genera un token desde el shell o una herramienta interna
TOKEN=$(go run . shell -c '...') # o emite el JWT en tu login

curl -H "Authorization: Bearer $TOKEN" \
  "http://127.0.0.1:8000/api/posts/?search=go&ordering=-created"

curl -X POST \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"title":"Hola API","slug":"hola-api","published":true}' \
  http://127.0.0.1:8000/api/posts/
```

