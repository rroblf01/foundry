#!/usr/bin/env python3
"""Regenerate docs/admin_checks.md from contrib/admin/checks.go.

Run from the repository root:

    python3 tools/genadminchecks.py

TestAdminCheckCatalog fails if the generated catalog and the source drift.
"""
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SOURCE = ROOT / "contrib" / "admin" / "checks.go"
OUTPUT = ROOT / "docs" / "admin_checks.md"

text = SOURCE.read_text()
ids = sorted(set(re.findall(r'"admin\.E(\d+)"', text)), key=int)
direct = {}
for match in re.finditer(
    r'ID:\s*"(admin\.E(\d+))",\s*Level:\s*checks\.(\w+),\s*Message:\s*fmt\.Sprintf\("((?:[^"\\]|\\.)*)"',
    text,
    re.S,
):
    direct[match.group(2)] = (match.group(3), match.group(4))


def helper_description(check_id: str) -> str:
    index = text.find(f'"admin.E{check_id}"')
    line = text[text.rfind("\n", 0, index) + 1 : text.find("\n", index)]
    match = re.search(r'checkFields\([^,]+,\s*"([^"]+)"', line)
    if match:
        return f"`{match.group(1)}` references an unknown field."
    match = re.search(r'checkDuplicates\([^,]+,\s*"([^"]+)"', line)
    if match:
        return f"`{match.group(1)}` repeats an entry."
    start = text.rfind("overlap(", 0, index)
    chunk = text[start : index + 80]
    values = re.findall(r'"([^"]+)"', chunk)
    if len(values) >= 2:
        first = values[-3] if len(values) >= 3 else values[0]
        return f"Lists the same field in both `{first}` and `{values[-2]}`."
    return "See `contrib/admin/checks.go`."


def clean(message: str) -> str:
    message = message.replace('\\"', '"')
    message = re.sub(r"%[sqdv]", "…", message)
    return message.replace("|", "\\|").strip()


rows = []
for check_id in ids:
    if check_id in direct:
        level, message = direct[check_id]
        level = level.lower()
        description = clean(message)
    else:
        level = "error"
        description = helper_description(check_id)
    rows.append((int(check_id), f"admin.E{check_id}", level, description))

lines = [
    "# Admin check catalog",
    "",
    "This catalog lists every `admin.E*` check emitted by",
    "`contrib/admin/checks.go`. The ID is stable; the rule text is the",
    "actionable message shown by `check`. `TestAdminCheckCatalog` fails when",
    "the source and this table drift apart.",
    "",
    "Regenerate with `python3 tools/genadminchecks.py`.",
    "",
    "| ID | Level | Rule |",
    "|---|---|---|",
]
for _, check_id, level, description in rows:
    lines.append(f"| `{check_id}` | {level} | {description} |")
lines.append("")

OUTPUT.write_text("\n".join(lines))
print(f"wrote {len(rows)} checks to {OUTPUT.relative_to(ROOT)}")
