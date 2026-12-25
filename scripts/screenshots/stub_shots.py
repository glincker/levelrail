#!/usr/bin/env python3
"""Capture demo views the read-only demo account cannot read.

The pages are real; only the sensitive GET responses are answered in the
browser with fictional data, so no server permission changes.

Usage:
    stub_shots.py names
    stub_shots.py run BASE_URL OUT_DIR CHROME_JS READY_JS THEMES ONLY STATE_DARK STATE_LIGHT STATE_OLED
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import theme_plan
from datetime import datetime, timedelta, timezone
from urllib.parse import urlsplit

NOW = datetime.now(timezone.utc)


def ago(**delta):
    return (NOW - timedelta(**delta)).strftime("%Y-%m-%dT%H:%M:%SZ")


def ahead(**delta):
    return ago(**{k: -v for k, v in delta.items()})


def request(n, method, path, status, ms, size, **extra):
    return {
        "id": f"req_{n:02d}", "at": ago(seconds=18 * n), "method": method,
        "host": "shop.example.com", "path": path, "status": status,
        "duration_ms": ms, "body_bytes": size, "body_truncated": False,
        "replayable": True, **extra,
    }


def request_capture():
    rows = [
        request(1, "POST", "/api/checkout", 201, 184, 612),
        request(2, "GET", "/api/cart", 200, 23, 0, query="currency=usd"),
        request(3, "POST", "/webhooks/payments", 500, 1320, 2048),
        request(4, "GET", "/products/ceramic-mug", 200, 41, 0),
        request(5, "PATCH", "/api/cart/items/42", 200, 57, 96),
        request(6, "GET", "/api/orders/1042", 404, 12, 0),
        request(7, "POST", "/api/session", 401, 31, 128),
        request(8, "GET", "/healthz", 200, 2, 0),
    ]
    return {
        "app": "storefront-web",
        "capture": {
            "active": True, "started_at": ago(minutes=3), "expires_at": ahead(minutes=12),
            "requests": len(rows), "bytes": 14336, "dropped": 0,
        },
        "requests": rows,
    }


def env_revisions():
    base = ["DATABASE_URL", "LOG_LEVEL", "NODE_ENV", "PUBLIC_URL"]
    sets = [
        (5, 2, "avery@example.com", base + ["CACHE_TTL", "CHECKOUT_FLAGS"]),
        (4, 26, "avery@example.com", base + ["CACHE_TTL"]),
        (3, 74, "sam@example.com", base + ["CACHE_TTL", "LEGACY_API_HOST"]),
        (2, 190, "sam@example.com", base),
        (1, 310, "avery@example.com", base[:3]),
    ]
    return {"revisions": [
        {"rev": rev, "at": ago(hours=hours), "actor": actor, "names": names}
        for rev, hours, actor, names in sets
    ]}


def branch(name, parent, mode, state, size_mb, age_h, **extra):
    return {
        "name": name, "parent": parent, "root": "pg-main", "mode": mode, "state": state,
        "protected": False, "size_bytes": size_mb * 1024 * 1024, "created_at": ago(hours=age_h),
        **extra,
    }


def branches():
    return {"root": "pg-main", "branches": [
        branch("staging", "pg-main", "anonymized", "ready", 486, 200, protected=True),
        branch("pr-214-checkout", "staging", "anonymized", "ready", 492, 20, expires_at=ahead(days=6)),
        branch("schema-spike", "pg-main", "schema", "ready", 38, 50, expires_at=ahead(days=1)),
        branch("restore-drill", "pg-main", "full", "cloning", 0, 0, expires_at=ahead(days=7)),
    ]}


def capabilities():
    return {"branches": True, "modes": {m: {"available": True} for m in ("full", "schema", "anonymized")}}


def masking():
    rules = [
        {"table": "customers", "column": "email", "transform": "fake_email"},
        {"table": "customers", "column": "full_name", "transform": "fake_name"},
        {"table": "customers", "column": "phone", "transform": "null"},
        {"table": "payments", "column": "card_fingerprint", "transform": "hash"},
        {"table": "orders", "column": "delivery_note", "transform": "fixed", "value": "removed"},
    ]
    return {
        "database": "pg-main", "engine": "postgres", "supported": True, "version": 3,
        "rules": rules, "updated_by": "avery@example.com", "updated_at": ago(hours=30),
    }


def database_status():
    return [{"Type": "Ready", "Status": "True", "Reason": "Running", "Message": "", "LastTransitionTime": ago(days=3)}]


def diagnosis():
    return {
        "kind": "database", "name": "pg-main", "ready": True, "stuck": False,
        "not_ready_seconds": 0, "threshold_seconds": 300, "timeline": [], "causes": [],
    }


def processes():
    # The demo has no containers, so counts would read as 0 of N running.
    def proc(name, replicas, *command):
        return {"name": name, "replicas": replicas, "running": replicas, **({"command": list(command)} if command else {})}

    return {
        "processes": [
            proc("web", 2),
            proc("scheduler", 1, "node", "scheduler.js"),
            proc("worker", 2, "node", "worker.js", "--queue", "orders"),
        ],
        "release": {"command": ["npm", "run", "db:migrate"], "status": "succeeded"},
    }


def running_bundle(node):
    # Same gap for the overview: the seeded app is healthy but has no container behind it.
    if isinstance(node, dict):
        return {k: True if k == "running" and v is False else running_bundle(v) for k, v in node.items()}
    return [running_bundle(v) for v in node] if isinstance(node, list) else node


# name: page path, stubbed GET responses by API path (patches edit the real response), and the heading to scroll to.
SHOTS = {
    "app-overview-page": {
        "path": "/apps/storefront-api/overview",
        "stubs": {},
        "patches": {"/api/v1/apps/storefront-api/bundle": running_bundle},
        "heading": None,
    },
    "app-processes": {
        "path": "/apps/checkout-worker/services",
        "stubs": {"/api/v1/apps/checkout-worker/processes": processes},
        "heading": "Workers and release",
    },
    "app-request-capture": {
        "path": "/apps/storefront-web/requests",
        "stubs": {"/api/v1/apps/storefront-web/request-capture": request_capture},
        "heading": "Request inspector",
    },
    "app-env-versions": {
        "path": "/apps/storefront-web/environment",
        "stubs": {"/api/v1/apps/storefront-web/env/revisions": env_revisions},
        "heading": "Variable health",
    },
    "database-branches": {
        "path": "/databases/pg-main/branches",
        "stubs": {
            # The demo seeds no database conditions, which would read as broken here.
            "/api/v1/databases/pg-main/status": database_status,
            "/api/v1/diagnose/database/pg-main": diagnosis,
            "/api/v1/databases/pg-main/branches": branches,
            "/api/v1/databases/pg-main/branch-capabilities": capabilities,
            "/api/v1/databases/pg-main/masking": masking,
        },
        "heading": None,
    },
}

SCROLL_JS = """async (title) => {
  const h = [...document.querySelectorAll('h2,h3,[data-slot=card-title]')]
    .find((e) => (e.textContent || '').trim().toLowerCase().startsWith(title.toLowerCase()));
  if (!h) return false;
  h.scrollIntoView({ block: 'start', behavior: 'instant' });
  window.scrollBy(0, -90);
  return true;
}"""


def wait_ready(page, ready_js):
    # evaluate, not wait_for_function: the app CSP blocks the eval the latter needs.
    page.evaluate(
        "() => new Promise((done) => { const t0 = Date.now(); let ok = 0; const tick = () => {"
        f" ok = ({ready_js}) ? ok + 1 : 0;"
        " if (ok >= 15 || Date.now() - t0 > 20000) done(); else setTimeout(tick, 100); }; tick(); })"
    )


def shoot(context, name, shot, base_url, output, chrome_js, ready_js):
    page = context.new_page()
    page.set_viewport_size({"width": 1440, "height": 900})

    def answer(route):
        path = urlsplit(route.request.url).path
        build = shot["stubs"].get(path)
        patch = shot.get("patches", {}).get(path)
        if patch and route.request.method == "GET":
            response = route.fetch()
            route.fulfill(response=response, json=patch(response.json()))
            return
        if build is None or route.request.method != "GET":
            route.continue_()
            return
        route.fulfill(status=200, content_type="application/json", body=json.dumps(build()))

    page.route("**/api/v1/**", answer)
    page.goto(base_url + shot["path"], wait_until="domcontentloaded", timeout=60000)
    wait_ready(page, ready_js)
    page.wait_for_timeout(1500)
    if shot["heading"] and not page.evaluate(SCROLL_JS, shot["heading"]):
        raise RuntimeError(f"{name}: heading {shot['heading']!r} not found")
    page.evaluate(chrome_js)
    page.wait_for_timeout(800)
    page.screenshot(path=output)
    page.close()


def run(base_url, out_dir, chrome_js, ready_js, themes, only, state_dark, state_light, state_oled):
    from playwright.sync_api import sync_playwright

    wanted = {s.strip() for s in only.split(",") if s.strip()}
    names = [n for n in SHOTS if not wanted or n in wanted]
    if not names:
        return 0
    states = {"dark": state_dark, "light": state_light, "oled": state_oled}
    with sync_playwright() as p:
        browser = p.chromium.launch()
        for theme in [t.strip() for t in themes.split(",") if t.strip()]:
            context = browser.new_context(
                storage_state=states[theme],
                color_scheme="light" if theme == "light" else "dark",
                device_scale_factor=float(os.environ.get("SCALE_FACTOR") or 1),
            )
            suffix = theme_plan.SUFFIX[theme]
            for name in names:
                if not theme_plan.wants(name, theme):
                    continue
                output = os.path.join(out_dir, f"{name}{suffix}.png")
                shoot(context, name, SHOTS[name], base_url, output, chrome_js, ready_js)
                print(output)
            context.close()
        browser.close()
    return 0


def main(argv):
    if argv[1:] == ["names"]:
        print(" ".join(SHOTS))
        return 0
    if len(argv) == 11 and argv[1] == "run":
        return run(*argv[2:])
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
