#!/usr/bin/env python3
"""Render the animated README banners from a running demo instance.

    python3 scripts/screenshots/hero_banner.py http://127.0.0.1:8171 [out_dir]

Writes hero-day-night.webp (light background, dark dashboard) for light mode and
hero-day-night-dark.webp (dark background, light dashboard) for dark mode.
Needs Python with playwright and Pillow, plus web/node_modules for the fonts.
Start the demo with `levelrail demo serve`; on a host with a Docker socket it
refuses to start, so run it in a container without one. Set KEEP_DIR to keep the
screenshots and stills.
"""
import io
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

from PIL import Image
from playwright.sync_api import sync_playwright

REPO = Path(__file__).resolve().parents[2]
FONTS = REPO / "web/node_modules/@fontsource-variable"
FONT = FONTS / "inter/files/inter-latin-wght-normal.woff2"
MONO = FONTS / "geist-mono/files/geist-mono-latin-wght-normal.woff2"
BRAND = REPO / "docs/assets/brand"

W, H = 1200, 630
HOLD_MS, FADE_STEPS, FADE_MS, QUALITY = 3000, 8, 70, 82
SHOT_VIEW = {"width": 800, "height": 820}
# Canvas pixels per dashboard pixel: high enough that numbers read at 830px wide.
ZOOM = 1.08
CHIPS = [("660+ templates", "a"), ("One Go binary", "a"), ("Apache 2.0", "b")]
SUB = "The lightweight, self-hosted way to run websites, apps and databases on servers you own."

# One entry per frame. drop: (how far to climb from the text, text) of blocks to leave out.
# top: app pixels cut from the top of the shot to bring the interesting part into view.
SLIDES = [
    dict(head=("Your server.", "Own your cloud."), path="/?board=start",
         drop=[("card", "Set up your dashboard"), ("card", "thing needs attention"),
               ("card", "Could you recover today?")]),
    dict(head=("Your own Vercel.", "On your server."),
         path="/apps/marketing-site/deploys/dep_marketing-site_007/logs", drop=[]),
    dict(head=("Push to deploy.", "Keep the data."), path="/backups",
         drop=[("card", "resources protected"), ("card", "Recovery posture"),
               ("card", "Could you recover today?"), ("row", "pg-analytics"), ("row", "n8n/n8n-data"), ("row", "legacy-mysql"),
               ("row", "redis-cache"), ("card", "Encryption and bucket safety")]),
    dict(head=("660+ apps.", "One click away."), path="/templates", drop=[], top=270),
]

# Keyed by README colour mode. The dashboard takes the opposite theme for contrast.
MODES = {
    "light": dict(
        file="hero-day-night.webp", shot="dark", mark="wordmark-light.svg", bg="#f6f8fa", ink="#0e1013",
        sub="#4a525a", url="#0d6a86", frame="#0a0d10", ring="rgba(13,106,134,.35)", shadow=".30",
        grad="linear-gradient(90deg,#0d6a86 0%,#3f7d6a 55%,#808500 100%)",
        a=("#eef35f", "#cdd23a", "#12150a"), b=("rgba(13,106,134,.12)", "rgba(13,106,134,.4)", "#0b556b"),
        glows=["52% 80% at 100% 0%,rgba(47,179,220,.75)", "40% 70% at 62% 0%,rgba(150,130,255,.55)",
               "34% 60% at 0% 0%,rgba(90,210,180,.65)", "30% 55% at 100% 80%,rgba(238,243,95,.6)"]),
    "dark": dict(
        file="hero-day-night-dark.webp", shot="light", mark="wordmark-dark.svg", bg="#050709", ink="#f4f6f8",
        sub="#9aa6ae", url="#5cc4e8", frame="#ffffff", ring="rgba(92,196,232,.55)", shadow=".70",
        grad="linear-gradient(90deg,#5cc4e8 0%,#9fe0c8 45%,#eef35f 100%)",
        a=("#eef35f", "#eef35f", "#12150a"), b=("rgba(92,196,232,.16)", "rgba(92,196,232,.5)", "#bfeaf7"),
        glows=["52% 80% at 100% 0%,rgba(47,179,220,.55)", "40% 70% at 62% 0%,rgba(70,100,235,.45)",
               "34% 60% at 0% 0%,rgba(20,170,150,.5)", "26% 45% at 90% 0%,rgba(238,243,95,.28)"]),
}

