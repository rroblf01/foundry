---
description: Cómo editar esta documentación de Foundry con MkDocs, crear páginas nuevas, usar la búsqueda y previsualizarla en un entorno virtual local.
---

# Editar la documentación

La documentación en español se escribe en **Markdown** y se genera con **MkDocs + Material for MkDocs**. No requiere Node ni dependencias de Go: el entorno de Python vive en un directorio virtual local ignorado por git.

## Rutas de los archivos

Estas son las rutas exactas que hay que modificar o crear:

| Ruta | Para qué sirve |
| --- | --- |
| `mkdocs.yml` | Configuración de MkDocs: tema, idioma, navegación (`nav`), búsqueda, extensiones Markdown y CSS extra. |
| `requirements-docs.txt` | Versiones fijadas de `mkdocs` y `mkdocs-material` para el entorno virtual. |
| `docs-es/index.md` | Portada: motivo, inicio rápido, características, benchmark y accesos a guías. |
| `docs-es/documentacion.md` | Explicación completa del framework en 17 bloques temáticos con ejemplos. |
| `docs-es/guias.md` | Índice de guías y recorridos recomendados. |
| `docs-es/guias/<nombre>.md` | Una guía por archivo (`primer-proyecto.md`, `modelos-orm.md`, `api.md`, etc.). |
| `docs-es/instalacion-cli.md` | Instalación, estructura del proyecto y referencia de comandos. |
| `docs-es/configuracion.md` | Referencia de `foundry.Settings`, bases de datos, middleware y servicios. |
| `docs-es/migraciones.md` | Guía avanzada de migraciones, datos, fakes, bloqueo y lint. |
| `docs-es/web-routing-middleware.md` | Rutas, `Request`, middleware, hooks, errores y vistas genéricas. |
| `docs-es/seguridad.md` | Controles de seguridad, CSRF, CSP, auth, subidas y checklist. |
| `docs-es/internacionalizacion.md` | i18n, catálogos PO/MO, formatos CLDR y zonas horarias. |
| `docs-es/arquitectura-interna.md` | Capas, ciclo de petición, IR, motores de BD y guía de contribución. |
| `docs-es/recetas.md` | Recetas completas (multi-tenant, API, jobs, tiempo real, observabilidad). |
| `docs-es/referencia-rapida.md` | Chuleta de referencia de APIs y opciones. |
| `docs-es/faq-solucion-problemas.md` | Preguntas frecuentes y diagnóstico de errores. |
| `docs-es/benchmark.md` | Resultados, metodología y reproducción del benchmark. |
| `docs-es/contribuir.md` | Esta página: cómo editar y publicar la documentación. |
| `docs-es/assets/benchmarks.json` | Datos crudos descargables del benchmark. |
| `docs-es/favicon.ico` | Favicon copiado byte a byte del `favicon.ico` de la raíz. |
| `docs-es/stylesheets/extra.css` | Colores de marca y ajustes visuales de Material. |
| `mkdocs_hooks.py` | Hook post-build que crea `site/.nojekyll` para GitHub Pages. |
| `mkdocs.en.yml` | Configuración del sitio inglés sobre `docs/`, con navegación, búsqueda en inglés y hook de idioma. |
| `mkdocs_en_hooks.py` | Hook del sitio inglés: enlace de cada página a su versión en español y `.nojekyll`. |
| `docs/index.md` | Portada de la documentación inglesa; `docs/audit_and_ecosystem.md` documenta evidencia reproducible y acciones externas. |
| `docs_en_test.go` | Pruebas Go que validan la configuración inglesa, las páginas, el selector de idioma y el workflow. |
| `.github/workflows/pages.yml` | Workflow de GitHub Actions que instala el entorno, ejecuta `mkdocs build --strict` para los sitios español e inglés, valida con Go y despliega `site/`. |
| `site_test.go` | Pruebas Go que validan las fuentes, las páginas generadas de `site/`, la búsqueda, los enlaces internos y el workflow. |

