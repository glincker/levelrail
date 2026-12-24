#!/usr/bin/env python3
"""Render every social card and docs link preview in one light style.

A pale aurora with fine grain, the headline, and a real light dashboard
screenshot tilted off the right edge. Screenshots come from
docs/assets/screenshots, so refresh those first.

  python3 scripts/og/render-cards.py             all cards
  python3 scripts/og/render-cards.py og/install  only paths containing the text

Needs playwright and Pillow, plus web/node_modules for the fonts.
"""
import base64
import html
import sys
from io import BytesIO
from pathlib import Path
from urllib.parse import quote

from PIL import Image
from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[2]
SHOTS = ROOT / "docs/assets/screenshots"
FONTS = ROOT / "web/node_modules/@fontsource-variable"
# Keep in step with catalog.Count() (rounded down) and the importers in internal/platformimport.
APPS = "690+ one-click apps"
FACTS = [APPS, "One Go binary", "Apache 2.0"]
HERO = ("Your own Vercel.", "On your server.", "The lightweight, self-hosted alternative to Vercel, Heroku and Coolify.")

A, SOCIAL, DOCS = "docs/assets/", "docs/assets/brand/social/", "docs/public/og/"
DASH = "dashboard-home"

# (file, width, height, eyebrow, headline, accent, text, chips, screenshot)
CARDS = [
    (A + "og-home.png", 1200, 630, "", *HERO, FACTS, DASH),
    (SOCIAL + "github-social-1280x640.jpg", 1280, 640, "", *HERO, FACTS, DASH),
    (SOCIAL + "github-social-1280x640-light.jpg", 1280, 640, "", *HERO, FACTS, DASH),
    (SOCIAL + "twitter-card-1200x675.jpg", 1200, 675, "", *HERO, FACTS, DASH),
    (SOCIAL + "producthunt-gallery-1270x760.jpg", 1270, 760, "", *HERO, FACTS, DASH),
    (SOCIAL + "square-1080x1080.jpg", 1080, 1080, "", *HERO, FACTS, DASH),
    (SOCIAL + "devto-cover-1000x420.jpg", 1000, 420, "", *HERO, FACTS[1:], DASH),
    (SOCIAL + "x-header-1500x500.jpg", 1500, 500, "", *HERO, FACTS, DASH),
    (SOCIAL + "linkedin-banner-1584x396.jpg", 1584, 396, "", *HERO, FACTS, DASH),
    # published articles load these two from the main branch, so the names stay
    (SOCIAL + "hero-2560x1280-light.jpg", 2560, 1280, "", *HERO, FACTS, DASH),
    (A + "readme/hero-day-night.webp", 1600, 800, "", *HERO, FACTS, DASH),
    (SOCIAL + "headline-push-1200x630.jpg", 1200, 630, "", "Push to git.", "Get a running app.",
     "Self-hosted deploys with HTTPS, live logs, metrics and one-click rollback.", FACTS, "deploy-live-log"),
    (A + "og/install.jpg", 1200, 630, "", "One command.", "Your own cloud.",
     "Install on a fresh Linux server and open the dashboard in minutes.", ["Single binary", "Docker", "Apache 2.0"], "setup-wizard"),
    (A + "og/migrate.jpg", 1200, 630, "", "Leaving Coolify?", "Bring your apps.",
     "Read the old server, stage apps and databases, then cut over.", ["Coolify", "Dokploy", "CapRover"], "apps-list"),
    (A + "og/templates.jpg", 1200, 630, "", "690+ templates.", "One click each.",
     "Databases, analytics and automation, ready to deploy on your server.", ["Postgres", "Redis", "n8n"], "templates-catalog"),
    (A + "og/canary.jpg", 1200, 630, "", "Canary deploys,", "no service mesh.",
     "Send a slice of traffic to the new version, watch, then commit.", ["Weighted traffic", "Instant rollback"], "load-balancer"),
    (A + "og/sleep.jpg", 1200, 630, "", "Idle apps sleep.", "Requests wake.",
     "Stop paying in RAM for the side projects nobody visits at 3am.", ["Scale to zero", "Wake on request"], "app-sleep"),
    (A + "og/mcp.jpg", 1200, 630, "", "Ask your server", "what broke.",
     "An MCP server over the API: logs, metrics, deploys and rollback.", ["MCP", "Read and suggest", "Open API"], "logs"),
    ("web/public/og-preview.jpg", 1200, 630, "", "Self-hosted", "deploys.",
     "Apps, databases and domains on your own servers.", [], DASH),
    ("web/public/demo-og.png", 1200, 630, "Live demo", "Look around.", "Nothing to install.",
     "A read-only Levelrail with sample apps, deploys and databases.", ["demo.levelrail.com"], DASH),
    (DOCS + "default.png", 1200, 630, "Documentation", "Deploy on your", "own servers",
     "Push to git, get a running app with TLS, logs, metrics and rollback.", [], DASH),
    (DOCS + "index.png", 1200, 630, "Documentation", "Levelrail", "documentation",
     "An open source, self-hosted deployment platform in one Go binary.", [], DASH),
    (DOCS + "getting-started.png", 1200, 630, "Install and deploy", "Getting", "started",
     "Install with one command, deploy an app, then add a domain with HTTPS.", [], "setup-wizard"),
    (DOCS + "installing.png", 1200, 630, "Install and deploy", "Installing", "Levelrail",
     "Every supported way to run the control plane on Linux: install.sh, Docker or source.", [], "setup-wizard"),
    (DOCS + "what-you-need.png", 1200, 630, "Install and deploy", "What you need", "before you start",
     "A plain checklist: a Linux server, a few ports and optionally a domain.", [], "new-app-wizard"),
    (DOCS + "api-reference.png", 1200, 630, "Reference", "REST API", "reference",
     "The complete HTTP API of the control plane, by resource group.", [], "cli-access"),
    (DOCS + "cli-reference.png", 1200, 630, "Reference", "Levelrail CLI", "reference",
     "Every command, by group, with examples and typical use cases.", [], "cli-access"),
    (DOCS + "app-spec-reference.png", 1200, 630, "Reference", "app.yaml", "reference",
     "The declarative app spec: builds, processes, domains, health and more.", [], "app-processes"),
    (DOCS + "architecture.png", 1200, 630, "Explanation", "How Levelrail", "is built",
     "What runs on your server and how it fits together.", [], "network-topology"),
    (DOCS + "comparison.png", 1200, 630, "Compare and choose", "Levelrail vs Coolify,", "Dokploy and more",
     "Compared with Coolify, Dokploy, CapRover, Dokku and Kamal.", [], DASH),
    (DOCS + "coolify-alternative.png", 1200, 630, "Compare and choose", "A self-hosted", "Coolify alternative",
     "Built-in metrics and logs, one-click rollback and an importer for your apps.", [], "apps-list"),
    (DOCS + "deploy-safety.png", 1200, 630, "Deploying", "Deploy", "safety",
     "Readiness gates, connection drain and a watch that rolls back on its own.", [], "app-deploy-settings"),
    (DOCS + "domains-and-ingress.png", 1200, 630, "Add to your setup", "Domains and", "ingress",
     "Automatic TLS, routing, rate limits and redirects, with no separate proxy.", [], "domains-list"),
    (DOCS + "environment-and-secrets.png", 1200, 630, "Add to your setup", "Environment", "and secrets",
     "Masking, reveal policies and protection for app variables.", [], "app-environment"),
    (DOCS + "multi-node-quickstart.png", 1200, 630, "Add to your setup", "Multi-node", "quickstart",
     "The short path to a second server, and what to check on the way.", [], "nodes"),
    (DOCS + "troubleshooting.png", 1200, 630, "Add to your setup", "When something", "goes wrong",
     "Fixes for common problems when deploying, signing in or running Levelrail.", [], "app-health"),
    (DOCS + "tutorials-connect-an-app-to-postgres.png", 1200, 630, "Tutorial", "Connect an app", "to Postgres",
     "Create a managed database and wire it to an app with one command.", [], "database-overview"),
]

