"""MkDocs build hook: create .nojekyll for GitHub Pages."""

from pathlib import Path


def on_post_build(config, **kwargs):
    Path(config["site_dir"], ".nojekyll").touch()
