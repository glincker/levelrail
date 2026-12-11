#!/usr/bin/env python3
"""Render the animated day-to-night README banner from a running demo instance.

    python3 scripts/screenshots/hero_banner.py http://127.0.0.1:8171 [out.webp]

Needs Python with playwright and Pillow, plus web/node_modules for the Inter font.
Start the demo with `levelrail demo serve`; on a host with a Docker socket it
refuses to start, so run it in a container without one. Set KEEP_DIR to keep the
screenshots and stills.
"""
import io
import os
import subprocess
import sys
import tempfile
from pathlib import Path

from PIL import Image
from playwright.sync_api import sync_playwright

REPO = Path(__file__).resolve().parents[2]
FONT = REPO / "web/node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2"
BRAND = REPO / "docs/assets/brand"

# Layout is authored at 1200x630 and rendered at 2x, then scaled to SIZE.
W, H, SIZE = 1200, 630, (880, 462)
HOLD_MS, FADE_STEPS, FADE_MS, QUALITY = 3400, 13, 90, 80

SKIES = {
    "day": dict(
        bg="radial-gradient(900px 520px at 88% -10%,#bfe6f5 0,transparent 62%),"
           "radial-gradient(700px 500px at -5% 108%,#d8eff6 0,transparent 60%),#f6fafb",
        ink="#0b1a20", accent="#107292", muted="#48616b", chip="#ffffff", line="#cfe0e6", dark=False,
        orb="left:560px;top:14px;background:#ffc94d;box-shadow:0 0 34px 12px rgba(255,201,77,.45)"),
    "noon": dict(
        bg="radial-gradient(900px 520px at 70% -14%,#a9ddf2 0,transparent 62%),"
           "radial-gradient(700px 500px at -5% 108%,#d4edf5 0,transparent 60%),#f3f9fb",
        ink="#0b1a20", accent="#107292", muted="#48616b", chip="#ffffff", line="#cadde4", dark=False,
        orb="left:800px;top:10px;background:#ffd25f;box-shadow:0 0 40px 14px rgba(255,210,95,.5)"),
    "dusk": dict(
        bg="radial-gradient(900px 560px at 100% 8%,#ffb98a 0,transparent 62%),"
           "radial-gradient(760px 560px at -8% 104%,#cdbdea 0,transparent 62%),#fcefea",
        ink="#1f1630", accent="#a8431f", muted="#5a4a63", chip="#fffaf8", line="#ebd3cb", dark=False,
        orb="left:1050px;top:22px;background:#ff8a4c;box-shadow:0 0 38px 14px rgba(255,138,76,.5)"),
    "night": dict(
        bg="radial-gradient(900px 540px at 92% -12%,#14485c 0,transparent 62%),"
           "radial-gradient(700px 500px at -8% 108%,#16204a 0,transparent 60%),#060b12",
        ink="#f2f7f9", accent="#5cc4e8", muted="#9db3bd", chip="#0e1a22", line="#22343f", dark=True,
        orb="left:1096px;top:14px;background:transparent;box-shadow:inset -9px 3px 0 0 #e8f1ff"),
}

# Same 1.6 ratio as the window, wide enough that each state ends above the fold.
SHOT_VIEW = {"width": 1600, "height": 1000}

# (sky, path, tab to click, card titles to leave out so nothing is cut at the bottom), in day order.
STATES = [
    ("day", "/?board=start", "Metrics", ["Fleet capacity", "Resource counts", "Cost by tag"]),
    ("noon", "/apps/new", None, ["Run builds and apps on another machine"]),
    ("dusk", "/apps/marketing-site/traffic", None, ["Abuse defense"]),
    ("night", "/apps/marketing-site/metrics", None, ["Network I/O", "Disk I/O", "Build duration", "Request rate", "Error rate"]),
]

# Hides demo chrome (banner, setup nudge, help bubble, toasts, loading bars) and the named cards.
TIDY_JS = """(titles) => {
  const hide = (e) => e && (e.style.visibility = 'hidden');
  const drop = (e) => e && (e.style.display = 'none');
  const boxed = (e) => { const c = getComputedStyle(e); return e.dataset.slot === 'card' || parseFloat(c.borderTopWidth) > 0 || c.boxShadow !== 'none'; };
  const card = (e) => { while (e && !(e.offsetHeight > 36 && e.offsetWidth > 300 && boxed(e))) e = e.parentElement; return e; };
  document.querySelectorAll('[role=status]').forEach((e) => { if (/read-only demo|fictional data/i.test(e.textContent)) drop(e); });
  document.querySelectorAll('[data-slot=toast-portal],[data-slot=toast-viewport]').forEach(drop);
  document.querySelectorAll('[data-slot=skeleton], .animate-pulse').forEach(hide);
  document.querySelectorAll('button,a,div').forEach((e) => {
    const r = e.getBoundingClientRect();
    if (getComputedStyle(e).position === 'fixed' && r.width < 90 && r.height < 90 && r.right > innerWidth - 100 && r.bottom > innerHeight - 100) drop(e);
  });
  const own = (e) => [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim();
  const find = (t) => [...document.querySelectorAll('main *')].find((e) => own(e).startsWith(t));
  const setup = find('Set up your dashboard');
  if (setup) drop(card(setup));
  titles.forEach((t) => hide(card(find(t))));
  hide(find('Rate, errors and duration')?.parentElement);
}"""


