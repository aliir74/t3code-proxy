"""Run with Playwright and a local Vite dev server on port 5219.

    cd web && bun run dev --host 127.0.0.1 --port 5219 --strictPort
    uv run --with playwright python test/panel_diagnostics.py

The Chromium executable can be supplied via CHROMIUM_PATH.
"""

import os
import re

from playwright.sync_api import Page, expect, sync_playwright

BASE = "http://127.0.0.1:5219/"


def check_table(page: Page, name: str) -> None:
    table = page.get_by_role("table", name=name)
    expect(table).to_be_visible()
    assert table.evaluate(
        """table => table.parentElement.scrollWidth <= table.parentElement.clientWidth
        && document.documentElement.scrollWidth <= innerWidth
        && [...table.querySelectorAll('tbody td')].every(cell =>
            cell.scrollWidth <= cell.clientWidth + 1)"""
    ), f"{name} overflows the viewport or clips a cell"


def check_logs(page: Page) -> None:
    page.goto(BASE + "?fixture=quota-history&latency=400#/logs", wait_until="networkidle")
    source = page.get_by_role("combobox", name="Source", exact=True)
    source.focus()
    source.press("Enter")
    source.press("End")
    source.press("Enter")
    check_table(page, "Error request logs")
    expect(source).to_be_focused()

    missing = page.get_by_role("button", name=re.compile("^Open error-v1-responses"))
    missing.press("Enter")
    dialog = page.get_by_role("dialog")
    expect(dialog.locator('[role="region"][aria-busy="true"]')).to_be_visible()
    expect(dialog.get_by_role("alert")).to_be_visible()
    expect(dialog.get_by_role("button", name="Copy")).to_be_disabled()
    dialog.get_by_role("button", name="Retry").press("Enter")
    expect(dialog.get_by_role("region")).to_be_focused()
    expect(dialog.get_by_role("alert")).to_be_visible()
    for key in ["Shift+Tab", "Shift+Tab", "Tab", "Tab"]:
        page.keyboard.press(key)
        assert dialog.evaluate("node => node.contains(document.activeElement)")
    page.keyboard.press("Escape")
    expect(missing).to_be_focused()

    available = page.get_by_role("button", name=re.compile("^Open error-v1-messages"))
    available.press("Enter")
    expect(dialog.locator("pre")).to_contain_text("Status: 502")
    expect(dialog.get_by_role("button", name="Copy")).to_be_enabled()
    page.keyboard.press("Escape")
    expect(available).to_be_focused()
    source.press("Enter")
    source.press("Home")
    source.press("Enter")
    expect(source).to_be_focused()
    expect(source).to_have_text("Application log")


def check_resets(page: Page) -> None:
    page.goto(BASE + "?fixture=quota-history#/quota", wait_until="networkidle")
    resets = page.get_by_role("tab", name="Resets", exact=True)
    resets.press("End")
    expect(resets).to_have_attribute("aria-selected", "true")
    check_table(page, "Next resets")
    resets.press("ArrowLeft")
    expect(page.get_by_role("tab", name="Charts", exact=True)).to_be_focused()


if __name__ == "__main__":
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
        for width in (320, 375, 1280):
            page = browser.new_page(
                viewport={"width": width, "height": 700}, reduced_motion="reduce", locale="en-US"
            )
            page.route("**/*", lambda route: route.continue_()
                       if route.request.url.startswith(BASE) else route.abort())
            check_logs(page)
            check_resets(page)
            print(f"Chromium {browser.version} passed at {width}px")
            page.close()
        browser.close()
