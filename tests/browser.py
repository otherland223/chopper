#!/usr/bin/env python3
"""Uses the view like a person, with invented sessions.

    go build && uv run --with playwright==1.66.1 tests/browser.py
"""
import os
import pathlib
import re
import subprocess
import sys
import tempfile

from playwright.sync_api import expect, sync_playwright

ROOT = pathlib.Path(__file__).resolve().parents[1]


def turn(page, n):
    return page.get_by_role("checkbox", name=f"Leave out turn {n}", exact=True)


def test_list(page):
    """@relation(R-SEE-1, scope=function)"""
    first = page.locator(".entry").first
    expect(first).to_contain_text("Discount codes in the checkout")
    page.get_by_role("searchbox", name="Filter sessions").fill("weather")
    expect(page.locator(".entry")).to_have_count(1)


def test_turns(page):
    """@relation(R-SEE-2, scope=function)"""
    expect(page.locator("#strip .slab")).to_have_count(7)
    wide = [s.bounding_box()["width"] for s in page.locator("#strip .slab").all()]
    assert max(wide) == wide[2], wide
    page.get_by_role("button", name="Show an error when the code has expired", exact=True).click()
    expect(page.locator(".part")).to_have_count(6)


def test_find(page):
    """@relation(R-FIND-1, scope=function)"""
    page.get_by_role("searchbox", name="Find in the turns").fill("GraphQL")
    page.get_by_role("button", name="Mark 3 turns").click()
    expect(turn(page, 3)).to_be_checked()
    expect(turn(page, 4)).to_be_checked()
    expect(turn(page, 5)).to_be_checked()
    expect(page.locator("#sum")).to_contain_text("Leaves out 3 turns")


def test_choice_is_visible(page):
    """@relation(R-UI-1, scope=function)"""
    expect(page.locator("#bar")).to_be_hidden()
    page.locator("#strip .slab").nth(2).click()
    expect(turn(page, 3)).to_be_checked()
    expect(page.locator("#sum")).to_contain_text("Leaves out 1 turn, about 40k of 107k tokens.")
    assert "line-through" in page.locator(".turn.gone .open").evaluate("e => getComputedStyle(e).textDecorationLine")
    page.get_by_role("button", name="Clear").click()
    expect(page.locator("#bar")).to_be_hidden()


def test_keyboard_and_narrow(page):
    """@relation(R-UI-2, scope=function)"""
    turn(page, 2).focus()
    page.keyboard.press("Space")
    expect(turn(page, 2)).to_be_checked()
    page.locator("#strip .slab").nth(3).focus()
    page.keyboard.press("Enter")
    expect(turn(page, 4)).to_be_checked()
    page.set_viewport_size({"width": 360, "height": 740})
    assert page.evaluate("document.documentElement.scrollWidth") <= 360


def test_cut(page):
    """@relation(R-CUT-1, R-CUT-8, scope=function)"""
    turn(page, 3).check()
    page.get_by_role("button", name="Write the copy").click()
    expect(page.locator("#command")).to_contain_text("cd /home/sam/shop && claude --resume ")
    page.get_by_role("button", name="Look at the copy").click()
    expect(page.locator("#title")).to_have_text("Discount codes in the checkout (chopped)")
    expect(page.locator("#strip .slab")).to_have_count(6)


def main():
    failed = 0
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        for name, test in list(globals().items()):
            if not name.startswith("test_"):
                continue
            with tempfile.TemporaryDirectory() as tmp:      # each test has its own sessions
                subprocess.run([sys.executable, ROOT / "demo/make.py", tmp], check=True)
                server = subprocess.Popen([os.environ.get("CHOPPER", ROOT / "chopper"), "--no-open"], env={**os.environ, "CLAUDE_CONFIG_DIR": tmp}, stdout=subprocess.PIPE, text=True)
                page = browser.new_page(viewport={"width": 1280, "height": 800}, reduced_motion="reduce")
                page.set_default_timeout(5000)
                errors = []
                page.on("pageerror", lambda e: errors.append(str(e)))
                try:
                    page.goto(re.search(r"http\S+", server.stdout.readline())[0])
                    page.locator(".entry").first.click()
                    expect(page.locator("#session")).to_be_visible()
                    test(page)
                    assert not errors, errors
                    print("ok   ", name)
                except Exception as e:
                    failed += 1
                    print("WRONG", name, e)
                finally:
                    page.close()
                    server.terminate()
                    server.wait()
        browser.close()
    sys.exit(bool(failed))


if __name__ == "__main__":
    main()
