"""Offline production-bundle checks. Run from web with Python Playwright and Chromium."""
import base64
import json
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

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
    grants = []
    user_queries = []
    settings = {"GroupRatio": '{"default":1}', "UserUsableGroups": '{"default":""}',
                "AutoGroups": "[]", "CCSwitchBindings": "{}"}
    expired = False
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.add_init_script("""
        localStorage.setItem('newapi:default:cache-version','default-v1')
        localStorage.setItem('i18nextLng', 'en')
        localStorage.setItem('user',JSON.stringify(%s))
        localStorage.setItem('uid','1')
        window.open = url => { window.lastOpened = url }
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
        if path == "/api/user/token/self":
            return route.fulfill(json={"success": True, "data": "fixture-token", "t3code_token": "fixture-read-only"})
        if path in ("/api/user/", "/api/user/search"):
            query = parse_qs(urlsplit(route.request.url).query)
            user_queries.append(query)
            user = dict(USER, username="active-member", display_name="", status=1, quota=0,
                        used_quota=0, request_count=1, last_used_at=1767312000)
            if query.get("p") == ["2"]:
                user.update(username="idle-member", last_used_at=0)
            return route.fulfill(json={"success": True, "data": {"items": [user], "total": 21}})
        if path == "/api/option/":
            if route.request.method == "PUT":
                change = route.request.post_data_json
                if change["key"] in ("CCSwitchProfiles", "CCSwitchBindings"):
                    settings[change["key"]] = change["value"]
                    return route.fulfill(json={"success": True})
                return route.fulfill(json={"success": False, "message": "Invalid value"})
            return route.fulfill(json={"success": True, "data": [
                {"key": k, "value": v} for k, v in settings.items()
            ]})
        if path == "/api/token/1/cc-switch":
            config = json.loads(settings.get("CCSwitchProfiles", "{}"))
            selected = json.loads(settings["CCSwitchBindings"]).get("default", config.get("default_id"))
            profile = next((p for p in config.get("profiles", []) if p["id"] == selected), None)
            return route.fulfill(json={"success": True, "data": profile})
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
        if path.startswith("/api/billing-audit/dividends/"):
            body = route.request.post_data_json
            grants.append((path, body))
            amount = "1.000000001" if body.get("full_usage") else body["amount_usd"]
            return route.fulfill(json={"success": True, "data": {
                **body, "amount_usd": amount, "eligible": 1.000000001, "distributed": float(amount),
                "recipients": 1, "excluded_users": [], "excluded_groups": [], "excluded_models": [],
                "groups": ["default"], "models": ["sample-model"], "preview_id": "a" * 64,
                "users": [{"user_id": 1, "username": "fixture", "usage": 1.000000001,
                           "eligible": 1.000000001, "dividend": float(amount)}],
                "paid_at": 1767225700 if any(p.endswith("/confirm") for p, _ in grants) else 0,
            }})
        data = {
            "/api/notice": "",
            "/api/ticket/unread": {"unread_count": 0},
            "/api/user/refund/pending": {"pending_count": 0},
            "/api/setup": {"status": True},
            "/api/status": {
                "system_name": "Fixture", "password_login_enabled": True,
                "api_info": [{"url": "https://other.test/v1", "route": "Alternate"}],
                "chats": [{"Fixture chat": "https://chat.test/"}],
            },
            "/api/user/self": USER,
            "/api/user/models": ["sample-model"],
            "/api/channel/models_enabled": ["sample-model"],
            "/api/channel/group_options": [],
            "/api/channel/group_query_sources": [],
            "/api/group/": ["default"],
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
        page.goto(ORIGIN + "/system-settings/billing/cc-switch")
        for title in ("Fallback", "Bound"):
            page.get_by_role("button", name="New CC Switch profile").click()
            page.locator("#cc-profile-name").fill(title)
            page.locator("#cc-switch-model").fill(title + "-model")
            page.locator("#cc-switch-model").press("Tab")
            if title == "Bound":
                page.locator("#cc-context_window").fill("1000000")
                page.locator("#cc-auto_compact_token_limit").fill("800000")
                page.get_by_role("switch", name="WebSocket").click()
                page.locator("#cc-effort").click()
                page.get_by_role("option", name="xhigh", exact=True).click()
            drawer.get_by_role("button", name="Save changes").click()
            expect(page.get_by_role("heading", name=title, exact=True)).to_be_visible()
        config = json.loads(settings["CCSwitchProfiles"])
        assert config["default_id"] == config["profiles"][0]["id"]
        page.goto(ORIGIN + "/group-pricing")
        selector = page.locator("#cc-switch-binding")
        expect(selector).to_contain_text("Fallback")
        selector.click()
        page.get_by_role("option", name="Bound · Bound-model").click()
        with page.expect_response(lambda r: r.url == ORIGIN + "/api/option/" and r.request.method == "PUT"):
            page.get_by_role("button", name="Save group ratios").click()
        assert json.loads(settings["CCSwitchBindings"]) == {"default": config["profiles"][1]["id"]}
        page.goto(ORIGIN + "/keys")
        for override in (False, True):
            first.get_by_role("button", name="Open menu").click()
            menu.get_by_role("menuitem", name="CC Switch one-click import").click()
            expect(page.locator("#cc-switch-base-url")).to_be_visible()
            expect(model).not_to_be_visible()
            if override:
                page.locator("#cc-switch-base-url").click()
                page.get_by_role("option", name="Alternate (https://other.test/v1)").click()
                drawer.get_by_role("button", name="Advanced").click()
                expect(model).to_have_value("Bound-model")
                page.get_by_role("switch", name="WebSocket").click()
                page.locator("#cc-auto_compact_token_limit").fill("700000")
                drawer.get_by_role("button", name="Advanced").click()
                expect(model).not_to_be_visible()
            drawer.get_by_role("button", name="CC Switch one-click import").click()
            page.get_by_role("alertdialog").get_by_role("button", name="Continue").click()
            expect(drawer).to_have_count(0)
            link = urlsplit(page.evaluate("window.lastOpened"))
            assert link.scheme == "ccswitch"
            params = parse_qs(link.query)
            assert params["endpoint"] == [("https://other.test" if override else ORIGIN) + "/v1"]
            assert params["model"] == ["Bound-model"] and params["app"] == ["codex"]
            toml = base64.b64decode(params["config"][0]).decode()
            assert 'name = "OpenAI"' in toml and 'wire_api = "responses"' in toml
            assert 'model_reasoning_effort = "xhigh"' in toml and "model_context_window = 1000000" in toml
            assert "model_auto_compact_token_limit = " + ("700000" if override else "800000") in toml
            assert "supports_websockets = " + ("false" if override else "true") in toml
        page.goto(ORIGIN + "/group-pricing")
        expect(selector).to_contain_text("Bound-model")
        selector.click()
        page.get_by_role("option", name="Use default (Fallback)").click()
        with page.expect_response(lambda r: r.url == ORIGIN + "/api/option/" and r.request.method == "PUT"):
            page.get_by_role("button", name="Save group ratios").click()
        assert json.loads(settings["CCSwitchBindings"]) == {}
        page.goto(ORIGIN + "/keys")
        first.get_by_role("button", name="Open menu").click()
        menu.get_by_role("menuitem", name="CC Switch one-click import").click()
        drawer.get_by_role("button", name="Advanced").click()
        expect(model).to_have_value("Fallback-model")
        print("PASS CC Switch profiles, group binding, advanced overrides and default fallback")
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
        page.goto(ORIGIN + "/temporary-quota")
        amount = page.locator("#temporary-amount")
        toggle = page.get_by_role("switch", name="Match eligible spending")
        expect(toggle).not_to_be_checked()
        amount.fill("3.21")
        toggle.click()
        expect(amount).not_to_be_editable()
        toggle.click()
        expect(amount).to_have_value("3.21")
        amount.fill("")
        toggle.click()
        page.get_by_label("Credit description").fill("Test grant")
        page.locator("#usage-from").fill("2026-01-01T08:00:01")
        page.locator("#usage-to").fill("2026-01-01T08:00:47")
        expect(amount).to_have_value("1.000000001")
        preview = grants[-1][1]
        assert preview["start_time"] == 1767225601 and preview["end_time"] == 1767225648, preview
        assert preview["full_usage"] and preview["amount_usd"] == "", preview
        page.get_by_role("button", name="Confirm grant").click()
        confirm = page.get_by_role("alertdialog")
        expect(confirm).to_contain_text("2026-01-01 08:00:47")
        expect(confirm).to_contain_text("Match eligible spending")
        confirm.get_by_role("button", name="Confirm grant").click()
        expect(toggle).to_be_disabled()
        issued = [body for path, body in grants if path.endswith("/confirm")]
        assert len(issued) == 1 and issued[0]["full_usage"] and issued[0]["end_time"] == preview["end_time"], issued
        assert not errors, errors
        print("PASS second-precision grant preview and full spending confirmation")
        page.goto(ORIGIN + "/profile")
        page.evaluate("navigator.clipboard.writeText = async value => { window.testCopy = value }")
        page.get_by_role("button", name="Access Token").first.click()
        dialog = page.get_by_role("dialog")
        expect(dialog.locator("#t3code-quota-url")).to_have_value(ORIGIN + "/api/usage/t3code")
        dialog.get_by_role("button", name="Copy URL").click()
        assert page.evaluate("window.testCopy") == ORIGIN + "/api/usage/t3code"
        dialog.get_by_role("button", name="Copy read-only Bearer token").click()
        assert page.evaluate("window.testCopy") == "fixture-read-only"
        assert not errors, errors
        print("PASS T3 Code copies the quota endpoint and read-only token")
        page.goto(ORIGIN + "/users?page=2")
        expect(page.get_by_role("row").filter(has_text="idle-member")).to_contain_text("—")
        assert user_queries[-1]["sort_by"] == ["last_used_at"] and user_queries[-1]["sort_order"] == ["desc"]
        page.get_by_role("button", name="Last API use", exact=True).click()
        page.get_by_role("menuitem", name="Asc", exact=True).click()
        expect(page.get_by_role("row").filter(has_text="active-member")).to_contain_text("2026-")
        assert user_queries[-1]["p"] == ["1"] and user_queries[-1]["sort_order"] == ["asc"]
        with page.expect_response(lambda r: urlsplit(r.url).path == "/api/user/search"):
            page.get_by_placeholder("Filter by username, name or email...").fill("active")
        assert user_queries[-1]["keyword"] == ["active"] and user_queries[-1]["sort_order"] == ["asc"]
        assert not errors, errors
        print("PASS last API use, remote sorting, page reset and filtered user list")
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
