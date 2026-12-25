#!/usr/bin/env python3
"""Capture shots-isolated.yml from a real control plane you seeded yourself.

  BASE_URL=http://localhost:8196 SESSION_STATE=state.json RUN_ID=<pipeline run> \\
    python3 scripts/screenshots/capture_isolated.py [name ...]

SESSION_STATE is a Playwright storage state (login_state.py writes one). Each
page is shot in the OLED and light themes into OUT_DIR (docs/assets/screenshots).
"""
import json
import os
import re
import sys
from pathlib import Path

import yaml
from playwright.sync_api import sync_playwright

import stub_shots
import theme_plan

HERE = Path(__file__).resolve().parent
OUT = Path(os.environ.get("OUT_DIR", HERE.parent.parent / "docs/assets/screenshots"))
READY = "document.querySelector('main') !== null && !document.querySelector('[aria-busy=true], [data-slot=skeleton]')"


def main():
    chrome = re.search(r'(?m)^CHROME_JS="(.*)"$', (HERE / "capture-demo.sh").read_text()).group(1).replace('\\"', '"')
    text = (HERE / "shots-isolated.yml").read_text().replace("__BASE_URL__", os.environ["BASE_URL"])
    shots = yaml.safe_load(text.replace("__RUN_ID__", os.environ.get("RUN_ID", "__RUN_ID__")))
    only = set(sys.argv[1:])
    OUT.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        for theme in ("oled", "light"):
            context = browser.new_context(
                storage_state=os.environ["SESSION_STATE"], timezone_id="Europe/Berlin",
                color_scheme="light" if theme == "light" else "dark")
            context.add_init_script(f"localStorage.setItem('levelrail-theme', {json.dumps(theme)})")
            for shot in shots:
                name = Path(shot["output"]).stem
                if (only and name not in only) or "__RUN_ID__" in shot["url"]:
                    continue
                page = context.new_page()
                page.set_viewport_size({"width": shot["width"], "height": shot["height"]})
                page.goto(shot["url"], wait_until="domcontentloaded")
                stub_shots.wait_ready(page, READY)
                script = shot["javascript"].replace("__CHROME_JS__", chrome).replace("; new Promise(", "; await new Promise(")
                page.evaluate("(async () => {" + script + "})()")
                page.wait_for_timeout(500)
                page.screenshot(path=OUT / f"{name}{theme_plan.SUFFIX[theme]}.png")
                print(f"{name} {theme}")
                page.close()
            context.close()
        browser.close()


if __name__ == "__main__":
    main()
