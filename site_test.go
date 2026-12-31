package foundry_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var documentationPages = []string{
	"site/index.html",
	"site/documentacion.html",
	"site/vienes-de-django.html",
	"site/guias.html",
	"site/benchmark.html",
	"site/contribuir.html",
	"site/instalacion-cli.html",
	"site/configuracion.html",
	"site/migraciones.html",
	"site/web-routing-middleware.html",
	"site/seguridad.html",
	"site/internacionalizacion.html",
	"site/arquitectura-interna.html",
	"site/recetas.html",
	"site/referencia-rapida.html",
	"site/faq-solucion-problemas.html",
	"site/versioning.html",
	"site/guias/primer-proyecto.html",
	"site/guias/modelos-orm.html",
	"site/guias/plantillas-vistas.html",
	"site/guias/formularios.html",
	"site/guias/admin.html",
	"site/guias/autenticacion.html",
	"site/guias/api.html",
	"site/guias/tiempo-real.html",
	"site/guias/servicios.html",
	"site/guias/postgres-gis.html",
	"site/guias/pruebas.html",
	"site/guias/despliegue.html",
	"site/guias/contrib-extensiones.html",
}

var guideSlugs = []string{
	"primer-proyecto", "modelos-orm", "plantillas-vistas", "formularios", "admin",
	"autenticacion", "api", "tiempo-real", "servicios", "postgres-gis", "pruebas",
	"despliegue", "contrib-extensiones",
}

var referenceSlugs = []string{
	"instalacion-cli", "configuracion", "migraciones", "web-routing-middleware",
	"seguridad", "internacionalizacion", "arquitectura-interna", "recetas",
	"referencia-rapida", "faq-solucion-problemas",
}

var (
	docLinkPattern    = regexp.MustCompile(`(?i)(?:href|src)="([^"]+)"`)
	docIDPattern      = regexp.MustCompile(`(?i)\b(?:id|name)="([^"]+)"`)
	docLangPattern    = regexp.MustCompile(`<html[^>]*\blang="es"`)
	docTitlePattern   = regexp.MustCompile(`<title>[^<]+</title>`)
	docFaviconPattern = regexp.MustCompile(`<link rel="icon" href="(?:\.\./)?favicon\.ico">`)
)

func isExternalDocLink(link string) bool {
	return strings.HasPrefix(link, "#") || strings.HasPrefix(link, "http://") ||
		strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "mailto:") ||
		strings.HasPrefix(link, "tel:") || strings.HasPrefix(link, "data:") ||
		strings.HasPrefix(link, "javascript:")
}

func resolveSiteReference(page, raw string) (string, string) {
	ref := strings.SplitN(raw, "#", 2)
	pathPart := ref[0]
	fragment := ""
	if len(ref) == 2 {
		fragment = ref[1]
	}
	if idx := strings.IndexByte(pathPart, '?'); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	if pathPart == "" {
		return page, fragment
	}
	target := filepath.Clean(filepath.Join(filepath.Dir(page), pathPart))
	return target, fragment
}

