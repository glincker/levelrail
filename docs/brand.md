---
title: Brand kit
description: "Logos, colors and ready-made social images for Levelrail, free to use when you write about it, share it or link to it."
"og:url": "https://docs.levelrail.com/brand"
---

Everything here is free to use when you write about Levelrail, post it, or link to it. Right-click an image to save it, or use the file links.

## Logo

The mark is three stacked rails. The wordmark is the mark plus the name in capitals.

| Mark | Mark on dark | Wordmark (for dark) | Wordmark (for light) |
| --- | --- | --- | --- |
| <img src="/assets/brand/png/mark-1024.png" alt="Levelrail mark" width="96" loading="lazy" /> | <img src="/assets/brand/png/mark-on-dark-1024.png" alt="Levelrail mark on a dark square" width="96" loading="lazy" /> | <img src="/assets/brand/png/wordmark-for-dark.png" alt="Levelrail wordmark" width="160" loading="lazy" /> | <img src="/assets/brand/png/wordmark-for-light.png" alt="Levelrail wordmark" width="160" loading="lazy" /> |

Files: [mark.svg](/assets/brand/levelrail-default.svg), [mark-1024.png](/assets/brand/png/mark-1024.png), [mark-on-dark-1024.png](/assets/brand/png/mark-on-dark-1024.png), [wordmark-for-dark.png](/assets/brand/png/wordmark-for-dark.png), [wordmark-for-light.png](/assets/brand/png/wordmark-for-light.png).

Keep clear space around the mark of at least a quarter of its width. Do not recolor it, stretch it, or add effects.

## Colors

| Name | Hex | Use |
| --- | --- | --- |
| Deep | `#06232C` | Shadows, dark surfaces |
| Rail 1 | `#084F67` | Bottom rail, backgrounds |
| Rail 2 | `#107292` | Primary accent on light, middle rail |
| Rail 3 | `#58B1CE` | Highlights, top rail |
| Bright | `#2FB3DC` | Primary accent on dark |

## Social images

Link preview cards are 1200x630, the size most platforms expect.

### Headlines

Pick the line that fits where you are posting.

| Image | Where |
| --- | --- |
| [Your own Vercel. On your server.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og-home.png) 1200x630 | Link previews, the default |
| [Push to git. Get a running app.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/headline-push-1200x630.jpg) 1200x630 | Link previews, the plain version |
| [One command. Your own cloud.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/install.jpg) 1200x630 | Install guides |
| [Leaving Coolify? Bring your apps.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/migrate.jpg) 1200x630 | Migration posts |
| [690+ templates. One click each.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/templates.jpg) 1200x630 | Template posts |
| [Canary deploys, no service mesh.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/canary.jpg) 1200x630 | Deploy strategy posts |
| [Idle apps sleep. Requests wake.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/sleep.jpg) 1200x630 | Resource and cost posts |
| [Ask your server what broke.](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og/mcp.jpg) 1200x630 | AI and MCP posts |

<img src="https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/og-home.png" alt="Levelrail social card: Your own Vercel. On your server." loading="lazy" style="width:100%;border-radius:8px" />

### Sizes per platform

| Platform | Image |
| --- | --- |
| GitHub social preview | [1280x640](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/github-social-1280x640.jpg) |
| X card | [1200x675](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/twitter-card-1200x675.jpg) |
| X header | [1500x500](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/x-header-1500x500.jpg) |
| LinkedIn banner | [1584x396](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/linkedin-banner-1584x396.jpg) |
| Product Hunt gallery | [1270x760](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/producthunt-gallery-1270x760.jpg) |
| dev.to cover | [1000x420](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/devto-cover-1000x420.jpg) |
| Square (Instagram, Discord) | [1080x1080](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/social/square-1080x1080.jpg) |

## Badges

Two badges, each in four styles. Use the matched gradient pair on a README so each reader gets the version that fits their theme.

| Badge | Say it with | Files (under `docs/assets/brand`) |
| --- | --- | --- |
| Deploy to Levelrail | A button that sends a visitor to their own server with your app prefilled. See [Deploy button](/deploy-button). | `deploy-button-split.svg`, `deploy-button-gradient-light.svg`, `deploy-button-gradient-dark.svg`, `deploy-button-outline-light.svg` |
| Deployed with Levelrail | A footer badge for a site or project that runs on Levelrail. | `deployed-with-split.svg`, `deployed-with-gradient-light.svg`, `deployed-with-gradient-dark.svg`, `deployed-with-outline-light.svg` |

- **Small size:** add `-small` before `.svg` for a 32 px tall version (for example `deployed-with-split-small.svg`).
- **PNG fallback:** `png/<name>@2x.png` (80 px tall) for places that do not render SVG, such as some email clients and note apps.
- **Which one:** the split works on any background. The gradient pair is for light and dark pages. The teal outline is the quietest.
- **Rules:** do not recolor, stretch, crop or rotate a badge, and keep it at least 32 px tall with some space around it.
- **Alt text:** use the badge text, for example `Deployed with Levelrail`. Link it to `https://levelrail.com`.

```md
[![Deployed with Levelrail](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deployed-with-split.svg)](https://levelrail.com)
```

```html
<a href="https://levelrail.com">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deployed-with-gradient-dark.svg">
    <img src="https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deployed-with-gradient-light.svg" alt="Deployed with Levelrail" height="40">
  </picture>
</a>
```

The dashboard also gives you the Deployed with Levelrail snippet ready to copy, on the Deploy status badge card of an app's deploy settings. See [Deploy status badge](/deploy-status-badge).

The images load from the jsDelivr CDN, which serves them from this repository.

## One line to use

> Levelrail is a self-hosted deploy platform in a single Go binary: push to git, get HTTPS, live logs, metrics and one-click rollback.

Licensed under Apache 2.0. Source: [github.com/glincker/levelrail](https://github.com/glincker/levelrail).
