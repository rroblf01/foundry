"""MkDocs hooks for the versioned English documentation site."""

import html
import os
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent

# English-only pages map to the closest Spanish documentation page.
ES_FALLBACK = {
    "admin_checks.md": "guias/admin.md",
    "admin_guide.md": "guias/admin.md",
    "admin_parity.md": "guias/admin.md",
    "api.md": "guias/api.md",
    "audit_and_ecosystem.md": "documentacion.md",
    "browser_accessibility.md": "seguridad.md",
    "concurrency.md": "seguridad.md",
    "contrib.md": "guias/contrib-extensiones.md",
    "cookbook.md": "recetas.md",
    "customization.md": "guias/admin.md",
    "deployment.md": "guias/despliegue.md",
    "ecosystem.md": "documentacion.md",
    "gis.md": "guias/postgres-gis.md",
    "migration_1.x_to_2.0.md": "migraciones.md",
    "migration_2.x_to_3.0.md": "migraciones.md",
    "migrations.md": "migraciones.md",
    "observability.md": "guias/despliegue.md",
    "orm.md": "guias/modelos-orm.md",
    "parity_audit.md": "documentacion.md",
    "plugins.md": "guias/tiempo-real.md",
    "postgres.md": "guias/postgres-gis.md",
    "production.md": "guias/despliegue.md",
    "realtime.md": "guias/tiempo-real.md",
    "release_checklist.md": "documentacion.md",
    "roadmap.md": "documentacion.md",
    "scope_and_exclusions.md": "documentacion.md",
    "security_review.md": "seguridad.md",
    "security_saas.md": "guias/autenticacion.md",
    "services.md": "guias/servicios.md",
    "staticfiles.md": "guias/plantillas-vistas.md",
    "testcase.md": "guias/pruebas.md",
    "testing.md": "guias/pruebas.md",
    "tutorial.md": "guias/primer-proyecto.md",
    "versioning.md": "documentacion.md",
    "views_and_templates.md": "guias/plantillas-vistas.md",
}


def docs_version() -> str:
    return html.escape(os.environ.get("FOUNDRY_DOCS_VERSION", "dev"))


def language_link(href: str, label: str, code: str, title: str) -> str:
    return (
        f'<a class="foundry-lang-switch" href="{html.escape(href)}" '
        f'hreflang="{code}" lang="{code}" title="{html.escape(title)}" '
        f'aria-label="{html.escape(title)}">{label}</a>'
    )


def inject_header(output: str, link: str) -> str:
    marker = '<label class="md-header__button md-icon" for="__search">'
    if marker in output:
        return output.replace(marker, link + marker, 1)
    return output.replace("<body", link + "<body", 1)


def inject_banner(output: str, banner: str) -> str:
    match = re.search(r"<body[^>]*>", output)
    if match:
        return output[: match.end()] + banner + output[match.end() :]
    return banner + output


def on_post_page(output, page, config, **kwargs):
    version = docs_version()
    src = page.file.src_path.replace("\\", "/")
    if (ROOT / "docs-es" / src).exists():
        target_src = src
    else:
        target_src = ES_FALLBACK.get(src, "index.md")
    target = target_src[:-3] + ".html" if target_src.endswith(".md") else target_src
    dest = page.file.dest_path.replace("\\", "/") if getattr(page.file, "dest_path", "") else page.url
    depth = dest.count("/") + 2
    href = ("../" * depth) + target
    link = language_link(href, "Español", "es", "Leer esta página en español")
    output = inject_header(output, link)
    banner = (
        '<div class="foundry-version-banner">'
        f"Foundry documentation <strong>v{version}</strong> &middot; "
        '<a href="../index.html">All versions</a> &middot; '
        f'<a href="{html.escape(href)}">Español</a>'
        "</div>"
    )
    return inject_banner(output, banner)


def on_post_build(config, **kwargs):
    Path(config["site_dir"], ".nojekyll").touch()