func requireFile(t *testing.T, path string) []byte {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		t.Fatalf("missing or empty file %s: %v", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func TestDocumentationSourceAndMkDocsConfig(t *testing.T) {
	config := string(requireFile(t, "mkdocs.yml"))
	for _, want := range []string{
		"name: material",
		"language: es",
		"docs_dir: docs-es",
		"site_dir: site",
		"use_directory_urls: false",
		"plugins:",
		"- search:",
		"lang: es",
		"mkdocs_hooks.py",
		"instalacion-cli.md",
		"configuracion.md",
		"migraciones.md",
		"web-routing-middleware.md",
		"seguridad.md",
		"internacionalizacion.md",
		"arquitectura-interna.md",
		"recetas.md",
		"referencia-rapida.md",
		"faq-solucion-problemas.md",
	} {
		if !strings.Contains(config, want) {
			t.Errorf("mkdocs.yml missing %q", want)
		}
	}
	requirements := string(requireFile(t, "requirements-docs.txt"))
	for _, want := range []string{"mkdocs==", "mkdocs-material=="} {
		if !strings.Contains(requirements, want) {
			t.Errorf("requirements-docs.txt missing %q", want)
		}
	}
	requireFile(t, "mkdocs_hooks.py")
	gitignore := string(requireFile(t, ".gitignore"))
	if !strings.Contains(gitignore, ".venv-docs/") {
		t.Error(".gitignore does not ignore .venv-docs/")
	}
	requireFile(t, "Makefile")

	for _, path := range []string{
		"docs-es/index.md",
		"docs-es/documentacion.md",
		"docs-es/guias.md",
		"docs-es/benchmark.md",
		"docs-es/contribuir.md",
		"docs-es/assets/benchmarks.json",
		"docs-es/favicon.ico",
		"docs-es/stylesheets/extra.css",
	} {
		requireFile(t, path)
	}
	for _, slug := range referenceSlugs {
		path := "docs-es/" + slug + ".md"
		source := string(requireFile(t, path))
		for _, want := range []string{"---", "description:", "# ", "```"} {
			if !strings.Contains(source, want) {
				t.Errorf("%s missing %q", path, want)
			}
		}
		if fences := strings.Count(source, "```"); fences < 2 {
			t.Errorf("%s has %d code fence markers; wanted at least 2", path, fences)
		}
	}
	for _, slug := range guideSlugs {
		path := "docs-es/guias/" + slug + ".md"
		source := string(requireFile(t, path))
		for _, want := range []string{"# ", "Archivos que vas a crear o modificar", "```", ".go"} {
			if !strings.Contains(source, want) {
				t.Errorf("%s missing %q", path, want)
			}
		}
		if fences := strings.Count(source, "```"); fences < 10 {
			t.Errorf("%s has %d code fence markers; wanted at least 10 (5 examples)", path, fences)
		}
	}

	documentation := string(requireFile(t, "docs-es/documentacion.md"))
	for _, want := range []string{"Mapa de archivos del framework", "### Ejemplo de referencia", "title=\"blog/models.go\""} {
		if !strings.Contains(documentation, want) {
			t.Errorf("docs-es/documentacion.md missing %q", want)
		}
	}
	contributing := string(requireFile(t, "docs-es/contribuir.md"))
	for _, want := range []string{
		"mkdocs.yml", "requirements-docs.txt", "docs-es/index.md", "docs-es/documentacion.md",
		"docs-es/benchmark.md", "docs-es/guias/", "docs-es/assets/benchmarks.json",
		"docs-es/favicon.ico", ".venv-docs", "mkdocs serve", "mkdocs build --strict",
		"mkdocs_hooks.py", ".github/workflows/pages.yml", "plugins:",
		"docs-es/seguridad.md", "docs-es/migraciones.md", "site_test.go",
	} {
		if !strings.Contains(contributing, want) {
			t.Errorf("docs-es/contribuir.md missing %q", want)
		}
	}
}

func TestDocumentationSite(t *testing.T) {
	rootFavicon, err := os.ReadFile("favicon.ico")
	if err != nil {
		t.Fatalf("read root favicon.ico: %v", err)
	}
	if len(rootFavicon) == 0 {
		t.Fatal("root favicon.ico is empty")
	}
	for _, path := range []string{"site/favicon.ico", "docs-es/favicon.ico"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !bytes.Equal(rootFavicon, data) {
			t.Errorf("%s does not match the provided root favicon.ico", path)
		}
	}
	if _, err := os.Stat("site/.nojekyll"); err != nil {
		t.Errorf("missing site/.nojekyll: %v", err)
	}
	requireFile(t, "site/assets/benchmarks.json")
	requireFile(t, "site/sitemap.xml")
	requireFile(t, "site/404.html")
	searchIndexData := requireFile(t, "site/search/search_index.json")
	var searchIndex struct {
		Docs []struct {
			Location string `json:"location"`
			Title    string `json:"title"`
			Text     string `json:"text"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(searchIndexData, &searchIndex); err != nil {
		t.Fatalf("search_index.json is not valid JSON: %v", err)
	}
	if len(searchIndex.Docs) < len(documentationPages) {
		t.Fatalf("search index has %d documents, want at least %d", len(searchIndex.Docs), len(documentationPages))
	}
	searchText := strings.ToLower(string(searchIndexData))
	for _, term := range []string{"swagger", "mkdocs", "sqlite", "postgresql", "csrf", "migraciones", "cldr", "tenant", "csp"} {
		if !strings.Contains(searchText, term) {
			t.Errorf("search index missing term %q", term)
		}
	}
	for _, pattern := range []string{
		"site/assets/stylesheets/main.*.min.css",
		"site/assets/javascripts/bundle.*.min.js",
		"site/assets/javascripts/workers/search.*.min.js",
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) == 0 {
			t.Errorf("missing generated MkDocs asset %s", pattern)
		}
	}

	pageIDs := make(map[string]map[string]bool)
	pageHTML := make(map[string]string)
	for _, page := range documentationPages {
		data, err := os.ReadFile(page)
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		text := string(data)
		pageHTML[page] = text
		ids := make(map[string]bool)
		for _, match := range docIDPattern.FindAllStringSubmatch(text, -1) {
			ids[match[1]] = true
		}
		pageIDs[page] = ids
		if !docLangPattern.MatchString(text) {
			t.Errorf("%s: missing <html lang=\"es\">", page)
		}
		if !docTitlePattern.MatchString(text) {
			t.Errorf("%s: missing <title>", page)
		}
		if !strings.Contains(text, `name="viewport"`) || !strings.Contains(text, `name="description"`) {
			t.Errorf("%s: missing viewport or description metadata", page)
		}
		if !docFaviconPattern.MatchString(text) {
			t.Errorf("%s: missing favicon link to favicon.ico", page)
		}
		if !strings.Contains(text, "</html>") {
			t.Errorf("%s: incomplete HTML document", page)
		}
		if strings.Contains(page, "/guias/") {
			if strings.Count(text, `class="highlight"`) < 5 {
				t.Errorf("%s: guide has fewer than five rendered code examples", page)
			}
			if !strings.Contains(text, "Archivos que vas a crear o modificar") {
				t.Errorf("%s: guide does not list files to create/modify", page)
			}
		}
		for _, slug := range referenceSlugs {
			if page == "site/"+slug+".html" && strings.Count(text, `class="highlight"`) < 1 {
				t.Errorf("%s: reference page has no rendered code examples", page)
			}
		}
		for _, regex := range []*regexp.Regexp{
			regexp.MustCompile(`<script src="http`),
			regexp.MustCompile(`<link rel="stylesheet" href="http`),
		} {
			if regex.MatchString(text) {
				t.Errorf("%s: site must not depend on external CSS/JS", page)
			}
		}
	}

	for _, page := range documentationPages {
		for _, match := range docLinkPattern.FindAllStringSubmatch(pageHTML[page], -1) {
			raw := match[1]
			if isExternalDocLink(raw) {
				if strings.HasPrefix(raw, "#") {
					fragment := strings.TrimPrefix(raw, "#")
					if fragment != "" && !pageIDs[page][fragment] {
						t.Errorf("%s: missing anchor %q", page, raw)
					}
				}
				continue
			}
			target, fragment := resolveSiteReference(page, raw)
			info, err := os.Stat(target)
			if err != nil || info.IsDir() {
				t.Errorf("%s: broken local link %q -> %s", page, raw, target)
				continue
			}
			if fragment != "" && strings.HasSuffix(target, ".html") {
				if ids, ok := pageIDs[target]; ok && !ids[fragment] {
					t.Errorf("%s: link %q points to missing anchor in %s", page, raw, target)
				}
			}
		}
	}

	// Required Spanish content: motive, full framework explanation, guides,
	// file paths, many examples and search assets.
	index := pageHTML["site/index.html"]
	for _, want := range []string{
		"¿Por qué existe Foundry?", "Cómo usar esta documentación", "Encuentra por tarea", "Inicio rápido", "Guías paso a paso", "Django para Go",
		"Cero dependencias", "138.788,55", "33.396,74", "MkDocs", "contribuir.html",
		"Referencia, configuración y ayuda", "instalacion-cli.html", "configuracion.html",
		"migraciones.html", "seguridad.html", "internacionalizacion.html",
		"arquitectura-interna.html", "recetas.html", "referencia-rapida.html",
		"faq-solucion-problemas.html",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	documentation := pageHTML["site/documentacion.html"]
	for _, want := range []string{
		"Motivo y diseño", "Núcleo web", "Plantillas", "Formularios", "ORM", "Bases de datos",
		"Migraciones", "Interfaz de administración", "Autenticación y seguridad", "API JSON",
		"Tiempo real y plugins", "Servicios de aplicación", "Internacionalización", "Observabilidad",
		"Apps contrib", "CLI, shell", "Decisiones, límites", "Mapa de archivos del framework",
		"Ejemplo de referencia",
	} {
		if !strings.Contains(documentation, want) {
			t.Errorf("documentacion.html missing section %q", want)
		}
	}
	if !strings.Contains(index, `class="foundry-lang-switch"`) || !strings.Contains(index, `hreflang="en"`) ||
		!strings.Contains(index, `href="en/index.html"`) {
		t.Error("Spanish index is missing the English language switch")
	}
	if strings.Contains(index, "foundry-version-banner") {
		t.Error("Spanish index still contains the version banner")
	}
	benchmark := pageHTML["site/benchmark.html"]
	for _, want := range []string{
		"Benchmark HTTP y consumo de memoria", "138.788,55", "33.396,74",
		"req/s", "RSS IDLE", "RSS medio en carga", "Reproducir el benchmark",
		"tools/bench_http.py", "assets/benchmarks.json", "wrk",
	} {
		if !strings.Contains(benchmark, want) {
			t.Errorf("benchmark.html missing %q", want)
		}
	}
	contributing := pageHTML["site/contribuir.html"]
	for _, want := range []string{
		"mkdocs.yml", "requirements-docs.txt", ".venv-docs",
		"docs-es/guias/", "Editar la documentación",
	} {
		if !strings.Contains(contributing, want) {
			t.Errorf("contribuir.html missing %q", want)
		}
	}
	for _, slug := range guideSlugs {
		if !strings.Contains(pageHTML["site/guias.html"], "guias/"+slug+".html") {
			t.Errorf("guias.html does not link guide %s", slug)
		}
	}
	for _, slug := range referenceSlugs {
		if !strings.Contains(pageHTML["site/guias.html"], slug+".html") {
			t.Errorf("guias.html does not link reference page %s", slug)
		}
	}
}

func TestDocumentationSiteServesOverHTTP(t *testing.T) {
	server := httptest.NewServer(http.FileServer(http.Dir("site")))
	defer server.Close()

	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "Foundry") {
		t.Fatalf("GET / = %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("index content type = %q", contentType)
	}
	favicon, err := http.Get(server.URL + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	servedFavicon, _ := io.ReadAll(favicon.Body)
	favicon.Body.Close()
	rootFavicon, err := os.ReadFile("favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	if favicon.StatusCode != http.StatusOK || !bytes.Equal(servedFavicon, rootFavicon) {
		t.Fatalf("served favicon status=%d equal=%v", favicon.StatusCode, bytes.Equal(servedFavicon, rootFavicon))
	}
	cssFiles, _ := filepath.Glob("site/assets/stylesheets/main.*.min.css")
	jsFiles, _ := filepath.Glob("site/assets/javascripts/bundle.*.min.js")
	if len(cssFiles) == 0 || len(jsFiles) == 0 {
		t.Fatal("missing generated MkDocs CSS/JS bundles")
	}
	for _, path := range []string{
		"/documentacion.html", "/guias.html", "/benchmark.html", "/contribuir.html",
		"/guias/admin.html", "/guias/primer-proyecto.html", "/assets/benchmarks.json",
		"/search/search_index.json", "/stylesheets/extra.css",
		"/en/index.html", "/en/guias/api.html",
		"/" + filepath.ToSlash(strings.TrimPrefix(cssFiles[0], "site/")),
		"/" + filepath.ToSlash(strings.TrimPrefix(jsFiles[0], "site/")),
	} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d", path, resp.StatusCode)
		}
	}
}

func TestDocumentationPagesWorkflow(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/pages.yml")
	if err != nil {
		t.Fatalf("read pages workflow: %v", err)
	}
	workflow := string(data)
	for _, want := range []string{
		"name: pages",
		"branches: [main]",
		"workflow_dispatch:",
		"pages: write",
		"id-token: write",
		"actions/setup-python@",
		"requirements-docs.txt",
		"mkdocs build --strict",
		"mkdocs build --strict -f mkdocs.en.yml -d site/en",
		"actions/setup-go@",
		"go test -count=1 .",
		"actions/configure-pages@",
		"actions/upload-pages-artifact@",
		"path: site",
		"actions/deploy-pages@",
		"name: github-pages",
		"environment:",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("pages workflow missing %q", want)
		}
	}
}