# Hides demo chrome (banner, help bubble, toasts, loading bars) and each slide's dropped blocks.
TIDY_JS = """(drops) => {
  const gone = (e) => e && (e.style.display = 'none');
  document.querySelectorAll('[role=status]').forEach((e) => { if (/read-only demo|fictional data/i.test(e.textContent)) gone(e); });
  gone(document.querySelector('header'));
  const crumbs = [...document.querySelectorAll('button')].find((e) => e.textContent.trim() === 'All projects');
  gone(crumbs && crumbs.parentElement);
  document.querySelectorAll('[data-slot=toast-portal],[data-slot=toast-viewport]').forEach(gone);
  document.querySelectorAll('[data-slot=skeleton], .animate-pulse').forEach((e) => (e.style.visibility = 'hidden'));
  document.querySelectorAll('button,a,div').forEach((e) => {
    const r = e.getBoundingClientRect();
    if (getComputedStyle(e).position === 'fixed' && r.width < 90 && r.height < 90 && r.right > innerWidth - 100 && r.bottom > innerHeight - 100) gone(e);
  });
  const own = (e) => [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim();
  const boxed = (e) => { const c = getComputedStyle(e); return e.dataset.slot === 'card' || parseFloat(c.borderTopWidth) > 0 || c.boxShadow !== 'none'; };
  const stop = {
    card: (e) => e.offsetHeight > 36 && e.offsetWidth > 300 && boxed(e),
    row: (e) => e.offsetHeight > 40 && e.offsetWidth > 600,
    column: (e) => e.parentElement.offsetWidth > 300,
  };
  const missing = [];
  for (const [kind, text] of drops) {
    let e = [...document.querySelectorAll('main *')].find((x) => x.offsetParent && own(x).includes(text));
    while (e && !stop[kind](e)) e = e.parentElement;
    if (e) gone(e); else missing.push(text);
  }
  return missing;
}"""


def docs_host() -> str:
    return re.search(r"^docs_url:\s*https?://(\S+)", (REPO / "brand.yaml").read_text(), re.M).group(1)


