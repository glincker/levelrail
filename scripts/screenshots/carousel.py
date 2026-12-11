#!/usr/bin/env python3
"""Build docs/assets/readme/carousel-{light,dark}.webp from demo mode.

Captures the frames in shots-carousel.yml with capture-demo.sh, then lays each
screenshot beside a headline on a 16:9 canvas on a grain and aurora backdrop.

  python3 scripts/screenshots/carousel.py
  DEMO_URL=http://127.0.0.1:8181 python3 scripts/screenshots/carousel.py
  FRAMES_DIR=/tmp/frames python3 scripts/screenshots/carousel.py   (reuse or keep captures)

Needs what capture-demo.sh needs (see docs/screenshots.md for hosts with a
Docker socket) plus Pillow. Optional env: CONTACT_SHEET=path.png.
"""
import base64
import os
import subprocess
import sys
import tempfile
from io import BytesIO
from pathlib import Path

from PIL import Image
from playwright.sync_api import sync_playwright

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
OUT = ROOT / "docs/assets/readme"
FONT = ROOT / "web/node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2"
FRAME_MS = 3000
W, H = 1600, 900
SHOT_W, SHOT_H, SHOT_X, SHOT_Y = 1060, 795, 500, 52

# (headline, accent, subline), same order as shots-carousel.yml.
COPY = [
    ("Your fleet,", "at a glance", "Health, traffic and recent deploys on one screen."),
    ("Every deploy,", "line by line", "Build logs with filters, rollback and a receipt."),
    ("Traffic,", "built in", "Visitors, status codes and top pages for every app."),
    ("Start from", "a template", "Search the catalog, set a few values, deploy."),
    ("See what", "each app costs", "Showback by project, from the prices you set."),
]

GRAIN = (
    "<svg xmlns='http://www.w3.org/2000/svg' width='300' height='300'><filter id='n' x='0' y='0' width='100%' height='100%'>"
    "<feTurbulence type='fractalNoise' baseFrequency='0.8' numOctaves='2' stitchTiles='stitch'/><feColorMatrix type='saturate' values='0'/>"
    "</filter><rect width='100%' height='100%' filter='url(#n)'/></svg>"
)

THEMES = {
    "light": dict(bg="#f7f8fb", ink="#0e1013", sub="#454d55", dot="#c3ccd4", on="#0d6a86", grain=0.09, blend="multiply",
                  grad="linear-gradient(90deg,#0d6a86,#3f7d6a 60%,#7a7f00)", ring="rgba(13,106,134,.28)", shadow="rgba(20,40,60,.18)",
                  glows=("rgba(47,179,220,.42)", "rgba(150,130,255,.30)", "rgba(90,210,180,.38)", "rgba(238,243,95,.45)")),
    "dark": dict(bg="#050709", ink="#f4f6f8", sub="#a8b3bb", dot="#33404a", on="#5cc4e8", grain=0.07, blend="screen",
                 grad="linear-gradient(90deg,#5cc4e8,#9fe0c8 55%,#eef35f)", ring="rgba(92,196,232,.42)", shadow="rgba(0,0,0,.65)",
                 glows=("rgba(47,179,220,.34)", "rgba(70,100,235,.30)", "rgba(20,170,150,.30)", "rgba(238,243,95,.14)")),
}


def data_uri(mime, raw):
    return f"data:{mime};base64,{base64.b64encode(raw).decode()}"


