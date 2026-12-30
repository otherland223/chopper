#!/usr/bin/env python3
"""Writes invented sessions, so that pictures and trials need no private data.

    python3 demo/make.py FOLDER
    CLAUDE_CONFIG_DIR=FOLDER chopper
"""
import datetime
import json
import os
import pathlib
import sys
import uuid

NOW = datetime.datetime.now(datetime.timezone.utc)

# Per turn: the prompt, the size of each tool output in characters, the answer.
SHOP = [
    ("Add a discount code field to the checkout page", [9000, 14000, 5200], "The field is there and the total updates when a code is entered. 14 tests pass."),
    ("The total is wrong when the cart has two different tax rates", [12000, 7000], "The discount is now split between the tax rates before rounding. A test covers the case."),
    ("Maybe we should move the whole checkout to GraphQL?", [38000, 52000, 41000, 23000], "Here is a first schema with 11 types. The payment step does not fit it well."),
    ("Then a separate GraphQL service for payments?", [47000, 36000, 29000], "The service starts, but the session is lost between the two. 9 tests fail."),
    ("No, forget GraphQL. Back to the REST version", [8000, 3000], "All GraphQL files are removed and the 14 tests pass again."),
    ("Show an error when the code has expired", [11000, 6000], "An expired code now shows its end date below the field."),
    ("Write the text for the help page", [4000], "The help page explains where to enter a code and why one can be refused."),
]
OTHERS = [
    ("Search is slow with many products", "shop", 3, [("Find out why the search takes 4 seconds", [30000, 22000], "An index is missing on the name column."), ("Add the index", [5000], "The search now takes 60 ms."), ("Also check the category page", [26000, 9000], "It has the same problem and the same repair.")]),
    ("Weather station: read the new sensor", "weather-station", 26, [("Read the humidity from the new sensor", [16000], "The driver returns a value every 2 seconds."), ("The values jump, please smooth them", [7000, 12000], "A median over 5 values removes the jumps."), ("Draw the last 24 hours", [21000], "The chart is on the start page.")]),
    ("Move the photo archive to the new disk", "photo-archive", 75, [("Compare the two folders", [61000], "212 files are only on the old disk."), ("Copy the missing files", [18000], "All 212 files are copied and their checksums match.")]),
    ("Translate the user guide into Spanish", "user-guide", 170, [("Translate chapter 1", [15000], "Chapter 1 is translated."), ("Use the informal form", [15000], "The whole chapter now uses the informal form."), ("Chapter 2", [19000], "Chapter 2 is translated.")]),
]


def write(root, title, folder, hours, turns):
    cwd = f"/home/sam/{folder}"
    sid = str(uuid.uuid5(uuid.NAMESPACE_URL, title))
    rows, last, context = [], None, 21000
    start = NOW - datetime.timedelta(hours=hours, minutes=9 * len(turns))

    def row(kind, **rest):
        nonlocal last
        me = str(uuid.uuid4())
        rows.append({"parentUuid": last, "isSidechain": False, "type": kind, "uuid": me, "sessionId": sid, "cwd": cwd, "timestamp": at.isoformat(), **rest})
        last = me

    for n, (prompt, outputs, answer) in enumerate(turns):
        at = start + datetime.timedelta(minutes=9 * n)
        row("user", promptSource="typed", message={"role": "user", "content": prompt})
        if n == 0:
            row("attachment", attachment={"type": "instructions"}, rendered=[{"content": "Rules of the project: small steps, a test for each repair. " * 90}])
        for size in outputs:
            call = "toolu_" + uuid.uuid4().hex[:20]
            row("assistant", message={"role": "assistant", "content": [{"type": "tool_use", "id": call, "name": "Read", "input": {"file_path": f"{cwd}/src/part{n}.ts", "why": "Look at the code before the change. " * 12}}]})
            row("user", message={"role": "user", "content": [{"type": "tool_result", "tool_use_id": call, "content": ("export function part() { return total }\n" * (size // 39))}]})
            context += size // 4
        row("assistant", message={"role": "assistant", "content": [{"type": "text", "text": answer + "\n\n" + "What was changed, and why, step by step. " * 45}], "usage": {"input_tokens": 3, "cache_read_input_tokens": context}})
    rows.append({"type": "ai-title", "aiTitle": title, "sessionId": sid})
    p = pathlib.Path(root) / "projects" / cwd.replace("/", "-") / f"{sid}.jsonl"
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text("".join(json.dumps(r, separators=(",", ":")) + "\n" for r in rows))
    when = (NOW - datetime.timedelta(hours=hours)).timestamp()
    os.utime(p, (when, when))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    write(sys.argv[1], "Discount codes in the checkout", "shop", 0.2, SHOP)
    for title, folder, hours, turns in OTHERS:
        write(sys.argv[1], title, folder, hours, turns)
