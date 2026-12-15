package foundry_test

import (
	"bytes"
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
	"site/guias.html",
	"site/benchmark.html",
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

var (
	docLinkPattern    = regexp.MustCompile(`(?i)(?:href|src)="([^"]+)"`)
	docIDPattern      = regexp.MustCompile(`(?i)\b(?:id|name)="([^"]+)"`)
	docLangPattern    = regexp.MustCompile(`<html lang="es">`)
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
	if !strings.HasPrefix(target, "site/") && target != "site" {
		return target, fragment
	}
	return target, fragment
}

func TestDocumentationSite(t *testing.T) {
	rootFavicon, err := os.ReadFile("favicon.ico")
	if err != nil {
		t.Fatalf("read root favicon.ico: %v", err)
	}
	if len(rootFavicon) == 0 {
		t.Fatal("root favicon.ico is empty")
	}
	siteFavicon, err := os.ReadFile("site/favicon.ico")
	if err != nil {
		t.Fatalf("read site/favicon.ico: %v", err)
	}
	if !bytes.Equal(rootFavicon, siteFavicon) {
		t.Fatal("site/favicon.ico does not match the provided root favicon.ico")
	}
	if _, err := os.Stat("site/.nojekyll"); err != nil {
		t.Errorf("missing site/.nojekyll: %v", err)
	}
	for _, asset := range []string{"site/assets/site.css", "site/assets/site.js", "site/assets/benchmarks.json"} {
		info, err := os.Stat(asset)
		if err != nil || info.Size() == 0 {
			t.Errorf("missing or empty site asset %s: %v", asset, err)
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
		if !strings.Contains(text, "</html>") || !strings.Contains(text, `id="contenido"`) {
			t.Errorf("%s: incomplete HTML document", page)
		}
		if strings.Contains(page, "/guias/") {
			if strings.Count(text, `class="code-block"`) < 2 {
				t.Errorf("%s: guide has fewer than two code examples", page)
			}
			if !strings.Contains(text, `class="pager"`) {
				t.Errorf("%s: guide has no previous/next navigation", page)
			}
		}
	}
	if strings.Count(pageHTML["site/guias.html"], `class="guide-card"`) < 13 {
		t.Error("guias.html does not list all 13 guides")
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
		if strings.Contains(pageHTML[page], `<script src="http`) || strings.Contains(pageHTML[page], `<link rel="stylesheet" href="http`) {
			t.Errorf("%s: site must not depend on external CSS/JS", page)
		}
	}

	// Required Spanish content: motive, full framework explanation and guides.
	index := pageHTML["site/index.html"]
	for _, want := range []string{"¿Por qué existe Foundry?", "Qué incluye el framework", "Guías prácticas", "Django para Go", "Cero dependencias"} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	documentation := pageHTML["site/documentacion.html"]
	for _, want := range []string{
		"Motivo y diseño", "Núcleo web", "Plantillas", "Formularios", "ORM", "Bases de datos",
		"Migraciones", "Interfaz de administración", "Autenticación y seguridad", "API JSON",
		"Tiempo real y plugins", "Servicios de aplicación", "Internacionalización", "Observabilidad",
		"Apps contrib", "CLI, shell", "Decisiones, límites",
	} {
		if !strings.Contains(documentation, want) {
			t.Errorf("documentacion.html missing section %q", want)
		}
	}
	benchmark := pageHTML["site/benchmark.html"]
	for _, want := range []string{
		"Benchmark HTTP y consumo de memoria", "141.161,21", "36.078,95",
		"req/s", "RSS IDLE", "RSS medio en carga", "Reproducir el benchmark",
		"tools/bench_http.py", "assets/benchmarks.json", "wrk",
	} {
		if !strings.Contains(benchmark, want) {
			t.Errorf("benchmark.html missing %q", want)
		}
	}
	if !strings.Contains(index, "benchmark.html") || !strings.Contains(index, "req/s") {
		t.Error("index.html does not link or summarize the benchmark")
	}
	if _, err := os.Stat("tools/bench_http.py"); err != nil {
		t.Errorf("missing benchmark script tools/bench_http.py: %v", err)
	}
	for _, slug := range []string{
		"primer-proyecto", "modelos-orm", "plantillas-vistas", "formularios", "admin",
		"autenticacion", "api", "tiempo-real", "servicios", "postgres-gis", "pruebas",
		"despliegue", "contrib-extensiones",
	} {
		if !strings.Contains(pageHTML["site/guias.html"], "guias/"+slug+".html") {
			t.Errorf("guias.html does not link guide %s", slug)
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
	for _, path := range []string{
		"/documentacion.html", "/guias.html", "/benchmark.html", "/guias/admin.html",
		"/guias/primer-proyecto.html", "/assets/site.css", "/assets/site.js",
		"/assets/benchmarks.json",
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
