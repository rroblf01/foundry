"""MkDocs hooks for the Spanish documentation site: language switch and Pages .nojekyll."""

import html
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def docs_version() -> str:
    source = (ROOT / "internal" / "buildinfo" / "buildinfo.go").read_text(encoding="utf-8")
    match = re.search(r'const\s+Version\s*=\s*"([^"]+)"', source)
    return match.group(1) if match else "3.13.0"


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
    target = src[:-3] + ".html" if src.endswith(".md") else src
    dest = page.file.dest_path.replace("\\", "/") if getattr(page.file, "dest_path", "") else page.url
    depth = dest.count("/")
    prefix = "../" * depth
    href = prefix + f"en/{version}/{target}"
    link = language_link(href, "English", "en", "Read this page in English")
    output = inject_header(output, link)
    banner = (
        '<div class="foundry-version-banner">'
        f"Foundry documentation <strong>v{version}</strong> &middot; "
        f'<a href="{html.escape(prefix)}en/index.html">All versions</a> &middot; '
        f'<a href="{html.escape(href)}">English</a>'
        "</div>"
    )
    return inject_banner(output, banner)


def on_post_build(config, **kwargs):
    Path(config["site_dir"], ".nojekyll").touch()