Cada vez que añadas o renombres una página, actualiza también `documentationPages` en `site_test.go`; así la CI comprueba que el HTML generado existe, tiene `lang="es"`, descripción, favicon y enlaces internos válidos.

Para **añadir una página nueva**:

1. Crea el archivo Markdown dentro de `docs-es/` (por ejemplo `docs-es/guias/nueva-guia.md`) con un título `#` y una descripción en el front matter:
   ```markdown
   ---
   description: Resumen breve para buscadores y redes.
   ---

   # Título de la guía
   ```
2. Añádela a la lista `nav:` de `mkdocs.yml` para que aparezca en la navegación lateral.
3. Si la página enlaza a otras, usa rutas relativas `.md` (MkDocs las convierte a `.html` al construir).
4. Ejecuta `make docs-build` (o `mkdocs build --strict`): los enlaces internos rotos y las opciones desconocidas hacen fallar la build y se regenera `site/`.
5. Añade la página a `documentationPages` en `site_test.go` y ejecuta `go test . -count=1` para validar el sitio generado.

## Crear el entorno virtual local

Desde la raíz del repositorio:

```bash title="Terminal"
python3 -m venv .venv-docs
source .venv-docs/bin/activate
python -m pip install --upgrade pip
pip install -r requirements-docs.txt
```

`.venv-docs/` está en `.gitignore`. También puedes usar los objetivos de `Makefile`:

```bash title="Makefile"
make docs-install   # crea .venv-docs e instala requirements-docs.txt
make docs-serve     # servidor local en http://127.0.0.1:8000 con recarga
make docs-build     # genera site/ y site/en/ con --strict
```

## Previsualizar y construir

```bash title="Terminal"
source .venv-docs/bin/activate
mkdocs serve --strict        # http://127.0.0.1:8000
mkdocs build --strict        # salida en site/
```

`mkdocs.yml` usa `use_directory_urls: false`, por lo que las páginas se generan como `site/index.html`, `site/documentacion.html`, `site/guias/api.html`, etc. y conservan las URLs históricas de GitHub Pages. La documentación inglesa se publica directamente en `/en/` (`site/en/`), sin histórico por versiones, con `mkdocs build --strict -f mkdocs.en.yml -d site/en`. Para construir solo el sitio inglés: `make docs-build-en`.

Al cambiar una página inglesa, edita el archivo correspondiente en `docs/`, actualiza `mkdocs.en.yml` si añades o renombras una página y añade una entrada en `ES_FALLBACK` de `mkdocs_en_hooks.py` cuando no tenga equivalente directo en español. Ejecuta `go test . -count=1` tras reconstruir ambos sitios; `docs_en_test.go` valida la navegación inglesa, el selector de idioma, los recursos compartidos y el HTML generado.

## Búsqueda

La búsqueda es la del plugin `search` de MkDocs Material, configurada en `mkdocs.yml`:

```yaml title="mkdocs.yml"
plugins:
  - search:
      lang: es
```

Al construir se genera `site/search/search_index.json` con el índice de todas las páginas y el buscador funciona sin servicios externos. Para que un tema aparezca en la búsqueda, escribe títulos claros, términos completos y ejemplos reales de código; no hace falta indexar nada a mano.

## Más ejemplos y rutas de archivos

Cada guía incluye una caja **Archivos que vas a crear o modificar** al principio. Al añadir o actualizar ejemplos:

- Indica la ruta del archivo en el título del bloque: ```` ```go title="blog/models.go" ````.
- Usa `admonition` (`!!! tip`, `!!! warning`, `!!! note`) para avisos importantes.
- Usa bloques con pestañas (`=== "Go"` / `=== "Plantilla"`) cuando muestres varias capas del mismo ejemplo.
- Comprueba que los ejemplos compilan o están alineados con las APIs reales del repositorio; las guías enlazan con los archivos de ejemplo del repo.