def page_html(theme, index, shot):
    t = THEMES[theme]
    head, accent, sub = COPY[index]
    a, b, c, d = t["glows"]
    dots = "".join(f'<i class="{"on" if i == index else ""}"></i>' for i in range(len(COPY)))
    grain = data_uri("image/svg+xml", GRAIN.encode())
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({data_uri("font/woff2", FONT.read_bytes())});font-weight:100 900}}
html,body{{margin:0;width:{W}px;height:{H}px;overflow:hidden;background:{t["bg"]};font-family:I,sans-serif;-webkit-font-smoothing:antialiased}}
.glow{{position:absolute;inset:0;background:radial-gradient(ellipse 46% 34% at 100% 0%,{a},transparent 70%),radial-gradient(ellipse 36% 26% at 62% 0%,{b},transparent 70%),radial-gradient(ellipse 34% 30% at 0% 0%,{c},transparent 72%),radial-gradient(ellipse 40% 26% at 100% 100%,{d},transparent 72%),radial-gradient(ellipse 44% 30% at 0% 100%,{a},transparent 72%)}}
.grain{{position:absolute;inset:0;background-image:url({grain});opacity:{t["grain"]};mix-blend-mode:{t["blend"]}}}
header{{position:absolute;left:56px;width:410px;top:0;bottom:0;display:flex;flex-direction:column;justify-content:center;gap:22px}}
h1{{margin:0;font-size:60px;line-height:1.08;font-weight:600;letter-spacing:-.03em;color:{t["ink"]}}}
h1 em{{display:block;font-style:normal;background:{t["grad"]};-webkit-background-clip:text;color:transparent;padding-right:.05em}}
p{{margin:0;font-size:25px;line-height:1.4;color:{t["sub"]};font-weight:450}}
nav{{position:absolute;left:56px;bottom:56px;display:flex;gap:10px}}
nav i{{width:10px;height:10px;border-radius:9px;background:{t["dot"]}}}
nav i.on{{width:32px;background:{t["on"]}}}
img{{position:absolute;left:{SHOT_X}px;top:{SHOT_Y}px;width:{SHOT_W}px;height:{SHOT_H}px;border-radius:14px;box-shadow:0 0 0 1px {t["ring"]},0 18px 40px {t["shadow"]}}}
</style><div class="glow"></div><div class="grain"></div>
<header><h1>{head} <em>{accent}</em></h1><p>{sub}</p></header><nav>{dots}</nav>
<img src="{data_uri("image/png", shot.read_bytes())}">"""


def capture(frames):
    env = dict(os.environ, OUT_DIR=str(frames), SHOTS_FILE=str(HERE / "shots-carousel.yml"), SCALE_FACTOR="2", NO_OPTIMIZE="1")
    subprocess.run(["bash", str(HERE / "capture-demo.sh")], env=env, check=True)


def compose(frames):
    sheet = []
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": W, "height": H})
        for theme in THEMES:
            images = []
            for i in range(len(COPY)):
                # Opposite theme inside each backdrop, so the dashboard stands out.
                suffix = "-light" if theme == "dark" else ""
                page.set_content(page_html(theme, i, frames / f"carousel-{i + 1}{suffix}.png"))
                page.evaluate("Promise.all([document.fonts.ready, ...[...document.images].map(i => i.decode())])")
                images.append(Image.open(BytesIO(page.screenshot())).convert("RGB"))
            out = OUT / f"carousel-{theme}.webp"
            images[0].save(out, save_all=True, append_images=images[1:], duration=FRAME_MS, loop=0, quality=84, method=6)
            print(f"wrote {out.relative_to(ROOT)} ({out.stat().st_size // 1024} KB)")
            sheet.append(images)
        browser.close()
    return sheet


def contact_sheet(sheet, path):
    cw, ch = 640, 360
    canvas = Image.new("RGB", (cw * len(sheet) + 12, (ch + 12) * len(COPY)), "#888888")
    for col, images in enumerate(sheet):
        for row, im in enumerate(images):
            canvas.paste(im.resize((cw, ch), Image.LANCZOS), (col * (cw + 12), row * (ch + 12)))
    canvas.save(path)


def main():
    with tempfile.TemporaryDirectory() as tmp:
        frames = Path(os.environ.get("FRAMES_DIR") or tmp)
        frames.mkdir(parents=True, exist_ok=True)
        if not (frames / "carousel-1.png").exists():
            capture(frames)
        sheet = compose(frames)
    if os.environ.get("CONTACT_SHEET"):
        contact_sheet(sheet, os.environ["CONTACT_SHEET"])


if __name__ == "__main__":
    sys.exit(main())
