#!/usr/bin/env python3
"""Render the README banner and the home social cards.

Real black (or white) with fine film grain, the headline, and a large dashboard
screenshot running off the right and bottom edges. Screenshots come from
scripts/screenshots/carousel.py, so run that first.

  python3 scripts/og/render-hero.py

Needs playwright and Pillow, as carousel.py does.
"""
import base64
import random
from io import BytesIO
from pathlib import Path

from PIL import Image, ImageDraw
from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[2]
ASSETS = ROOT / "docs/assets"
FONT = ROOT / "web/node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2"
SS = 2
# Keep in step with catalog.Count() (rounded down) and the README.
FACTS = ["One Go binary", "Apache 2.0", "660+ one-click apps"]

THEMES = {
    "dark": dict(bg=(0, 0, 0), grain=1, ink="#fafafa", soft="#8c8c8c", sub="#b0b0b0", line="#262626", edge=(62, 62, 62)),
    "light": dict(bg=(252, 252, 252), grain=-1, ink="#0a0a0a", soft="#6b6b6b", sub="#3d3d3d", line="#e2e2e2", edge=(206, 206, 206)),
}

# (path without theme suffix, extension, width, height)
CARDS = [
    ("og-home", "png", 1200, 630),
    ("brand/social/github-social-1280x640", "jpg", 1280, 640),
    ("brand/social/twitter-card-1200x675", "jpg", 1200, 675),
]


def uri(mime, path):
    return f"data:{mime};base64,{base64.b64encode(path.read_bytes()).decode()}"


def text_html(theme, w, h):
    t = THEMES[theme]
    lockup = ASSETS / f"brand/levelrail-lockup{'-dark' if theme == 'dark' else ''}.svg"
    facts = "".join(f"<li>{f}</li>" for f in FACTS)
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({uri("font/woff2", FONT)});font-weight:100 900}}
html,body{{margin:0;width:{w}px;height:{h}px;overflow:hidden;background:transparent;font-family:I,sans-serif;-webkit-font-smoothing:antialiased}}
main{{position:absolute;left:60px;top:0;bottom:0;width:520px;display:flex;flex-direction:column;justify-content:center}}
img{{width:250px;align-self:flex-start;margin-bottom:52px}}
h1{{margin:0;font-size:58px;line-height:1.1;font-weight:650;letter-spacing:-.035em;color:{t["ink"]}}}
h1 span{{display:block;color:{t["soft"]}}}
p{{margin:26px 0 0;width:450px;font-size:23px;line-height:1.45;color:{t["sub"]}}}
ul{{display:flex;margin:40px 0 0;padding:20px 0 0;border-top:1px solid {t["line"]};list-style:none;width:480px;justify-content:space-between;font-size:17px;font-weight:550;color:{t["ink"]}}}
</style><main><img src="{uri("image/svg+xml", lockup)}">
<h1>Your own Vercel.<span>On your server.</span></h1>
<p>The lightweight, self-hosted alternative to Vercel, Heroku and Coolify.</p>
<ul>{facts}</ul></main>"""


def grain(t, w, h):
    """Background at final size, so the grain stays one pixel fine."""
    rng = random.Random(7)
    levels = [max(0, round(rng.gauss(2, 7))) for _ in range(w * h)]
    base, sign = t["bg"][0], t["grain"]
    return Image.frombytes("L", (w, h), bytes(min(255, max(0, base + sign * v)) for v in levels)).convert("RGB")


def card(page, theme, w, h):
    t = THEMES[theme]
    canvas = grain(t, w, h)

    # 1080px wide on a ~600px visible column: the screen reads at README width and bleeds off two edges.
    x, y, sw = w - 596, 92 + (h - 630) // 2, 1080
    shot = Image.open(ASSETS / f"readme/hero-shot-{theme}.png").convert("RGB")
    shot = shot.resize((sw, round(sw * shot.height / shot.width)), Image.LANCZOS)
    big = Image.new("L", (shot.width * 4, shot.height * 4), 0)
    ImageDraw.Draw(big).rounded_rectangle((0, 0, big.width - 1, big.height - 1), 56, fill=255)
    canvas.paste(shot, (x, y), big.resize(shot.size, Image.LANCZOS))
    ImageDraw.Draw(canvas).rounded_rectangle((x - 1, y - 1, x + shot.width, y + shot.height), 15, outline=t["edge"], width=1)

    page.set_viewport_size({"width": w, "height": h})
    page.set_content(text_html(theme, w, h))
    page.evaluate("Promise.all([document.fonts.ready, ...[...document.images].map(i => i.decode())])")
    text = Image.open(BytesIO(page.screenshot(omit_background=True))).convert("RGBA").resize((w, h), Image.LANCZOS)
    canvas.paste(text, (0, 0), text)
    return canvas


def main():
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(device_scale_factor=SS)
        for name, ext, w, h in CARDS:
            for theme in THEMES:
                out = ASSETS / f"{name}{'-light' if theme == 'light' else ''}.{ext}"
                image = card(page, theme, w, h)
                if ext == "png":
                    image.quantize(256, dither=Image.Dither.NONE).save(out, optimize=True)
                else:
                    image.save(out, quality=88, subsampling=0, optimize=True)
                print(f"wrote {out.relative_to(ROOT)} ({out.stat().st_size // 1024} KB)")
        browser.close()


if __name__ == "__main__":
    main()
