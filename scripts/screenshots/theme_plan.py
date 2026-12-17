#!/usr/bin/env python3
"""Which themes each screenshot is captured in, and the file name suffix per theme.

File names: OLED has no suffix (name.png), light is name-light.png, the regular
dark theme is name-dark.png. The plan comes from manifest.json: "defaultThemes",
"darkAlso" (ids that also get the regular dark theme), per shot "themes" and
"usedIn". A shot with an empty usedIn is skipped unless ALL_SHOTS=1 or ONLY names it.

Usage:
  theme_plan.py suffix THEME
  theme_plan.py wants ID THEME            exit 0 when ID is captured in THEME
  theme_plan.py filter CFG OUT THEME      write the blocks of CFG wanted in THEME, renamed with the suffix
"""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
SUFFIX = {"oled": "", "light": "-light", "dark": "-dark"}
_man = None


def manifest():
    global _man
    if _man is None:
        _man = json.load(open(os.environ.get("MANIFEST") or os.path.join(HERE, "manifest.json")))
    return _man


def wants(sid, theme):
    man = manifest()
    only = {s.strip() for s in os.environ.get("ONLY", "").split(",") if s.strip()}
    shot = next((s for s in man["shots"] if s["id"] == sid), None)
    if shot is not None and not shot.get("usedIn") and os.environ.get("ALL_SHOTS") != "1" and sid not in only:
        return False
    themes = (shot or {}).get("themes") or list(man.get("defaultThemes", ["oled", "light"]))
    if sid in man.get("darkAlso", []) and "dark" not in themes:
        themes.append("dark")
    return theme in themes


def filter_cfg(cfg, out, theme):
    text = open(cfg).read()
    blocks = [b.rstrip() + "\n" for b in re.split(r"(?m)^(?=- output:)", text) if b.startswith("- output:")]
    keep = []
    for b in blocks:
        m = re.search(r"(?m)^- output:\s*(\S+)", b)
        sid = os.path.basename(m.group(1))[: -len(".png")] if m else ""
        if wants(sid, theme):
            keep.append(re.sub(r"(?m)^(- output:.*)\.png$", r"\1" + SUFFIX[theme] + ".png", b, count=1))
    open(out, "w").write("\n".join(keep))
    return len(keep)


if __name__ == "__main__":
    a = sys.argv[1:]
    if len(a) == 2 and a[0] == "suffix":
        print(SUFFIX[a[1]])
    elif len(a) == 3 and a[0] == "wants":
        sys.exit(0 if wants(a[1], a[2]) else 1)
    elif len(a) == 4 and a[0] == "filter":
        print(filter_cfg(a[1], a[2], a[3]))
    else:
        print(__doc__)
        sys.exit(2)