def page_html(mode: dict, slide: dict, shot: Path) -> str:
    m = mode
    glows = ",".join(f"radial-gradient(ellipse {g},transparent 72%)" for g in m["glows"])
    kinds = "".join(f"li.{k}{{background:{m[k][0]};box-shadow:inset 0 0 0 1px {m[k][1]};color:{m[k][2]}}}" for k in "ab")
    chips = "".join(f'<li class="{kind}">{label}</li>' for label, kind in CHIPS)
    fw, fh = round(SHOT_VIEW["width"] * ZOOM), round(SHOT_VIEW["height"] * ZOOM)
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({FONT.as_uri()});font-weight:100 900}}
@font-face{{font-family:M;src:url({MONO.as_uri()});font-weight:100 900}}
*{{margin:0;padding:0;box-sizing:border-box}}
body{{width:{W}px;height:{H}px;overflow:hidden;position:relative;background:{glows},{m['bg']};
font-family:I;color:{m['ink']};-webkit-font-smoothing:antialiased}}
.mark{{position:absolute;left:56px;top:44px;height:52px}}
.copy{{position:absolute;left:56px;top:150px;width:490px;z-index:3}}
h1{{font-size:56px;line-height:1.1;font-weight:550;letter-spacing:-2px;white-space:nowrap}}
h1 span,h1 em{{display:block;width:max-content}}
h1 em{{font-style:normal;background:{m['grad']};-webkit-background-clip:text;background-clip:text;color:transparent;padding-right:3px}}
p{{margin-top:22px;font-size:21px;line-height:1.45;color:{m['sub']};width:430px}}
ul{{list-style:none;margin-top:26px;display:flex;flex-wrap:wrap;gap:10px;width:460px}}
li{{font-family:M;font-size:16px;font-weight:550;padding:8px 15px;border-radius:99px}}
{kinds}
.url{{position:absolute;left:56px;bottom:36px;font-family:M;font-size:21px;color:{m['url']}}}
.frame{{position:absolute;left:556px;top:104px;width:{fw}px;height:{fh}px;transform-origin:0 0;
transform:perspective(2600px) rotateY(-9deg) rotateX(2deg) rotateZ(-1deg);border-radius:18px;overflow:hidden;
background:{m['frame']};box-shadow:0 0 0 1px {m['ring']},0 0 54px rgba(47,179,220,.28),-24px 40px 70px rgba(8,30,44,{m['shadow']})}}
.frame img{{display:block;width:100%}}
.pill{{position:absolute;left:538px;top:52px;z-index:4;display:flex;align-items:center;gap:10px;padding:10px 18px;
border-radius:13px;background:#090c0f;color:#e3e8ec;font-family:M;font-size:20px;
box-shadow:inset 0 0 0 1px #2a323a,0 12px 30px rgba(0,0,0,.4)}}
.pill i{{width:10px;height:10px;border-radius:50%;background:#eef35f;box-shadow:0 0 10px #eef35f}}
</style>
<img class="mark" src="{(BRAND / m['mark']).as_uri()}">
<div class="copy"><h1><span>{slide['head'][0]}</span><em>{slide['head'][1]}</em></h1><p>{SUB}</p><ul>{chips}</ul></div>
<div class="url">{docs_host()}</div>
<div class="frame"><img style="margin-top:-{round(slide.get('top', 0) * ZOOM)}px" src="{shot.as_uri()}"></div>
<div class="pill"><i></i>git push</div>"""


def capture(url: str, work: Path) -> dict[str, list[Path]]:
    state = work / "state.json"
    env = {**os.environ, "LEVELRAIL_URL": url, "LEVELRAIL_USER": "demo", "LEVELRAIL_PASS": "demo-readonly"}
    subprocess.run([sys.executable, str(REPO / "scripts/screenshots/login_state.py"), str(state)], env=env, check=True)
    shots = {}
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        for name, mode in MODES.items():
            context = browser.new_context(storage_state=str(state), viewport=SHOT_VIEW, device_scale_factor=2)
            context.add_init_script(f"localStorage.setItem('levelrail-theme','{mode['shot']}');"
                                    "localStorage.setItem('demo.tour.dismissed.v1','1');"
                                    "localStorage.setItem('sidebar_state','false');"
                                    "document.cookie='sidebar_state=false;path=/'")
            page = context.new_page()
            shots[name] = []
            for i, slide in enumerate(SLIDES):
                page.set_viewport_size({**SHOT_VIEW, "height": SHOT_VIEW["height"] + slide.get("top", 0)})
                page.goto(url + slide["path"])
                page.wait_for_selector("main")
                page.wait_for_timeout(3500)
                missing = page.evaluate(TIDY_JS, slide["drop"])
                if missing:
                    sys.exit(f"{slide['path']}: text not found, update SLIDES: {missing}")
                shots[name].append(work / f"shot-{name}-{i}.png")
                page.screenshot(path=str(shots[name][-1]))
            context.close()
        browser.close()
    return shots


def render(shots: dict[str, list[Path]], work: Path) -> dict[str, list[Image.Image]]:
    stills = {}
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        page = browser.new_page(viewport={"width": W, "height": H}, device_scale_factor=2)
        for name, mode in MODES.items():
            stills[name] = []
            for i, (slide, shot) in enumerate(zip(SLIDES, shots[name])):
                html = work / f"{name}-{i}.html"
                html.write_text(page_html(mode, slide, shot))
                page.goto(html.as_uri())
                page.evaluate("document.fonts.ready.then(()=>Promise.all([...document.images].map(i=>i.decode())))")
                still = Image.open(io.BytesIO(page.screenshot())).convert("RGB").resize((W, H), Image.LANCZOS)
                still.save(work / f"still-{name}-{i}.png")
                stills[name].append(still)
        browser.close()
    return stills


def animate(stills: list[Image.Image], out: Path) -> None:
    frames, durations = [], []
    for i, still in enumerate(stills):
        frames.append(still)
        durations.append(HOLD_MS)
        following = stills[(i + 1) % len(stills)]
        for step in range(1, FADE_STEPS):
            t = step / FADE_STEPS
            frames.append(Image.blend(still, following, t * t * (3 - 2 * t)))
            durations.append(FADE_MS)
    frames[0].save(out, save_all=True, append_images=frames[1:], duration=durations,
                   loop=0, quality=QUALITY, method=6)
    print(f"{out}: {len(frames)} frames, {out.stat().st_size / 1024:.0f} KB, {sum(durations) / 1000:.1f}s loop")


def main() -> None:
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    url = sys.argv[1].rstrip("/")
    for font in (FONT, MONO):
        if not font.exists():
            sys.exit(f"missing {font}: install the web dependencies first")
    out = Path(sys.argv[2]) if len(sys.argv) > 2 else REPO / "docs/assets/readme"
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(os.environ.get("KEEP_DIR") or tmp).resolve()
        work.mkdir(parents=True, exist_ok=True)
        stills = render(capture(url, work), work)
    for name, mode in MODES.items():
        animate(stills[name], out / mode["file"])


if __name__ == "__main__":
    main()
