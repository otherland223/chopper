#!/usr/bin/env python3
"""From each requirement to its code and tests. Fails when something that is built has no code or no test.

A test names its requirements in the comment above it, a source file in a line "Requirements: R-...".
    python3 tests/trace.py               check
    python3 tests/trace.py links FILE    write a copy of the requirements with links, for the web pages
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs/requirements"
ID = r"R-[A-Z]+-\d+"
text = (DOCS / "chopper.sdoc").read_text()
blocks = re.split(r"\n(?=\[)", text)
need = {re.search(r"^UID: (.*)$", b, re.M)[1]: {"built": "STATUS: Implemented" in b, "code": [], "tests": []} for b in blocks if b.startswith("[REQUIREMENT]")}
wrong = []


def add(ids, kind, place):
    for r in re.findall(ID, ids):
        if r in need:
            need[r][kind].append(place)
        else:
            wrong.append(f"{r} in {place[0]} does not exist")


for f in sorted([*ROOT.glob("*.go"), *(ROOT / "internal").rglob("*"), *(ROOT / "tests").glob("*.py")]):
    if f.suffix not in (".go", ".js", ".html", ".py") or f == Path(__file__).resolve():
        continue
    source, name = f.read_text(), str(f.relative_to(ROOT))
    for m in re.finditer(rf"^(?://|#) ((?:{ID}(?:, )?)+)\n(?:func Test|def test_).*\n(?:(?:[ \t}}].*)?\n)*", source, re.M):
        first = source.count("\n", 0, m.start()) + 1
        add(m[1], "tests", (name, (first, first + m[0].rstrip().count("\n"))))
    if m := re.search(rf"^// Requirements: (.*)$", source, re.M):
        add(m[1], "code", (name, None))
for r in need:
    if need[r]["built"]:
        wrong += [f"{r} has no {k}" for k in ("code", "tests") if not need[r][k]]
for line in (DOCS / "manual-checks.md").read_text().splitlines():
    if (m := re.match(rf"\| ({ID}) ", line)) and m[1] not in need:
        wrong.append(f"{m[1]} in manual-checks.md does not exist")

if sys.argv[1:2] == ["links"]:
    for i, b in enumerate(blocks):
        if b.startswith("[REQUIREMENT]"):
            f = need[re.search(r"^UID: (.*)$", b, re.M)[1]]
            b = b.rstrip("\n")
            for path, lines in f["code"] + f["tests"]:
                b += f"\n- TYPE: File\n  VALUE: {path}" + (f"\n  LINE_RANGE: {lines[0]}, {lines[1]}" if lines else "")
            blocks[i] = b + "\n"
    out = re.sub(r"(- TAG: REQUIREMENT\n(?:.*\n)*?  RELATIONS:\n)", r"\1  - TYPE: File\n", "\n".join(blocks), count=1)
    Path(sys.argv[2]).write_text(out)
built = sum(f["built"] for f in need.values())
print(f"{built} requirements are built, {len(need) - built} are drafts", *wrong, sep="\n")
sys.exit(bool(wrong))
