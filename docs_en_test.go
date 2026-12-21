package foundry_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func currentFoundryVersion(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("internal/buildinfo/buildinfo.go")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`const\s+Version\s*=\s*"([^"]+)"`).FindStringSubmatch(string(data))
	if len(match) != 2 {
		t.Fatal("could not read buildinfo version")
	}
	return match[1]
}

func TestEnglishDocsSourceAndConfig(t *testing.T) {
	config := string(requireFile(t, "mkdocs.en.yml"))
	for _, want := range []string{
		"docs_dir: docs",
		"language: en",
		"hooks:",
		"mkdocs_en_hooks.py",
		"strict: true",
		"index.md",
		"tutorial.md",
		"orm.md",
		"migrations.md",
		"api.md",
		"admin_guide.md",
		"security_saas.md",
		"services.md",
		"gis.md",
		"scope_and_exclusions.md",
		"versioning.md",
		"audit_and_ecosystem.md",
	} {
		if !strings.Contains(config, want) {
			t.Errorf("mkdocs.en.yml missing %q", want)
		}
	}
	requireFile(t, "mkdocs_en_hooks.py")
	requireFile(t, "docs/index.md")
	requireFile(t, "docs/audit_and_ecosystem.md")
	if !strings.Contains(config, "extra_css:") || !strings.Contains(config, "stylesheets/extra.css") {
		t.Error("mkdocs.en.yml does not load the shared extra.css theme stylesheet")
	}
	esCSS, err := os.ReadFile("docs-es/stylesheets/extra.css")
	if err != nil {
		t.Fatal(err)
	}
	enCSS, err := os.ReadFile("docs/stylesheets/extra.css")
	if err != nil || string(esCSS) != string(enCSS) {
		t.Errorf("English extra.css must match the Spanish theme stylesheet: %v", err)
	}
	esFavicon, _ := os.ReadFile("docs-es/favicon.ico")
	enFavicon, _ := os.ReadFile("docs/favicon.ico")
	if len(esFavicon) == 0 || string(esFavicon) != string(enFavicon) {
		t.Error("English favicon must match docs-es/favicon.ico")
	}
	script := string(requireFile(t, "tools/build_docs_en.py"))
	for _, want := range []string{"versions.json", "FOUNDRY_DOCS_VERSION", "mkdocs.en.yml", "--site-dir"} {
		if !strings.Contains(script, want) {
			t.Errorf("build_docs_en.py missing %q", want)
		}
	}
	audit := string(requireFile(t, "docs/audit_and_ecosystem.md"))
	for _, want := range []string{
		"External security audit",
		"No independent third-party security audit has been completed",
		"Community and ecosystem",
		"require maintainer actions outside this repository",
	} {
		if !strings.Contains(audit, want) {
			t.Errorf("audit_and_ecosystem.md missing %q", want)
		}
	}
	versioning := string(requireFile(t, "docs/versioning.md"))
	for _, want := range []string{"/en/<version>/", "tools/build_docs_en.py", "site/en/versions.json"} {
		if !strings.Contains(versioning, want) {
			t.Errorf("versioning.md missing %q", want)
		}
	}
}

