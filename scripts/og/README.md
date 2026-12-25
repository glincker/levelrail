# OG and social images

Every social card, platform banner and docs link preview is rendered here, in one light style, from the light dashboard screenshots:

```
python3 scripts/og/render-cards.py              # all cards
python3 scripts/og/render-cards.py og/install   # only paths containing the text
```

Copy, size and screenshot for each file are in the `CARDS` list. Refresh the screenshots first (see `docs/screenshots.md`) and look at each image before committing. Do not hand-edit images.

Published articles load these files from the `main` branch, so replace them in place and never delete or rename them without updating the articles: `docs/assets/og-home.png`, `docs/assets/brand/social/hero-2560x1280-light.jpg`, and `hero.gif`, `hero-day-night.webp`, `carousel-light.webp` and `carousel-dark.webp` in `docs/assets/readme/`. The two carousels come from `python3 scripts/screenshots/carousel.py`.
