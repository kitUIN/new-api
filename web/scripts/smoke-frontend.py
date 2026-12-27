"""Offline production-bundle checks. Run from web with Python Playwright and Chromium."""
import json
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

DIST = Path("dist").resolve()
ORIGIN = "https://frontend.test"
USER = {"id": 1, "username": "fixture", "role": 100, "group": "default"}
KEYS = [
    dict(id=i, name=name, key="masked", status=1, expired_time=-1, group="default",
         unlimited_quota=True, accessed_time=1, model_limits_enabled=False, created_time=1, used_quota=0, remain_quota=0)
    for i, name in enumerate(("First key", "Second key"), 1)
]


def check(browser):
    page = browser.new_page(locale="en-US", viewport={"width": 1440, "height": 900})
    page.set_default_timeout(10000)
    errors, requests, held, payloads = [], [], [], []
    expired = False
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.add_init_script("""
        localStorage.setItem('newapi:default:cache-version','default-v1')
        localStorage.setItem('i18nextLng', 'en')
        localStorage.setItem('user',JSON.stringify(%s))
        localStorage.setItem('uid','1')
    """ % json.dumps(USER))

    def respond(route):
        path = urlsplit(route.request.url).path
        if not route.request.url.startswith(ORIGIN + "/"):
            return route.abort()
        if path.startswith("/static/") or path in ("/favicon.ico", "/logo.png"):
            asset = (DIST / path[1:]).resolve()
            if asset.is_relative_to(DIST) and asset.is_file():
                return route.fulfill(path=asset)
            return route.abort()
        if route.request.resource_type == "document":
            return route.fulfill(path=DIST / "index.html")
        requests.append(path)
        if expired and path == "/api/token/":
            return route.fulfill(status=401, json={"success": False})
        if path == "/api/option/":
            if route.request.method == "PUT":
                return route.fulfill(json={"success": False, "message": "Invalid value"})
            return route.fulfill(json={"success": True, "data": []})
        if path == "/api/pricing":
            return route.fulfill(json={
                "success": True, "data": [
                    {"id": 1, "model_name": "sample-model", "enable_groups": ["default"],
                     "vendor_id": 5, "quota_type": 1, "model_price": 0.01}
                ],
                "vendors": [{"id": 5, "name": "Sample vendor", "icon": "Cohere.Color"}],
                "group_ratio": {"default": 1}, "usable_group": {"default": {"ratio": 1}},
                "supported_endpoint": {}, "auto_groups": []
            })
        if path == "/api/token/1":
            held.append(route)
            return
        if path == "/pg/chat/completions":
            payloads.append(route.request.post_data_json)
            return route.fulfill(content_type="text/event-stream", body="data: [DONE]\n\n")
        data = {
            "/api/notice": "",
            "/api/ticket/unread": {"unread_count": 0},
            "/api/user/refund/pending": {"pending_count": 0},
            "/api/setup": {"status": True},
            "/api/status": {
                "system_name": "Fixture", "password_login_enabled": True,
                "chats": [{"Fixture chat": "https://chat.test/"}],
            },
            "/api/user/self": USER,
            "/api/user/models": ["sample-model"],
            "/api/user/self/groups": {"default": {"ratio": 1, "desc": "", "models": ["sample-model"]}},
            "/api/token/": {"items": KEYS, "total": len(KEYS)},
            "/api/token/1/key": {"key": "fixture"},
            "/api/token/2": KEYS[1],
            "/api/perf-metrics/groups": {"groups": []},
        }.get(path, {})
        return route.fulfill(json={"success": True, "data": data})

    page.route("**/*", respond)
    try:
        page.goto(ORIGIN + "/keys")
        first = page.get_by_role("row").filter(has_text="First key")
        second = page.get_by_role("row").filter(has_text="Second key")
        expect(first).to_be_visible()
        assert requests.count("/api/status") == 1, requests
        with page.expect_request(ORIGIN + "/api/token/1"):
            first.get_by_role("button", name="Edit", exact=True).click()
        drawer = page.get_by_role("dialog")
        expect(drawer.get_by_role("button", name="Save changes")).to_be_disabled()
        drawer.get_by_role("button", name="Cancel").click()
        expect(drawer).to_have_count(0)
        second.get_by_role("button", name="Edit", exact=True).click()
        name = drawer.locator('input[name="name"]')
        expect(name).to_have_value("Second key")
        name.fill("Unsaved draft")
        with page.expect_response(ORIGIN + "/api/token/1"):
            held.pop().fulfill(json={"success": True, "data": KEYS[0]})
        page.evaluate("() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))")
        expect(name).to_have_value("Unsaved draft")
        drawer.get_by_role("button", name="Cancel").click()
        expect(drawer).to_have_count(0)
        expect(first.get_by_role("button", name="CC Switch one-click import")).to_have_count(0)
        first.get_by_role("button", name="Open menu").click()
        menu = page.get_by_role("menu")
        expect(menu).to_be_visible()
        expect(menu.get_by_role("menuitem", name="Chat", exact=True)).to_have_count(0)
        menu.get_by_role("menuitem", name="CC Switch one-click import").click()
        page.locator("#cc-switch-name").fill("Custom name")
        model = page.locator("#cc-switch-model")
        model.fill("custom-model")
        model.press("Tab")
        expect(model).to_have_value("custom-model")
        expect(page.locator("#cc-switch-name")).to_have_value("Custom name")
        print("PASS status request, out-of-order edits, custom CC Switch fields")
        page.evaluate("""() => {
            const other = JSON.stringify([{key:'a',from:'user',versions:[{content:'other-account'}]}])
            localStorage.setItem('playground_messages:2', other)
            localStorage.setItem('playground_messages', other)
        }""")
        page.goto(ORIGIN + "/playground")
        prompt = page.get_by_placeholder("Ask anything")
        prompt.fill("private fixture")
        with page.expect_request(ORIGIN + "/pg/chat/completions"):
            page.get_by_role("button", name="Send", exact=True).click()
        expect(page.get_by_text("private fixture", exact=True).first).to_be_visible()
        assert payloads[0]["messages"] == [{"role": "user", "content": "private fixture"}], payloads
        assert not errors, errors
        print("PASS Playground account isolation")
        page.goto(ORIGIN + "/system-settings/content/faq")
        page.get_by_role("button", name="Add FAQ", exact=True).click()
        drawer.locator('[name="question"]').fill("Fixture question")
        drawer.locator('[name="answer"]').fill("Draft answer")
        drawer.get_by_role("button", name="Add", exact=True).click()
        save = page.get_by_role("button", name="Save Settings", exact=True)
        save.click()
        expect(page.get_by_text("Failed to save FAQ", exact=True)).to_be_visible()
        expect(save).to_be_enabled()
        expect(page.get_by_text("Fixture question", exact=True)).to_be_visible()
        assert page.get_by_text("FAQ saved successfully").count() == 0
        print("PASS rejected settings preserve the draft")
        page.goto(ORIGIN + "/pricing")
        expect(page.get_by_text("sample-model", exact=True).first).to_be_visible()
        expect(page.locator('svg title:text-is("Cohere")').first).to_be_attached()
        assert not errors, errors
        print("PASS pricing lazy vendor icon")
        expired = True
        page.goto(ORIGIN + "/keys")
        expect(page.get_by_role("heading", name="Sign in", exact=True)).to_be_visible()
        assert page.evaluate("() => !localStorage.getItem('uid') && !localStorage.getItem('user')")
        assert not errors, errors
        print("PASS expired session redirects and clears account")
    except Exception:
        print(page.url, requests, errors)
        raise
    finally:
        page.close()


if __name__ == "__main__":
    with sync_playwright() as playwright:
        chromium = playwright.chromium.launch()
        try:
            check(chromium)
        finally:
            chromium.close()