func TestEnglishVersionedSite(t *testing.T) {
	version := currentFoundryVersion(t)
	index := string(requireFile(t, "site/en/index.html"))
	for _, want := range []string{
		"<html lang=\"en\">",
		"Versioned English documentation",
		version + "/",
		"versions.json",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("site/en/index.html missing %q", want)
		}
	}
	versionsData := requireFile(t, "site/en/versions.json")
	var versions []struct {
		Version string `json:"version"`
		URL     string `json:"url"`
		Latest  bool   `json:"latest"`
	}
	if err := json.Unmarshal(versionsData, &versions); err != nil {
		t.Fatalf("versions.json: %v", err)
	}
	found := false
	for _, entry := range versions {
		if entry.Version == version && entry.URL == version+"/" {
			found = true
			if !entry.Latest {
				t.Errorf("version %s is not marked latest", version)
			}
		}
	}
	if !found {
		t.Fatalf("versions.json missing %s: %+v", version, versions)
	}
	latest := string(requireFile(t, "site/en/latest/index.html"))
	if !strings.Contains(latest, "../"+version+"/") {
		t.Errorf("latest redirect does not target %s", version)
	}

	// Every page in the English navigation exists, is English and carries the
	// version banner and internal MkDocs assets.
	config := string(requireFile(t, "mkdocs.en.yml"))
	navPages := regexp.MustCompile(`[A-Za-z0-9_./-]+\.md`).FindAllString(config, -1)
	if len(navPages) < 30 {
		t.Fatalf("English navigation has only %d pages", len(navPages))
	}
	seen := map[string]bool{}
	for _, page := range navPages {
		if seen[page] {
			continue
		}
		seen[page] = true
		htmlPath := filepath.Join("site/en", version, strings.TrimSuffix(page, ".md")+".html")
		data, err := os.ReadFile(htmlPath)
		if err != nil {
			t.Errorf("missing versioned page %s: %v", htmlPath, err)
			continue
		}
		text := string(data)
		if !strings.Contains(text, `<html lang="en"`) {
			t.Errorf("%s missing lang=en", htmlPath)
		}
		if !strings.Contains(text, "<title>") || !strings.Contains(text, "</html>") {
			t.Errorf("%s incomplete HTML document", htmlPath)
		}
		if !strings.Contains(text, "foundry-version-banner") || !strings.Contains(text, "Foundry documentation <strong>v"+version+"</strong>") {
			t.Errorf("%s missing version banner for %s", htmlPath, version)
		}
		if !strings.Contains(text, "All versions") {
			t.Errorf("%s missing version selector link", htmlPath)
		}
		if !strings.Contains(text, `class="foundry-lang-switch"`) || !strings.Contains(text, `hreflang="es"`) {
			t.Errorf("%s missing Spanish language switch", htmlPath)
		}
		if !strings.Contains(text, "stylesheets/extra.css") {
			t.Errorf("%s missing shared theme stylesheet", htmlPath)
		}
		for _, pattern := range []string{
			`<script src="http`,
			`<link rel="stylesheet" href="http`,
		} {
			if match := regexp.MustCompile(pattern).FindString(text); match != "" {
				t.Errorf("%s depends on external asset %q", htmlPath, match)
			}
		}
	}
	for _, slug := range []string{
		"index", "tutorial", "orm", "migrations", "api", "admin_guide",
		"security_saas", "services", "gis", "scope_and_exclusions",
		"versioning", "audit_and_ecosystem",
	} {
		path := filepath.Join("site/en", version, slug+".html")
		requireFile(t, path)
	}
	for _, want := range []string{"versioned directory", "GeomFromText", "SpatiaLite", "Versioning and support"} {
		if !strings.Contains(string(requireFile(t, filepath.Join("site/en", version, "index.html"))), want) {
			t.Errorf("English index missing %q", want)
		}
	}

	// CI and Makefile rebuild the versioned English site.
	workflow := string(requireFile(t, ".github/workflows/pages.yml"))
	for _, want := range []string{"tools/build_docs_en.py --site-dir site/en", "mkdocs build --strict"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("pages workflow missing %q", want)
		}
	}
	makefile := string(requireFile(t, "Makefile"))
	for _, want := range []string{"docs-build-en:", "tools/build_docs_en.py --site-dir site/en", "docs-build:"} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile missing %q", want)
		}
	}

	// Every Spanish page must have an English translation with the same path
	// and the language switch must navigate between both versions.
	err := filepath.Walk("docs-es", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return walkErr
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), "docs-es/")
		enPath := filepath.Join("docs", filepath.FromSlash(rel))
		data, readErr := os.ReadFile(enPath)
		if readErr != nil || len(data) < 100 {
			t.Errorf("missing English translation for Spanish page %s", rel)
		}
		enHTML := filepath.Join("site/en", version, strings.TrimSuffix(rel, ".md")+".html")
		enPage, pageErr := os.ReadFile(enHTML)
		if pageErr != nil {
			t.Errorf("missing built English page %s: %v", enHTML, pageErr)
		} else if !strings.Contains(string(enPage), `hreflang="es"`) {
			t.Errorf("English page %s has no Spanish switch", enHTML)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Spanish pages link back to the matching versioned English page.
	siteIndex := string(requireFile(t, "site/index.html"))
	if !strings.Contains(siteIndex, `class="foundry-lang-switch"`) ||
		!strings.Contains(siteIndex, `en/`+version+`/index.html`) {
		t.Error("Spanish home page is missing the English language switch")
	}
	spanishGuide := string(requireFile(t, "site/guias/api.html"))
	if !strings.Contains(spanishGuide, `class="foundry-lang-switch"`) ||
		!strings.Contains(spanishGuide, `../en/`+version+`/guias/api.html`) {
		t.Error("Spanish guide is missing the English language switch")
	}
}
