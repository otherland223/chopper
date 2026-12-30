#!/usr/bin/env python3
"""Fails when a requirement that is built has no code or no test.

The links are the markers of StrictDoc in the source: @relation(R-..., scope=...).
StrictDoc itself makes the pages from them, but it accepts a requirement without any link.
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs/requirements"
ID = r"R-[A-Z]+-\d+"
blocks = re.split(r"\n(?=\[)", (DOCS / "chopper.sdoc").read_text())
built = {re.search(r"^UID: (.*)$", b, re.M)[1]: "STATUS: Implemented" in b for b in blocks if b.startswith("[REQUIREMENT]")}
linked, wrong = {"code": set(), "test": set()}, []

for f in [*ROOT.glob("*.go"), *(ROOT / "internal").rglob("*"), *(ROOT / "tests").glob("*.py")]:
    if f.suffix not in (".go", ".js", ".py") or f == Path(__file__).resolve():
        continue
    source, is_test = f.read_text(), f.name.endswith("_test.go") or f.parent.name == "tests"
    for ids in re.findall(r"@relation\(([^)]*), scope=", source):
        linked["test" if is_test else "code"].update(re.findall(ID, ids))
for kind, ids in linked.items():
    wrong += [f"{r} is named in a {kind} file and does not exist" for r in ids - built.keys()]
    wrong += [f"{r} has no {kind}" for r, done in built.items() if done and r not in ids]
for r in re.findall(rf"^\| ({ID}) ", (DOCS / "manual-checks.md").read_text(), re.M):
    if r not in built:
        wrong.append(f"{r} in manual-checks.md does not exist")

print(f"{sum(built.values())} requirements are built, {len(built) - sum(built.values())} are drafts", *wrong, sep="\n")
sys.exit(bool(wrong))
