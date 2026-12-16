#!/usr/bin/env python3
"""Render the README banner and the home social cards.

A grainy backdrop (neutral black in dark), the headline, and the dashboard
tilted in a frame running off the right and bottom edges. Screenshots come from
scripts/screenshots/carousel.py, so run that first.

  python3 scripts/og/render-hero.py

Needs playwright and Pillow, as carousel.py does.
"""
import base64
from io import BytesIO
from pathlib import Path
from urllib.parse import quote

from PIL import Image
from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[2]
ASSETS = ROOT / "docs/assets"
FONTS = ROOT / "web/node_modules/@fontsource-variable"
# Keep in step with catalog.Count() (rounded down) and the importers in internal/platformimport.
CHIPS = [["660+ one-click apps", "One Go binary", "Apache 2.0"], ["Imports Coolify, Dokploy, CapRover"]]
URL = "docs.levelrail.com"

# White noise thresholded to speckle: it textures the backdrop and breaks up the glows.
GRAIN = "url(\"data:image/svg+xml;utf8," + quote(
    '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><filter id="n" x="0" y="0" width="100%" height="100%">'
    '<feTurbulence type="fractalNoise" baseFrequency="0.8" numOctaves="2" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/>'
    '<feComponentTransfer><feFuncR type="linear" slope="3" intercept="-1.15"/><feFuncG type="linear" slope="3" intercept="-1.15"/>'
    '<feFuncB type="linear" slope="3" intercept="-1.15"/></feComponentTransfer></filter><rect width="100%" height="100%" filter="url(#n)"/></svg>'
) + "\")"

LIME = "#eef35f"


def ellipse(rx, ry, at, color):
    return f"radial-gradient(ellipse {rx}% {ry}% at {at},{color},transparent 72%)"


THEMES = {
    # neutral black: no blue light, only a faint warm and lime cast so the grain has something to sit on
    "dark": dict(
        bg="#050505", ink="#f7f7f5", sub="#b4b4ae", url=LIME, ring="rgba(255,255,255,.22)", drop=".9",
        grad=f"linear-gradient(90deg,#5cc4e8 0%,#9fe0c8 48%,{LIME} 100%)",
        glows=[ellipse(44, 70, "96% 0%", "rgba(214,222,170,.26)"), ellipse(36, 44, "78% 108%", "rgba(238,243,95,.13)"),
               ellipse(50, 60, "0% 0%", "rgba(255,250,235,.07)")],
        grain=.13, blend="screen", halo="rgba(238,243,95,.07)", edge="rgba(255,255,240,.45)",
        chip=f"background:{LIME};color:#12150a", ghost="background:rgba(255,255,255,.06);color:#e9e9e4;box-shadow:inset 0 0 0 1px rgba(255,255,255,.22)"),
    "light": dict(
        bg="#f5f7fa", ink="#0e1013", sub="#3f474f", url="#0d6a86", ring="rgba(13,106,134,.55)", drop=".34",
        grad="linear-gradient(90deg,#0d6a86 0%,#3f7d6a 55%,#7f8600 100%)",
        glows=[ellipse(52, 82, "100% 0%", "rgba(47,179,220,.92)"), ellipse(42, 72, "60% 0%", "rgba(150,130,255,.72)"),
               ellipse(34, 62, "0% 0%", "rgba(70,205,170,.80)"), ellipse(32, 56, "100% 76%", "rgba(238,243,95,.95)"),
               ellipse(46, 40, "0% 104%", "rgba(47,179,220,.34)")],
        grain=.17, blend="multiply", halo="rgba(47,179,220,.30)", edge="rgba(160,232,255,.55)",
        chip=f"background:{LIME};color:#12150a;box-shadow:inset 0 0 0 1px #c9ce2a", ghost="background:rgba(13,106,134,.11);color:#0a5268;box-shadow:inset 0 0 0 1px rgba(13,106,134,.42)"),
}

# (path without theme suffix, extension, width, height)
CARDS = [
    ("og-home", "png", 1200, 630),
    ("brand/social/github-social-1280x640", "jpg", 1280, 640),
    ("brand/social/twitter-card-1200x675", "jpg", 1200, 675),
]


def uri(mime, path):
    return f"data:{mime};base64,{base64.b64encode(path.read_bytes()).decode()}"


def backdrop_html(t, w, h):
    mask = f"-webkit-mask-image:{GRAIN};-webkit-mask-size:300px 300px"
    return f"""<!doctype html><meta charset="utf-8"><style>
html,body{{margin:0;width:{w}px;height:{h}px;overflow:hidden;background:{t["bg"]}}}
div{{position:absolute;inset:0}}
.soft{{background:{",".join(t["glows"])};opacity:.34}}
.glow{{background:{",".join(t["glows"])};{mask}}}
.grain{{background-image:{GRAIN};background-size:300px 300px;opacity:{t["grain"]};mix-blend-mode:{t["blend"]}}}
</style><div class="soft"></div><div class="glow"></div><div class="grain"></div>"""


