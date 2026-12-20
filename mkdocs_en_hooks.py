"""MkDocs hooks for the versioned English documentation site."""

import html
import os
from pathlib import Path


def docs_version():
    return html.escape(os.environ.get("FOUNDRY_DOCS_VERSION", "dev"))


def on_post_page(output, page, config, **kwargs):
    version = docs_version()
    banner = (
        '<div class="foundry-version-banner" style="font:14px/1.4 system-ui,sans-serif;'
        'padding:.55rem 1rem;background:#0b6bcb;color:#fff;text-align:center">'
        f'Foundry documentation <strong>v{version}</strong> &middot; '
        '<a href="../index.html" style="color:#fff;text-decoration:underline">All versions</a>'
        '</div>'
    )
    marker = "</body>"
    if marker in output:
        return output.replace(marker, banner + marker, 1)
    return output + banner


def on_post_build(config, **kwargs):
    Path(config["site_dir"], ".nojekyll").touch()
