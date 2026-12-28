"""Keyboard and narrow layout checks against the local fixture used by panel_routing.py."""

import os
import re

from playwright.sync_api import Page, expect, sync_playwright

BASE = "http://127.0.0.1:5219/"


def check_drawer(page: Page) -> None:
    opener = page.get_by_role("button", name="Open menu")
    opener.press("Enter")
    drawer = page.get_by_role("dialog", name="Sidebar")
    expect(drawer.get_by_role("link", name="Overview")).to_be_focused()
    close = drawer.get_by_role("button", name="Close menu")
    close.press("Shift+Tab")
    expect(drawer.get_by_role("button", name="Sign out")).to_be_focused()
    page.keyboard.press("Tab")
    expect(close).to_be_focused()

    page.keyboard.press("Control+k")
    finder = page.get_by_role("dialog", name="Find a page")
    search = finder.get_by_role("combobox")
    expect(search).to_be_focused()
    search.fill("no-matching-page")
    expect(finder.get_by_role("status")).to_have_text("No matching pages")
    expect(search).not_to_have_attribute("aria-activedescendant", re.compile(".+"))
    page.keyboard.press("Escape")
    expect(finder).not_to_be_visible()
    expect(close).to_be_focused()
    page.keyboard.press("Escape")
    expect(opener).to_be_focused()
    expect(opener).to_have_attribute("aria-expanded", "false")
    opener.press("Enter")
    # Tapping blank space drops focus to the page; Escape must still close the drawer.
    page.evaluate("document.activeElement.blur()")
    page.keyboard.press("Escape")
    expect(opener).to_be_focused()
    opener.press("Enter")
    drawer.get_by_role("button", name="Close menu").press("Enter")
    expect(opener).to_be_focused()


def check_overview(page: Page, width: int) -> None:
    page.goto(BASE + "?fixture=quota-history#/quota", wait_until="networkidle")
    summary = page.get_by_role("region", name="Capacity by provider")
    expect(summary).to_be_visible()
    if width < 400:
        check_drawer(page)
        assert summary.evaluate("""node => [...node.querySelectorAll('button span')].every(
            s => !s.clientWidth || s.scrollWidth <= s.clientWidth + 1)"""), "Clipped capacity label"
    providers = page.get_by_role("tablist", name="Provider", exact=True)
    providers.get_by_role("tab").first.press("End")
    expect(providers.get_by_role("tab").last).to_be_focused()
    page.keyboard.press("Home")
    expect(providers.get_by_role("tab").first).to_be_focused()

    for view in ("Pools", "Charts", "Resets"):
        page.get_by_role("tab", name=view, exact=True).press("Enter")
        dates = page.get_by_role("group", name="Date range")
        live = dates.locator('[aria-live="polite"]')
        before = live.inner_text()
        earlier = dates.get_by_role("button", name="Earlier")
        later = dates.get_by_role("button", name="Later")
        left = later.bounding_box()["x"]
        earlier.press("Enter")
        expect(live).not_to_have_text(before)
        today = dates.get_by_role("button", name="Today")
        expect(today).to_be_visible()
        assert dates.evaluate("""node => {
            const box = node.getBoundingClientRect();
            return box.left >= 0 && box.right <= innerWidth && node.scrollWidth <= node.clientWidth;
        }""")
        assert later.bounding_box()["x"] == left
        today.press("Enter")
        expect(later).to_be_focused()
        expect(live).to_have_text(before)


def check_list_recovery(page: Page) -> None:
    page.goto(BASE + "?fixture=quota-history&history=off&accounts=error#/quota",
              wait_until="networkidle")
    alert = page.get_by_role("alert")
    expect(alert).to_contain_text("Could not load accounts")
    assert alert.evaluate("node => node.scrollWidth <= node.clientWidth")
    page.evaluate("""history.replaceState(history.state, '',
        location.href.replace('accounts=error', 'accounts=empty'))""")
    alert.get_by_role("button", name="Retry").press("Enter")
    expect(alert).to_have_count(0)
    expect(page.get_by_role("status").filter(has_text="No accounts yet")).to_be_visible()
    expect(page.get_by_role("button", name="Add account")).to_be_visible()
    expect(page.get_by_role("main")).to_be_focused()


def check_device_clock(page: Page) -> None:
    """A device clock that is hours off must not move resets or age the readings."""
    page.add_init_script("""{
        const now = Date.now.bind(Date);
        window.skew = 0;
        Date.now = () => now() + window.skew;
    }""")
    page.goto(BASE + "?fixture=quota-history#/quota", wait_until="networkidle")
    page.get_by_role("tab", name="Pools", exact=True).press("Enter")
    expect(page.get_by_role("region", name="Capacity by provider")).to_be_visible()
    page.wait_for_load_state("networkidle")
    stale = page.get_by_text(re.compile("^Stale, "))
    dates = page.get_by_role("group", name="Date range").locator('[aria-live="polite"]')
    before = dates.inner_text()
    stale_before = stale.count()
    for hours in (-72, 72, 0):
        page.evaluate("""hours => {
            window.skew = hours * 3600000;
            document.dispatchEvent(new Event('visibilitychange'));
        }""", hours)
        page.wait_for_function("""async () => {
            const { hubNow } = await import('/src/utils/time/sharedClock.ts');
            return Math.abs(hubNow() - (Date.now() - window.skew)) < 180000;
        }""")
        expect(dates).to_have_text(before)
        expect(stale).to_have_count(stale_before)


if __name__ == "__main__":
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
        for width in (320, 375, 1280):
            page = browser.new_page(
                viewport={"width": width, "height": 750}, reduced_motion="reduce", locale="en-US"
            )
            page.route("**/*", lambda route: route.continue_()
                       if route.request.url.startswith(BASE) else route.abort())
            check_overview(page, width)
            check_list_recovery(page)
            check_device_clock(page)
            print(f"Chromium {browser.version} passed at {width}px")
            page.close()
        browser.close()
