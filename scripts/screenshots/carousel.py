#!/usr/bin/env python3
"""Build docs/assets/readme/carousel-{light,dark}.webp from demo mode.

Captures the frames in shots-carousel.yml with capture-demo.sh, then animates
them as one large screen that slides, with a caption and progress bar below.
Also writes the hero-shot-dark.png frame the social card renderer uses.

  python3 scripts/screenshots/carousel.py
  DEMO_URL=http://127.0.0.1:8181 python3 scripts/screenshots/carousel.py
  FRAMES_DIR=/tmp/frames python3 scripts/screenshots/carousel.py   (reuse or keep captures)

Needs what capture-demo.sh needs (see docs/screenshots.md for hosts with a
Docker socket) plus Pillow. Optional env: CONTACT_SHEET=path.png.
"""
import base64
import json
import os
import subprocess
import sys
import tempfile
from io import BytesIO
from pathlib import Path

from PIL import Image, ImageDraw
from playwright.sync_api import sync_playwright

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
OUT = ROOT / "docs/assets/readme"
FONT = ROOT / "web/node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2"
HOLD_MS = 3200
STEP_MS = 45
STEPS = 10
# Product settings used for the captures: neutral black, plain backdrop, and a start
# view ordered so health, apps and deploys come first.
STORAGE = {
    "levelrail-appearance-v1": '{"darkBase":"black","lightBase":"white","backdrop":"plain"}',
    "dashboard.layout.v1": '{"order":["fleet","apps","activity","attention"],"hidden":["usage","advisor","alerts","sleep","resources"]}',
}
W, H = 1600, 1088
SHOT_W, SHOT_H, SHOT_X, SHOT_Y = 1536, 960, 32, 32
CAPTION_Y = SHOT_Y + SHOT_H
RADIUS = 14

# (title, caption), same order as shots-carousel.yml.
COPY = [
    ("Dashboard", "Apps, traffic and recent deploys on one screen."),
    ("Deploys", "Build logs with filters, rollback and a receipt."),
    ("Traffic", "Visitors, status codes and top pages for every app."),
    ("Templates", "Search the catalog, set a few values, deploy."),
    ("Usage and cost", "Showback by project, from the prices you set."),
]

THEMES = {
    "dark": dict(suffix="", bg="#000000", ink="#f5f5f5", sub="#a1a1a1", off="#2e2e2e", on="#3fc1e8", edge="#2b2b2b"),
    "light": dict(suffix="-light", bg="#ffffff", ink="#0a0a0a", sub="#555555", off="#dedede", on="#0d6a86", edge="#d9d9d9"),
}


def caption_html(t, index):
    title, text = COPY[index]
    font = base64.b64encode(FONT.read_bytes()).decode()
    bars = "".join(f'<i class="{"on" if i == index else ""}"></i>' for i in range(len(COPY)))
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url(data:font/woff2;base64,{font});font-weight:100 900}}
html,body{{margin:0;width:{W}px;height:{H - CAPTION_Y}px;overflow:hidden;background:{t["bg"]};font-family:I,sans-serif;-webkit-font-smoothing:antialiased}}
div{{position:absolute;left:{SHOT_X + 4}px;right:{SHOT_X + 4}px;top:0;bottom:0;display:flex;align-items:center;gap:20px}}
b{{font-size:34px;font-weight:650;letter-spacing:-.02em;color:{t["ink"]}}}
span{{font-size:29px;color:{t["sub"]}}}
nav{{margin-left:auto;display:flex;gap:10px}}
i{{width:44px;height:4px;border-radius:2px;background:{t["off"]}}}
i.on{{background:{t["on"]}}}
</style><div><b>{title}</b><span>{text}</span><nav>{bars}</nav></div>"""


def capture(frames):
    env = dict(os.environ, OUT_DIR=str(frames), SHOTS_FILE=str(HERE / "shots-carousel.yml"), SCALE_FACTOR="2",
               NO_OPTIMIZE="1",
               EXTRA_STORAGE_JSON=json.dumps(STORAGE), SEED_SQL=str(HERE / "demo-showcase-seed.sql"))
    subprocess.run(["bash", str(HERE / "capture-demo.sh")], env=env, check=True)


def slide(t, screens, captions, index, shift):
    """One canvas: screen `index` moved `shift` (0..1) of the way to the next."""
    after = (index + 1) % len(screens)
    strip = Image.new("RGB", (SHOT_W, SHOT_H), t["bg"])
    offset = round(shift * (SHOT_W + SHOT_X))
    strip.paste(screens[index], (-offset, 0))
    if offset:
        strip.paste(screens[after], (SHOT_W + SHOT_X - offset, 0))
    mask = Image.new("L", (SHOT_W, SHOT_H), 0)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, SHOT_W - 1, SHOT_H - 1), RADIUS, fill=255)
    canvas = Image.new("RGB", (W, H), t["bg"])
    canvas.paste(strip, (SHOT_X, SHOT_Y), mask)
    ImageDraw.Draw(canvas).rounded_rectangle(
        (SHOT_X - 1, SHOT_Y - 1, SHOT_X + SHOT_W, SHOT_Y + SHOT_H), RADIUS, outline=t["edge"], width=1)
    # the caption fades out, swaps at the halfway point and fades in, so two lines never overlap
    shown = captions[index if shift < 0.5 else after]
    blank = Image.new("RGB", shown.size, t["bg"])
    canvas.paste(Image.blend(blank, shown, abs(1 - 2 * shift)), (0, CAPTION_Y))
    return canvas


def compose(frames):
    sheet = []
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": W, "height": H - CAPTION_Y})
        for theme, t in THEMES.items():
            screens, captions = [], []
            for i in range(len(COPY)):
                shot = Image.open(frames / f"carousel-{i + 1}{t['suffix']}.png").convert("RGB")
                screens.append(shot.resize((SHOT_W, SHOT_H), Image.LANCZOS))
                page.set_content(caption_html(t, i))
                page.evaluate("document.fonts.ready")
                captions.append(Image.open(BytesIO(page.screenshot())).convert("RGB"))
            images, durations = [], []
            for i in range(len(COPY)):
                images.append(slide(t, screens, captions, i, 0))
                durations.append(HOLD_MS)
                for step in range(1, STEPS):
                    x = step / STEPS
                    images.append(slide(t, screens, captions, i, x * x * (3 - 2 * x)))
                    durations.append(STEP_MS)
            out = OUT / f"carousel-{theme}.webp"
            images[0].save(out, save_all=True, append_images=images[1:], duration=durations, loop=0, quality=82, method=6)
            print(f"wrote {out.relative_to(ROOT)} ({out.stat().st_size // 1024} KB)")
            sheet.append(images[::STEPS])
        browser.close()
    hero = Image.open(frames / "hero.png").convert("RGB").resize((1920, 1200), Image.LANCZOS)
    hero.save(OUT / "hero-shot-dark.png", optimize=True)
    return sheet


def contact_sheet(sheet, path):
    cw, ch = 640, 435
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