def front_html(theme, w, h):
    t = THEMES[theme]
    lockup = ASSETS / f"brand/levelrail-lockup{'-dark' if theme == 'dark' else ''}.svg"
    inter = uri("font/woff2", FONTS / "inter/files/inter-latin-wght-normal.woff2")
    mono = uri("font/woff2", FONTS / "geist-mono/files/geist-mono-latin-wght-normal.woff2")
    chips = "".join(
        "<ul>" + "".join(f'<li style="{t["chip"] if row or i == 0 else t["ghost"]}">{c}</li>' for i, c in enumerate(chips)) + "</ul>"
        for row, chips in enumerate(CHIPS))
    top = (h - 630) // 2
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({inter});font-weight:100 900}}
@font-face{{font-family:M;src:url({mono});font-weight:100 900}}
html,body{{margin:0;width:{w}px;height:{h}px;overflow:hidden;background:transparent;font-family:I,sans-serif;-webkit-font-smoothing:antialiased}}
.logo{{position:absolute;left:58px;top:{40 + top}px;height:74px}}
main{{position:absolute;left:62px;top:{148 + top}px;width:480px}}
h1{{margin:0;font-size:56px;line-height:1.07;font-weight:600;letter-spacing:-.036em;color:{t["ink"]}}}
h1 em{{display:block;width:max-content;padding-right:.05em;font-style:normal;background:{t["grad"]};-webkit-background-clip:text;color:transparent}}
p{{margin:22px 0 0;width:450px;font-size:21px;line-height:1.42;font-weight:450;color:{t["sub"]}}}
ul{{display:flex;gap:9px;margin:26px 0 0;padding:0;list-style:none}}
ul+ul{{margin-top:10px}}
li{{padding:8px 13px;border-radius:50px;font-family:M,monospace;font-size:13.5px;font-weight:600;white-space:nowrap}}
.url{{position:absolute;left:62px;bottom:32px;font-family:M,monospace;font-size:20px;font-weight:500;color:{t["url"]}}}
.frame{{position:absolute;left:552px;top:{56 + top}px;width:960px;height:675px;border-radius:16px;overflow:hidden;transform-origin:0 0;
transform:perspective(1900px) rotateY(-13deg) rotateX(4deg) rotateZ(-1.6deg);
box-shadow:0 0 0 1.5px {t["ring"]},0 0 70px {t["halo"]},-30px 46px 80px rgba(0,0,0,{t["drop"]})}}
.frame img{{display:block;width:960px}}
.frame b{{position:absolute;inset:0;border-radius:16px;box-shadow:inset 0 1.5px 0 {t["edge"]},inset 1.5px 0 0 {t["edge"]};
background:linear-gradient(118deg,rgba(255,255,255,.075),transparent 34%)}}
</style><div class="frame"><img src="{uri("image/png", ASSETS / "readme/hero-shot-dark.png")}"><b></b></div>
<img class="logo" src="{uri("image/svg+xml", lockup)}">
<main><h1>Your own Vercel.<em>On your server.</em></h1>
<p>The lightweight, self-hosted alternative to Vercel, Heroku and Coolify.</p>{chips}</main>
<div class="url">{URL}</div>"""


def shoot(page, html, w, h, **options):
    page.set_viewport_size({"width": w, "height": h})
    page.set_content(html)
    page.evaluate("Promise.all([document.fonts.ready, ...[...document.images].map(i => i.decode())])")
    return Image.open(BytesIO(page.screenshot(**options)))


def main():
    with sync_playwright() as p:
        browser = p.chromium.launch()
        # the backdrop renders at 1x so the grain stays one pixel fine, the content at 2x for clean edges
        back = browser.new_page(device_scale_factor=1)
        front = browser.new_page(device_scale_factor=2)
        for name, ext, w, h in CARDS:
            for theme, t in THEMES.items():
                image = shoot(back, backdrop_html(t, w, h), w, h).convert("RGBA")
                content = shoot(front, front_html(theme, w, h), w, h, omit_background=True).convert("RGBA")
                image.alpha_composite(content.resize((w, h), Image.LANCZOS))
                image = image.convert("RGB")
                out = ASSETS / f"{name}{'-light' if theme == 'light' else ''}.{ext}"
                if ext == "png":
                    # full color on purpose: a 256 color palette loses the small status colors to the grain
                    image.save(out, optimize=True)
                else:
                    image.save(out, quality=86, subsampling=0, optimize=True)
                print(f"wrote {out.relative_to(ROOT)} ({out.stat().st_size // 1024} KB)")
        browser.close()


if __name__ == "__main__":
    main()
