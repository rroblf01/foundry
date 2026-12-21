package foundry_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var languageSwitchHref = regexp.MustCompile(`class="foundry-lang-switch" href="([^"]+)"`)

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
	if _, err := os.Stat("tools/build_docs_en.py"); !os.IsNotExist(err) {
		t.Error("versioned English docs builder tools/build_docs_en.py should be removed")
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
	for _, want := range []string{"site/en/", "mkdocs.en.yml", "no per-version"} {
		if !strings.Contains(versioning, want) {
			t.Errorf("versioning.md missing %q", want)
		}
	}
}

func TestEnglishDocumentationSite(t *testing.T) {
	index := string(requireFile(t, "site/en/index.html"))
	for _, want := range []string{
		`<html lang="en"`,
		"Django for Go",
		"Measured benchmark",
		"GeomFromText",
		"SpatiaLite",
		"Versioning and support",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("site/en/index.html missing %q", want)
		}
	}
	for _, unwanted := range []string{"foundry-version-banner", "All versions", "Versioned English documentation"} {
		if strings.Contains(index, unwanted) {
			t.Errorf("site/en/index.html still contains versioned documentation marker %q", unwanted)
		}
	}
	for _, stale := range []string{
		"site/en/versions.json",
		"site/en/latest",
		"site/en/3.13.0",
		"site/en/3.12.0",
	} {
		if _, err := os.Stat(stale); !os.IsNotExist(err) {
			t.Errorf("stale versioned documentation artifact exists: %s", stale)
		}
	}

	// Every page in the English navigation exists under /en/ and carries the
	// language switch back to Spanish and the shared theme assets.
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
		htmlPath := filepath.Join("site/en", strings.TrimSuffix(page, ".md")+".html")
		data, err := os.ReadFile(htmlPath)
		if err != nil {
			t.Errorf("missing English page %s: %v", htmlPath, err)
			continue
		}
		text := string(data)
		if !strings.Contains(text, `<html lang="en"`) {
			t.Errorf("%s missing lang=en", htmlPath)
		}
		if !strings.Contains(text, "<title>") || !strings.Contains(text, "</html>") {
			t.Errorf("%s incomplete HTML document", htmlPath)
		}
		if strings.Contains(text, "foundry-version-banner") {
			t.Errorf("%s still contains the version banner", htmlPath)
		}
		if !strings.Contains(text, `class="foundry-lang-switch"`) || !strings.Contains(text, `hreflang="es"`) {
			t.Errorf("%s missing Spanish language switch", htmlPath)
		}
		if match := languageSwitchHref.FindStringSubmatch(text); len(match) == 2 {
			target := filepath.Clean(filepath.Join(filepath.Dir(htmlPath), match[1]))
			if info, err := os.Stat(target); err != nil || info.IsDir() {
				t.Errorf("%s language switch points to missing target %s", htmlPath, target)
			}
		} else {
			t.Errorf("%s has no resolvable language switch href", htmlPath)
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
		requireFile(t, filepath.Join("site/en", slug+".html"))
	}

	// CI and Makefile rebuild the unversioned English site directly under
	// site/en/.
	workflow := string(requireFile(t, ".github/workflows/pages.yml"))
	for _, want := range []string{
		"mkdocs build --strict",
		"mkdocs build --strict -f mkdocs.en.yml -d site/en",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("pages workflow missing %q", want)
		}
	}
	if strings.Contains(workflow, "build_docs_en") {
		t.Error("pages workflow still references versioned English builder")
	}
	makefile := string(requireFile(t, "Makefile"))
	for _, want := range []string{
		"docs-build-en:",
		"mkdocs build --strict -f mkdocs.en.yml -d site/en",
		"docs-build:",
	} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile missing %q", want)
		}
	}
	if strings.Contains(makefile, "build_docs_en") || strings.Contains(makefile, "FOUNDRY_DOCS_VERSION") {
		t.Error("Makefile still references versioned English docs build")
	}

	// Every Spanish page must have an English translation with the same path
	// and both built pages must link to each other.
	err := filepath.Walk("docs-es", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return walkErr
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), "docs-es/")
		relHTML := strings.TrimSuffix(rel, ".md") + ".html"
		enPath := filepath.Join("docs", filepath.FromSlash(rel))
		data, readErr := os.ReadFile(enPath)
		if readErr != nil || len(data) < 100 {
			t.Errorf("missing English translation for Spanish page %s", rel)
		}
		esHTML := filepath.Join("site", filepath.FromSlash(relHTML))
		enHTML := filepath.Join("site/en", filepath.FromSlash(relHTML))
		esPage := string(requireFile(t, esHTML))
		enPage := string(requireFile(t, enHTML))
		if !strings.Contains(esPage, `hreflang="en"`) {
			t.Errorf("Spanish page %s has no English switch", esHTML)
		}
		if !strings.Contains(enPage, `hreflang="es"`) {
			t.Errorf("English page %s has no Spanish switch", enHTML)
		}
		if match := languageSwitchHref.FindStringSubmatch(esPage); len(match) == 2 {
			target := filepath.Clean(filepath.Join(filepath.Dir(esHTML), match[1]))
			if target != filepath.Clean(enHTML) {
				t.Errorf("Spanish page %s switch points to %s, want %s", esHTML, target, filepath.Clean(enHTML))
			}
		} else {
			t.Errorf("Spanish page %s has no resolvable language switch href", esHTML)
		}
		if match := languageSwitchHref.FindStringSubmatch(enPage); len(match) == 2 {
			target := filepath.Clean(filepath.Join(filepath.Dir(enHTML), match[1]))
			if target != filepath.Clean(esHTML) {
				t.Errorf("English page %s switch points to %s, want %s", enHTML, target, filepath.Clean(esHTML))
			}
		} else {
			t.Errorf("English page %s has no resolvable language switch href", enHTML)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Spanish home and guide include the expected English switch paths.
	siteIndex := string(requireFile(t, "site/index.html"))
	if !strings.Contains(siteIndex, `class="foundry-lang-switch"`) ||
		!strings.Contains(siteIndex, `href="en/index.html"`) {
		t.Error("Spanish home page is missing the English language switch")
	}
	if strings.Contains(siteIndex, "foundry-version-banner") {
		t.Error("Spanish home page still contains the version banner")
	}
	spanishGuide := string(requireFile(t, "site/guias/api.html"))
	if !strings.Contains(spanishGuide, `class="foundry-lang-switch"`) ||
		!strings.Contains(spanishGuide, `href="../en/guias/api.html"`) {
		t.Error("Spanish guide is missing the English language switch")
	}
}
