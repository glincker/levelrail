#!/usr/bin/env python3
"""Derive every other copy of the screenshots from docs/assets/screenshots plus manifest.json.

  publish.py TARGET_DIR   writes under TARGET_DIR (never into any repo by itself):
    screenshots/   canonical PNGs of every manifest shot that has a usedIn
    site/          WebP files for the names in site-names.txt (dark, plus -light when it exists)
    readme/        the README art inputs (hero-shot-dark.png and hero-shot-light.png)

docs/assets/screenshots stays the only place a screenshot is edited or captured."""
import json
import shutil
import sys
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parents[2]
SRC = ROOT / "docs/assets/screenshots"
HERE = Path(__file__).resolve().parent
SITE_WIDTH = int(__import__("os").environ.get("SITE_WIDTH", "1600"))


def main() -> int:
    if len(sys.argv) != 2:
        print(__doc__)
        return 2
    target = Path(sys.argv[1]).resolve()
    if ROOT in target.parents or target == ROOT:
        print("refusing to write inside this repo, pass another directory")
        return 2
    manifest = json.loads((HERE / "manifest.json").read_text())
    names = [s["id"] for s in manifest["shots"] if s.get("usedIn")]
    site = [n for n in (HERE / "site-names.txt").read_text().split("\n") if n and not n.startswith("#")]
    for sub in ("screenshots", "site", "readme"):
        (target / sub).mkdir(parents=True, exist_ok=True)
    copied = 0
    for n in sorted(set(names) | set(site)):
        for suffix in ("", "-light", "-dark"):
            f = SRC / f"{n}{suffix}.png"
            if f.exists():
                shutil.copy2(f, target / "screenshots" / f.name)
                copied += 1
    webps = 0
    for n in site:
        for suffix in ("", "-light"):
            f = SRC / f"{n}{suffix}.png"
            if not f.exists():
                continue
            im = Image.open(f).convert("RGB")
            if im.width > SITE_WIDTH:
                im = im.resize((SITE_WIDTH, round(im.height * SITE_WIDTH / im.width)), Image.LANCZOS)
            im.save(target / "site" / f"{n}{suffix}.webp", "WEBP", quality=82, method=6)
            webps += 1
    for suffix, out in (("", "hero-shot-dark.png"), ("-light", "hero-shot-light.png")):
        f = SRC / f"dashboard-home{suffix}.png"
        if f.exists():
            shutil.copy2(f, target / "readme" / out)
    print(f"publish: {copied} png, {webps} webp, README inputs written to {target}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