GRAIN = "url(\"data:image/svg+xml;utf8," + quote(
    '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><filter id="n" x="0" y="0" width="100%" height="100%">'
    '<feTurbulence type="fractalNoise" baseFrequency="0.8" numOctaves="2" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/>'
    '</filter><rect width="100%" height="100%" filter="url(#n)"/></svg>'
) + "\")"


def uri(mime, path):
    return f"data:{mime};base64,{base64.b64encode(path.read_bytes()).decode()}"


def layout(w, h):
    """Return (scale, text width, headline px, shot left, shot top, shot width) for a canvas."""
    if w == h:
        return h / 900, 760, 78, 70, 520, 1000
    if w / h > 2.2:  # banners: little height, so the text shrinks and the shot starts further in
        k = h / 420
        return k, 430, 48, max(478, w / k * 0.44), 44, max(700, w / k * 0.5)
    k = h / 630
    return k, 500, 58, 566, 74, 940


def card_html(card, fonts):
    _, w, h, eyebrow, head, accent, text, chips, shot = card
    k, text_w, size, left, top, shot_w = layout(w, h)
    wide = w / h > 2.2
    esc = html.escape
    # headlines longer than the hero one shrink to stay on their line
    size = min(size, round(text_w / max(len(head), len(accent)) * 1.92))
    mark = uri("image/svg+xml", ROOT / "docs/assets/brand/levelrail-default.svg")
    chip_html = "".join(f"<i>{esc(c)}</i>" for c in chips)
    pad = 46 if wide else 60
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({fonts[0]});font-weight:100 900}}
@font-face{{font-family:M;src:url({fonts[1]});font-weight:100 900}}
*{{margin:0;box-sizing:border-box}}
html{{zoom:{k}}}
body{{width:{w / k}px;height:{h / k}px;overflow:hidden;position:relative;font-family:I,sans-serif;color:#0b1f2a;-webkit-font-smoothing:antialiased;
background:radial-gradient(ellipse 48% 74% at 0% 0%,#b4ebdf,transparent 72%),radial-gradient(ellipse 46% 74% at 62% -8%,#d6c9fb,transparent 72%),
radial-gradient(ellipse 44% 80% at 100% 8%,#b3def7,transparent 72%),radial-gradient(ellipse 40% 60% at 46% 112%,#cbe8fa,transparent 72%),#fbfdfe}}
.grain{{position:absolute;inset:0;background:{GRAIN};background-size:300px;opacity:.10;mix-blend-mode:multiply}}
.brand{{position:absolute;left:{pad}px;top:{pad - 8}px;display:flex;align-items:center;gap:12px;font-size:{22 if wide else 27}px;font-weight:700;letter-spacing:-.02em}}
.brand img{{height:{34 if wide else 42}px}}
.brand small{{margin-left:6px;padding-left:16px;border-left:1px solid #b9ccd6;font:500 15px M,monospace;letter-spacing:0;color:#47606d}}
main{{position:absolute;left:{pad}px;top:{96 if wide else 128}px;width:{text_w}px;{'' if w == h else f'bottom:{24 if wide else 40}px;display:flex;flex-direction:column;justify-content:center'}}}
h1{{font-size:{size}px;line-height:1.07;font-weight:700;letter-spacing:-.038em;white-space:nowrap}}
h1 span{{display:block;color:#0e7490}}
p{{margin-top:{14 if wide else 22}px;max-width:{390 if wide else 450}px;font-size:{17 if wide else 22}px;line-height:1.42;font-weight:450;color:#3f5966}}
.chips{{display:flex;gap:8px;margin-top:{18 if wide else 30}px;white-space:nowrap}}
.chips i{{font-style:normal;font-size:{12.5 if wide else 14.5}px;font-weight:600;padding:7px 13px;border-radius:99px;background:#fff;box-shadow:0 0 0 1px #cfdfe7}}
.shot{{position:absolute;left:{left}px;top:{top}px;width:{shot_w}px;border-radius:15px;overflow:hidden;transform-origin:left center;
transform:perspective(1700px) rotateY(-9deg) rotateX(2deg);box-shadow:0 34px 80px -18px rgba(13,60,80,.42),0 0 0 1px rgba(13,60,80,.13)}}
.shot img{{display:block;width:100%}}
</style><div class="grain"></div>
<div class="brand"><img src="{mark}">Levelrail{f'<small>{esc(eyebrow)}</small>' if eyebrow else ''}</div>
<main><h1>{esc(head)}<span>{esc(accent)}</span></h1><p>{esc(text)}</p>{f'<div class="chips">{chip_html}</div>' if chips else ''}</main>
<div class="shot"><img src="{uri('image/png', SHOTS / f'{shot}-light.png')}"></div>"""


def save(image, out):
    if out.suffix == ".png" and "public/og" not in str(out):
        image.save(out, optimize=True)
    elif out.suffix == ".png":
        # a dithered palette keeps the per page previews near 200 KB
        image.quantize(256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(out, optimize=True)
    elif out.suffix == ".webp":
        image.save(out, quality=88, method=6)
    else:
        image.save(out, quality=88, subsampling=0, optimize=True)


def main():
    only = sys.argv[1:]
    fonts = [uri("font/woff2", FONTS / f) for f in (
        "inter/files/inter-latin-wght-normal.woff2", "geist-mono/files/geist-mono-latin-wght-normal.woff2")]
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(device_scale_factor=2)
        for card in CARDS:
            name, w, h = card[:3]
            if only and not any(o in name for o in only):
                continue
            page.set_viewport_size({"width": w, "height": h})
            page.set_content(card_html(card, fonts))
            page.evaluate("Promise.all([document.fonts.ready, ...[...document.images].map(i => i.decode())])")
            image = Image.open(BytesIO(page.screenshot())).convert("RGB").resize((w, h), Image.LANCZOS)
            save(image, ROOT / name)
            print(f"wrote {name} ({(ROOT / name).stat().st_size // 1024} KB)")
        browser.close()


if __name__ == "__main__":
    main()
