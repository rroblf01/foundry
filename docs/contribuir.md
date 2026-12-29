---
description: How to edit this Foundry documentation with MkDocs, create new pages, use search, and preview it in a local virtual environment.
---

# Edit documentation

The Spanish and English documentation is written in **Markdown** and generated with **MkDocs + Material for MkDocs**. No Node or Go dependencies required: the Python environment lives in a local virtual directory ignored by git.

## File paths

These are the exact routes that need to be modified or created:

| Route | What is it for |
| --- | --- |
| `mkdocs.yml` | MkDocs settings: theme, language, navigation (`nav`), search, Markdown extensions and extra CSS. |
| `requirements-docs.txt` | Fixed versions of `mkdocs` and `mkdocs-material` for the virtual environment. |
| `docs-es/index.md` | Cover: reason, quick start, features, benchmark and access to guides. |
| `docs-es/documentacion.md` | Complete explanation of the framework in 17 thematic blocks with examples. |
| `docs-es/guias.md` | Index of guides and recommended tours. |
| `docs-es/guias/<nombre>.md` | One guide per file (`primer-proyecto.md`, `modelos-orm.md`, `api.md`, etc.). |
| `docs-es/instalacion-cli.md` | Installation, project structure and command reference. |
| `docs-es/configuracion.md` | `foundry.Settings` reference, databases, middleware and services. |
| `docs-es/migraciones.md` | Advanced guide to migrations, data, fakes, blocking and lint. |
| `docs-es/web-routing-middleware.md` | Routes, `Request`, middleware, hooks, errors and generic views. |
| `docs-es/seguridad.md` | Security controls, CSRF, CSP, auth, uploads and checklist. |
| `docs-es/internacionalizacion.md` | i18n, PO/MO catalogs, CLDR formats and time zones. |
| `docs-es/arquitectura-interna.md` | Layers, request cycle, IR, DB engines and contribution guide. |
| `docs-es/recetas.md` | Complete recipes (multi-tenant, API, jobs, real time, observability). |
| `docs-es/referencia-rapida.md` | Reference cheat sheet of APIs and options. |
| `docs-es/faq-solucion-problemas.md` | Frequently asked questions and error diagnosis. |
| `docs-es/benchmark.md` | Results, methodology and reproduction of the benchmark. |
| `docs-es/contribuir.md` | This page: how to edit and publish documentation. |
| `docs-es/assets/benchmarks.json` | Downloadable raw benchmark data. |
| `docs-es/favicon.ico` | Favicon copied byte by byte from root `favicon.ico`. |
| `docs-es/stylesheets/extra.css` | Brand colors and Material visual settings. |
| `mkdocs_hooks.py` | Post-build hook that creates `site/.nojekyll` for GitHub Pages. |
| `mkdocs.en.yml` | Configuration of the English site on `docs/`, with navigation, English search and language hook. |
| `mkdocs_en_hooks.py` | English site hook: links each page back to its Spanish counterpart and creates `.nojekyll`. |
| `docs/index.md` | Cover of the English documentation; `docs/audit_and_ecosystem.md` documents reproducible evidence and external actions. |
| `docs_en_test.go` | Go tests that validate the English configuration, pages, language switch and workflow. |
| `.github/workflows/pages.yml` | GitHub Actions workflow that installs the environment, runs `mkdocs build --strict` for the Spanish and English sites, validates with Go, and deploys `site/`. |
| `site_test.go` | Go tests that validate sources, generated `site/` pages, search, internal links, and workflow. |

Every time you add or rename a page, also update `documentationPages` to `site_test.go`; Thus, the CI verifies that the generated HTML exists, has `lang="es"`, description, favicon and valid internal links.

To **add a new page**:

1. Create the Markdown file inside `docs-es/` (for example `docs-es/guias/nueva-guia.md`) with a title `#` and a description in the front matter:
   ```markdown
   ---
   description: Resumen breve para buscadores y redes.
   ---

   # Título de la guía
   ```
2. Add it to the `nav:` list of `mkdocs.yml` so it appears in the side navigation.
3. If the page links to others, use `.md` relative paths (MkDocs converts them to `.html` when building).
4. Run `make docs-build` (or `mkdocs build --strict`): broken internal links and unknown options cause the build to fail and `site/` is regenerated.
5. Add the page to `documentationPages` in `site_test.go` and run `go test . -count=1` to validate the generated site.

## Create the local virtual environment

From the root of the repository:

```bash title="Terminal"
python3 -m venv .venv-docs
source .venv-docs/bin/activate
python -m pip install --upgrade pip
pip install -r requirements-docs.txt
```

`.venv-docs/` is in `.gitignore`. You can also use `Makefile`'s objectives:

```bash title="Makefile"
make docs-install   # crea .venv-docs e instala requirements-docs.txt
make docs-serve     # servidor local en http://127.0.0.1:8000 con recarga
make docs-build     # builds site/ and site/en/ with --strict
```

## Preview and build

```bash title="Terminal"
source .venv-docs/bin/activate
mkdocs serve --strict        # http://127.0.0.1:8000
mkdocs build --strict        # salida en site/
```

`mkdocs.yml` uses `use_directory_urls: false`, so pages are generated as `site/index.html`, `site/documentacion.html`, `site/guias/api.html`, etc. and preserve historical GitHub Pages URLs. The English documentation is published directly under `/en/` (`site/en/`) with no per-version history using `mkdocs build --strict -f mkdocs.en.yml -d site/en`. To build the English site only: `make docs-build-en`.

When changing an English page, edit the matching file under `docs/`, update `mkdocs.en.yml` if you add or rename a page, and add an `ES_FALLBACK` entry in `mkdocs_en_hooks.py` when the page has no direct Spanish counterpart. Run `go test . -count=1` after rebuilding both sites; `docs_en_test.go` validates the English navigation, language switches, shared assets and generated HTML.

## Search

The search is for the MkDocs Material plugin `search`, set to `mkdocs.yml`:

```yaml title="mkdocs.yml"
plugins:
  - search:
      lang: es
```

When building, `site/search/search_index.json` is generated with the index of all pages and the search engine works without external services. To have a topic appear in search, write clear titles, complete terms, and real code examples; There is no need to index anything by hand.

## More examples and file paths

Each guide includes a **Files you will create or modify** box at the beginning. When adding or updating examples:

- Indicates the file path in the block title: ```` ```go title="blog/models.go" ````.
- Use `admonition` (`!!! tip`, `!!! warning`, `!!! note`) for important notices.
- Use tabbed blocks (`=== "Go"` / `=== "Plantilla"`) when displaying multiple layers of the same example.
- Check that the examples compile or are aligned with the real APIs of the repository; The guides link to the example files in the repo.
