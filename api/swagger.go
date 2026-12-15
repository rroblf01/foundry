package api

import (
	_ "embed"
	"encoding/json"
	"html"
	"net/http"
	"net/url"

	"github.com/rroblf01/foundry/v3/web"
)

//go:embed assets/swagger-ui/swagger-ui.css
var swaggerUICSS []byte

//go:embed assets/swagger-ui/swagger-ui-bundle.js
var swaggerUIBundle []byte

//go:embed assets/swagger-ui/swagger-ui-standalone-preset.js
var swaggerUIStandalonePreset []byte

// SwaggerUIOptions configures the optional Swagger UI handler.
type SwaggerUIOptions struct {
	// Enabled controls whether the UI and its assets are served. The zero
	// value is disabled, so mounting the route is safe until it is explicitly
	// enabled by configuration. A disabled handler returns 404 for every
	// request.
	Enabled bool

	// Title is the HTML document title. It defaults to "Swagger UI".
	Title string

	// SpecURL is the URL of the OpenAPI JSON document loaded by Swagger UI.
	// It defaults to "/openapi.json".
	SpecURL string
}

// SwaggerUIHandler serves an embedded, self-hosted Swagger UI page and its
// assets. The assets are served by the same handler through
// ?asset=swagger-ui.css, ?asset=swagger-ui-bundle.js,
// ?asset=swagger-ui-standalone-preset.js and ?asset=initializer.js, so no
// external CDN or additional route is required.
//
// Mount it at a route such as "docs/" and pass SwaggerUIOptions.Enabled from
// configuration to show or hide the UI. When disabled the handler returns 404.
func (r *Router) SwaggerUIHandler(options SwaggerUIOptions) web.Handler {
	if options.Title == "" {
		options.Title = "Swagger UI"
	}
	if options.SpecURL == "" {
		options.SpecURL = "/openapi.json"
	}
	if !options.Enabled {
		return func(w http.ResponseWriter, req *web.Request) {
			writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Swagger UI is disabled."})
		}
	}

	initializer := swaggerUIInitializer(options.SpecURL)
	return func(w http.ResponseWriter, req *web.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"detail": "Method not allowed."})
			return
		}
		switch req.URL.Query().Get("asset") {
		case "":
			serveSwaggerUIHTML(w, req, options.Title)
		case "swagger-ui.css":
			serveSwaggerUIAsset(w, req, "text/css; charset=utf-8", swaggerUICSS, "public, max-age=3600")
		case "swagger-ui-bundle.js":
			serveSwaggerUIAsset(w, req, "text/javascript; charset=utf-8", swaggerUIBundle, "public, max-age=3600")
		case "swagger-ui-standalone-preset.js":
			serveSwaggerUIAsset(w, req, "text/javascript; charset=utf-8", swaggerUIStandalonePreset, "public, max-age=3600")
		case "initializer.js":
			serveSwaggerUIAsset(w, req, "text/javascript; charset=utf-8", []byte(initializer), "no-store")
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Swagger UI asset not found."})
		}
	}
}

func swaggerUIInitializer(specURL string) string {
	encoded, err := json.Marshal(specURL)
	if err != nil {
		encoded = []byte(`"/openapi.json"`)
	}
	return `window.addEventListener("load", function () {
  window.ui = SwaggerUIBundle({
    url: ` + string(encoded) + `,
    dom_id: "#swagger-ui",
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    plugins: [SwaggerUIBundle.plugins.DownloadUrl],
    layout: "StandaloneLayout",
    deepLinking: true
  });
});
`
}

func serveSwaggerUIHTML(w http.ResponseWriter, req *web.Request, title string) {
	base := req.URL.Path
	if base == "" {
		base = "/docs/"
	}
	asset := func(name string) string {
		return html.EscapeString(base + "?asset=" + url.QueryEscape(name))
	}
	body := `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + html.EscapeString(title) + `</title>
<link rel="stylesheet" href="` + asset("swagger-ui.css") + `">
</head>
<body>
<div id="swagger-ui"></div>
<noscript>Swagger UI requires JavaScript.</noscript>
<script src="` + asset("swagger-ui-bundle.js") + `"></script>
<script src="` + asset("swagger-ui-standalone-preset.js") + `"></script>
<script src="` + asset("initializer.js") + `"></script>
</body>
</html>
`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if req.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func serveSwaggerUIAsset(w http.ResponseWriter, req *web.Request, contentType string, data []byte, cacheControl string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
