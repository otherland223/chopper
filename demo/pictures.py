#!/usr/bin/env python3
"""Makes the pictures of the README from the real program with invented sessions.

    go build && uv run --with playwright demo/pictures.py [FOLDER]
"""
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

from playwright.sync_api import sync_playwright

here = pathlib.Path(__file__).resolve().parent
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else here.parent / "docs/img")
out.mkdir(parents=True, exist_ok=True)

with tempfile.TemporaryDirectory() as tmp:
    subprocess.run([sys.executable, here / "make.py", tmp], check=True)
    server = subprocess.Popen([os.environ.get("CHOPPER", here.parent / "chopper"), "--no-open"], env={**os.environ, "CLAUDE_CONFIG_DIR": tmp}, stdout=subprocess.PIPE, text=True)
    try:
        url = re.search(r"http\S+", server.stdout.readline())[0]
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
            for name, width, height, scheme in [("view-dark", 1280, 800, "dark"), ("phone", 390, 844, "light"), ("view", 1280, 800, "light")]:
                page = browser.new_page(viewport={"width": width, "height": height}, color_scheme=scheme, device_scale_factor=2, reduced_motion="reduce")
                errors = []
                page.on("pageerror", lambda e: errors.append(str(e)))
                page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)
                page.goto(url)
                page.locator(".entry", has_text="Discount codes in the checkout").click()
                for n in (3, 4):
                    page.get_by_role("checkbox", name=f"Leave out turn {n}", exact=True).check()
                page.wait_for_timeout(300)
                wide = page.evaluate("document.documentElement.scrollWidth - innerWidth")
                if errors or wide > 0:
                    sys.exit(f"{name}: errors {errors}, {wide} pixels too wide")
                page.screenshot(path=out / f"{name}.png")
                if name == "view":
                    page.get_by_role("button", name="Write the copy").click()
                    page.get_by_role("dialog").wait_for()
                    page.screenshot(path=out / "done.png")
            site = pathlib.Path(tmp) / "site"      # the picture for links to the start page
            shutil.copytree(here.parent / "docs/img", site / "img")
            shutil.copy(here.parent / "docs/site/index.html", site)
            page = browser.new_page(viewport={"width": 1200, "height": 630}, color_scheme="light", reduced_motion="reduce")
            page.goto((site / "index.html").as_uri())
            for n in (2, 3):
                page.locator("#strip button").nth(n).click()
            page.mouse.move(0, 0)
            page.add_style_tag(content="h1{font-size:64px!important;margin-top:26px!important;max-width:none!important}.lead{font-size:20px!important}.toy{margin-top:4px!important}header a,.go{display:none!important}")
            page.evaluate("scrollTo(0, 0)")
            page.screenshot(path=out / "share.png")
            browser.close()
    finally:
        server.terminate()
        server.wait()
