"""MkDocs hooks for the Spanish documentation site: language switch and Pages .nojekyll."""

import html
import re
from pathlib import Path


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


def on_post_page(output, page, config, **kwargs):
    src = page.file.src_path.replace("\\", "/")
    target = src[:-3] + ".html" if src.endswith(".md") else src
    dest = page.file.dest_path.replace("\\", "/") if getattr(page.file, "dest_path", "") else page.url
    depth = dest.count("/")
    href = ("../" * depth) + "en/" + target
    link = language_link(href, "English", "en", "Read this page in English")
    return inject_header(output, link)


def on_post_build(config, **kwargs):
    Path(config["site_dir"], ".nojekyll").touch()
