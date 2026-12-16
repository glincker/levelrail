# OG and social images

The README banner and the home social cards (GitHub social preview and Twitter card) are rendered here:

```
python3 scripts/screenshots/carousel.py   # demo captures and the README carousel
python3 scripts/og/render-hero.py         # banner and social cards from those captures
```

All other cards are rendered outside this repository and copied into `docs/assets` and `docs/public/og`. Do not hand-edit images, and do not let that copy step overwrite the files listed above.
