"""Exercise the routing preview against the same local Vite server as panel_diagnostics.py."""

import os
import re

from playwright.sync_api import Page, expect, sync_playwright

BASE = "http://127.0.0.1:5219/"


def check_routing(page: Page) -> None:
    page.clock.install()
    page.goto(BASE + "?fixture=quota-history&routing=error#/routing", wait_until="networkidle")
    alert = page.get_by_role("alert")
    expect(alert).to_contain_text("Credential service unavailable")
    expect(page.locator("[data-member-key]")).to_have_count(0)
    assert alert.evaluate("node => node.scrollWidth <= node.clientWidth")
    # Let the next read succeed without reloading the app or replacing its error UI.
    page.evaluate("""history.replaceState(history.state, '',
        location.href.replace('routing=error', 'routing=cooldown'))""")
    alert.get_by_role("button", name="Retry").press("Enter")
    expect(alert).to_have_count(0)
    preferred = page.locator('[data-member-key="cred:preferred.json"]')
    reserve = page.locator('[data-member-key="cred:reserve.json"]')
    expect(preferred).to_have_attribute("data-state", "cooling")
    expect(preferred).to_contain_text("Cooling 2m")
    expect(reserve).to_contain_text("100%")
    expect(page.get_by_text("Returns an error after 2 more retry rounds")).to_be_visible()
    name = preferred.get_by_text("preferred@example.test")
    assert name.evaluate("node => node.scrollWidth <= node.clientWidth + 1")
    actions = preferred.get_by_role("button", name="Actions for preferred@example.test")
    actions.press("Enter")
    menu = preferred.get_by_role("menu")
    expect(menu).to_be_visible()
    assert menu.evaluate("""node => {
        const rect = node.getBoundingClientRect();
        return rect.left >= 0 && rect.right <= innerWidth;
    }""")
    page.keyboard.press("Escape")
    expect(actions).to_be_focused()

    def layout():
        return page.locator("[data-member-key]").evaluate_all("""cards => {
            const top = cards[0].getBoundingClientRect().top;
            return cards.map(card => {
                const box = card.getBoundingClientRect();
                const button = card.querySelector('[aria-haspopup=menu]').getBoundingClientRect();
                if (box.left < 0 || box.right > innerWidth || card.scrollWidth > card.clientWidth ||
                    document.documentElement.scrollWidth > innerWidth) throw Error('Routing overflow');
                return [box.left, box.top - top, box.width, box.height, button.left, button.top - top];
            });
        }""")

    before = layout()
    page.clock.fast_forward(12_000)
    expect(preferred).to_contain_text(re.compile(r"Cooling [1-5]\d?s"))
    assert layout() == before, "Countdown shifted the account controls"
    page.clock.fast_forward(60_000)
    expect(preferred).to_contain_text("100%")
    expect(preferred).not_to_contain_text("Cooling")
    expect(reserve).not_to_contain_text("100%")
    assert layout() == before, "Cooldown expiry shifted the account controls"
    retries = page.get_by_role("spinbutton", name="Retry rounds")
    retries.fill("1")
    expect(page.get_by_text("Returns an error after one more retry round")).to_be_visible()
    retries.fill("0")
    expect(page.get_by_text("Returns an error", exact=True)).to_be_visible()


if __name__ == "__main__":
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
        for width in (320, 375, 1280):
            page = browser.new_page(
                viewport={"width": width, "height": 750}, reduced_motion="reduce", locale="en-US"
            )
            page.route("**/*", lambda route: route.continue_()
                       if route.request.url.startswith(BASE) else route.abort())
            check_routing(page)
            print(f"Chromium {browser.version} passed at {width}px")
            page.close()
        browser.close()