def page_html(sky: str, shot: Path) -> str:
    s = SKIES[sky]
    mark = (BRAND / f"wordmark-{'dark' if s['dark'] else 'light'}.svg").as_uri()
    # The dashboard is dark under every sky, so the window frame is too.
    bar, edge = "#0d151b", SKIES["night"]["line"]
    chips = "".join(f"<span>{c}</span>" for c in ("660+ templates", "One Go binary", "Apache 2.0"))
    return f"""<!doctype html><meta charset="utf-8"><style>
@font-face{{font-family:I;src:url({FONT.as_uri()});font-weight:100 900}}
*{{margin:0;padding:0;box-sizing:border-box}}
body{{width:{W}px;height:{H}px;overflow:hidden;background:{s['bg']};font-family:I;color:{s['ink']};position:relative}}
.orb{{position:absolute;width:30px;height:30px;border-radius:50%;{s['orb']}}}
.copy{{position:absolute;left:40px;top:0;bottom:0;width:350px;display:flex;flex-direction:column;justify-content:center}}
.mark{{height:42px;align-self:flex-start;margin-bottom:36px}}
h1{{font-size:45px;line-height:1.08;font-weight:600;letter-spacing:-1.6px}}
h1 em{{font-style:normal;color:{s['accent']};display:block}}
p{{margin-top:20px;font-size:21px;line-height:1.45;color:{s['muted']};max-width:330px}}
.chips{{margin-top:30px;display:flex;flex-wrap:wrap;gap:10px;width:330px}}
.chips span{{font-size:16px;font-weight:500;padding:8px 15px;border-radius:99px;background:{s['chip']};border:1px solid {s['line']}}}
.win{{position:absolute;left:402px;top:60px;width:770px;border-radius:14px;overflow:hidden;border:1px solid {edge};
box-shadow:0 30px 60px -20px rgba(8,30,44,.38),0 6px 18px rgba(8,30,44,.12);background:{bar}}}
.bar{{height:28px;display:flex;align-items:center;gap:7px;padding-left:13px;border-bottom:1px solid {edge}}}
.bar i{{width:10px;height:10px;border-radius:50%;background:{edge}}}
.win img{{display:block;width:100%}}
</style><div class="orb"></div>
<div class="copy"><img class="mark" src="{mark}"><h1>Your server.<em>Own your cloud.</em></h1>
<p>Websites, apps and databases on servers you own.</p><div class="chips">{chips}</div></div>
<div class="win"><div class="bar"><i></i><i></i><i></i></div><img src="{shot.as_uri()}"></div>"""


def capture(url: str, work: Path) -> list[Path]:
    state = work / "state.json"
    env = {**os.environ, "LEVELRAIL_URL": url, "LEVELRAIL_USER": "demo", "LEVELRAIL_PASS": "demo-readonly"}
    subprocess.run([sys.executable, str(REPO / "scripts/screenshots/login_state.py"), str(state)], env=env, check=True)
    shots = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        for i, (sky, path, tab, titles) in enumerate(STATES):
            context = browser.new_context(storage_state=str(state), viewport=SHOT_VIEW, device_scale_factor=1.25)
            context.add_init_script("localStorage.setItem('levelrail-theme','dark');"
                                    "localStorage.setItem('demo.tour.dismissed.v1','1')")
            page = context.new_page()
            page.goto(url + path)
            page.wait_for_selector("main")
            page.wait_for_timeout(3000)
            if tab:
                page.get_by_role("tab", name=tab).click()
                page.wait_for_timeout(3000)
            page.evaluate(TIDY_JS, titles)
            shots.append(work / f"shot-{i}.png")
            page.screenshot(path=str(shots[-1]))
            context.close()
        browser.close()
    return shots


def render(shots: list[Path], work: Path) -> list[Image.Image]:
    frames = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        page = browser.new_page(viewport={"width": W, "height": H}, device_scale_factor=2)
        for i, ((sky, *_), shot) in enumerate(zip(STATES, shots)):
            html = work / f"{i}.html"
            html.write_text(page_html(sky, shot))
            page.goto(html.as_uri())
            page.evaluate("document.fonts.ready.then(()=>Promise.all([...document.images].map(i=>i.decode())))")
            frames.append(Image.open(io.BytesIO(page.screenshot())).convert("RGB").resize(SIZE, Image.LANCZOS))
            frames[-1].save(work / f"still-{i}.png")
        browser.close()
    return frames


def main() -> None:
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    url = sys.argv[1].rstrip("/")
    if not FONT.exists():
        sys.exit(f"missing {FONT}: install the web dependencies first")
    out = Path(sys.argv[2]) if len(sys.argv) > 2 else REPO / "docs/assets/readme/hero-day-night.webp"
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(os.environ.get("KEEP_DIR") or tmp).resolve()
        work.mkdir(parents=True, exist_ok=True)
        stills = render(capture(url, work), work)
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


if __name__ == "__main__":
    main()
