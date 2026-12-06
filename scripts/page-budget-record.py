#!/usr/bin/env python3
"""Cold load each page in the budget fixture and compare its /api/ requests with it.

Usage: page-budget-record.py <base_url> <storage_state.json> <fixture.json>

Fails when a page sends more requests than its budget, or sends one the fixture
does not list. PAGE_BUDGET_WRITE=1 rewrites the request lists instead; ceilings
are only ever edited by hand. Run through scripts/perf-measure.sh.
"""
import json
import os
import re
import sys
from datetime import datetime, timezone
from urllib.parse import unquote

from playwright.sync_api import sync_playwright

BASE, STATE, FIXTURE = sys.argv[1], sys.argv[2], sys.argv[3]
WRITE = bool(os.environ.get("PAGE_BUDGET_WRITE"))
STAMP = re.compile(r"\d{4}-\d\d-\d\dT\d\d(?::|%3A)\d\d(?::|%3A)\d\d(?:\.\d+)?Z")


def normalize(url):
    """Replace absolute timestamps with minutes before now, so entries stay replayable."""

    def ago(m):
        at = datetime.fromisoformat(unquote(m.group(0)).replace("Z", "+00:00"))
        return "{ago:%d}" % max(0, round((datetime.now(timezone.utc) - at).total_seconds() / 60))

    return STAMP.sub(ago, url.replace(BASE, ""))


def load(browser, path, settle_ms):
    ctx = browser.new_context(storage_state=STATE, viewport={"width": 1440, "height": 900})
    page = ctx.new_page()
    seen = []

    def on_request(r):
        if "/api/" in r.url:
            seen.append([r, normalize(r.url), r.resource_type, None])

    def on_response(resp):
        for row in seen:
            if row[0] == resp.request:
                row[3] = resp.status

    page.on("request", on_request)
    page.on("response", on_response)
    page.goto(BASE + path, wait_until="commit")
    page.wait_for_timeout(settle_ms)
    final = page.url.replace(BASE, "")
    ctx.close()
    entries = []
    for _, url, kind, status in seen:
        entries.append(("SSE" if kind == "eventsource" else str(status or 0)) + " " + url)
    return final, sorted(entries, key=lambda e: e.split(" ", 1)[1])


def idle_requests(browser, path, settle_ms, seconds):
    """Count /api/ requests in a window of no input, after the page settled."""
    ctx = browser.new_context(storage_state=STATE, viewport={"width": 1440, "height": 900})
    page = ctx.new_page()
    counted = []
    page.on("request", lambda r: counted.append(r.url) if "/api/" in r.url and r.resource_type != "eventsource" else None)
    page.goto(BASE + path, wait_until="commit")
    page.wait_for_timeout(settle_ms)
    before = len(counted)
    page.wait_for_timeout(seconds * 1000)
    ctx.close()
    for url in sorted(set(counted[before:])):
        print(f"    {counted[before:].count(url)}x {normalize(url)}")
    return len(counted) - before


def key(entry):
    return re.sub(r"\{ago:\d+\}", "{ago}", entry.split(" ", 1)[1])


def main():
    with open(FIXTURE) as f:
        fixture = json.load(f)
    failed = False
    with sync_playwright() as p:
        browser = p.chromium.launch()
        for spec in fixture["pages"]:
            final, entries = load(browser, spec["path"], fixture["settle_ms"])
            print(f"{spec['name']}: {len(entries)} requests (budget {spec['budget']['requests']}) at {final}")
            if final.split("?")[0] != spec["path"]:
                print(f"  FAIL: expected to stay on {spec['path']}")
                failed = True
            if WRITE:
                spec["requests"] = entries
                continue
            listed = {key(e) for e in spec["requests"]}
            for extra in sorted({key(e) for e in entries} - listed):
                print(f"  FAIL: unlisted request {extra}")
                failed = True
            if len(entries) > spec["budget"]["requests"]:
                print("  FAIL: request count over budget")
                failed = True
        idle = int(os.environ.get("PERF_IDLE_SECONDS", "0"))
        for spec in fixture["pages"] if idle else []:
            ceiling = spec.get("idle_requests")
            only = os.environ.get("PERF_IDLE_ONLY")
            if (only and spec["name"] not in only.split(",")) or (not only and ceiling is None):
                continue
            n = idle_requests(browser, spec["path"], fixture["settle_ms"], idle)
            print(f"{spec['name']}: {n} idle requests in {idle}s (ceiling {ceiling})")
            if ceiling is not None and n > ceiling:
                print("  FAIL: idle request count over ceiling")
                failed = True
        browser.close()
    if WRITE:
        with open(FIXTURE, "w") as f:
            json.dump(fixture, f, indent=2)
            f.write("\n")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
