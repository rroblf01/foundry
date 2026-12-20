#!/usr/bin/env python3
"""Build the versioned English MkDocs site.

Usage:
    python3 tools/build_docs_en.py [--version X.Y.Z] [--site-dir site/en]

The script preserves previously built version directories under site-dir,
rebuilds the requested release from docs/, and refreshes versions.json, the
version landing page and the /latest redirect.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
VERSION_RE = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$")


def current_version() -> str:
    source = (ROOT / "internal" / "buildinfo" / "buildinfo.go").read_text(encoding="utf-8")
    match = re.search(r'const\s+Version\s*=\s*"([^"]+)"', source)
    if not match:
        raise SystemExit("could not determine Foundry version from internal/buildinfo/buildinfo.go")
    return match.group(1)


def version_key(version: str):
    main = version.split("-", 1)[0].split("+", 1)[0]
    numbers = []
    for part in main.split("."):
        try:
            numbers.append(int(part))
        except ValueError:
            numbers.append(0)
    while len(numbers) < 3:
        numbers.append(0)
    prerelease = version.split("-", 1)[1] if "-" in version else ""
    # Pre-release versions sort before the corresponding release.
    return (tuple(numbers), 0 if prerelease else 1, prerelease)


def find_mkdocs() -> str:
    explicit = os.environ.get("MKDOCS")
    if explicit:
        return explicit
    local = ROOT / ".venv-docs" / "bin" / "mkdocs"
    if local.exists():
        return str(local)
    found = shutil.which("mkdocs")
    if found:
        return found
    raise SystemExit("mkdocs not found; run `make docs-install` or set MKDOCS")


def write_landing(site_dir: Path, versions: list[str]) -> None:
    latest = versions[0]
    rows = []
    for version in versions:
        tag = ' <span style="background:#0b6bcb;color:#fff;padding:1px 6px;border-radius:999px;font-size:12px">latest</span>' if version == latest else ""
        rows.append(
            f'<li><a href="{version}/">{version}</a>{tag} '
            f'&middot; <a href="{version}/index.html">Documentation</a></li>'
        )
    page = f"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="description" content="Versioned English documentation for Foundry.">
<title>Foundry documentation versions</title>
<style>
body{{font-family:system-ui,sans-serif;max-width:46rem;margin:4rem auto;padding:0 1rem;line-height:1.6}}
li{{margin:.5rem 0}} code{{background:#f2f4f7;padding:.1rem .3rem;border-radius:4px}}
</style>
</head>
<body>
<h1>Foundry documentation</h1>
<p>Versioned English documentation, published by release. The current release is <strong>{latest}</strong>.</p>
<ul>
{''.join(rows)}
</ul>
<p>Machine-readable list: <a href="versions.json">versions.json</a>.
Spanish documentation lives at the <a href="../../">site root</a>.</p>
</body>
</html>
"""
    (site_dir / "index.html").write_text(page, encoding="utf-8")
    latest_dir = site_dir / "latest"
    if latest_dir.exists():
        shutil.rmtree(latest_dir)
    latest_dir.mkdir(parents=True)
    (latest_dir / "index.html").write_text(
        f"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="0; url=../{latest}/">
<title>Foundry documentation (latest)</title>
</head>
<body><p>Redirecting to <a href="../{latest}/">Foundry {latest} documentation</a>.</p></body>
</html>
""",
        encoding="utf-8",
    )


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", default="", help="release version to build (default: internal/buildinfo Version)")
    parser.add_argument("--site-dir", default="site/en", help="output root for versioned English docs")
    args = parser.parse_args()

    version = (args.version or current_version()).strip()
    if not VERSION_RE.match(version):
        raise SystemExit(f"invalid version {version!r}; expected semantic version like 3.12.0")

    site_dir = Path(args.site_dir)
    if not site_dir.is_absolute():
        site_dir = ROOT / site_dir
    site_dir = site_dir.resolve()
    site_dir.mkdir(parents=True, exist_ok=True)

    target = site_dir / version
    if target.exists():
        shutil.rmtree(target)

    env = os.environ.copy()
    env["FOUNDRY_DOCS_VERSION"] = version
    env.setdefault("NO_MKDOCS_2_WARNING", "1")
    command = [
        find_mkdocs(), "build", "--strict",
        "-f", str(ROOT / "mkdocs.en.yml"),
        "-d", str(target),
    ]
    print("+", " ".join(command))
    subprocess.run(command, cwd=ROOT, env=env, check=True)
    if not (target / "index.html").exists():
        raise SystemExit(f"English documentation build did not create {target / 'index.html'}")

    versions = []
    for entry in site_dir.iterdir():
        if entry.is_dir() and VERSION_RE.match(entry.name) and (entry / "index.html").exists():
            versions.append(entry.name)
    if version not in versions:
        versions.append(version)
    versions.sort(key=version_key, reverse=True)
    payload = [
        {
            "version": item,
            "url": item + "/",
            "latest": item == versions[0],
        }
        for item in versions
    ]
    (site_dir / "versions.json").write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
    (site_dir / ".nojekyll").touch()
    write_landing(site_dir, versions)
    print(f"Built English docs {version} into {target} ({len(versions)} version(s): {', '.join(versions)})")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except subprocess.CalledProcessError as error:
        raise SystemExit(error.returncode)
