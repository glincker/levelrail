---
title: "Run BookStack on Levelrail"
description: "Deploy BookStack from the template catalog: command, ports, required settings and when it was last proven."
"og:url": "https://docs.levelrail.com/templates/bookstack"
---

A simple, self-hosted platform for organizing documentation into books, chapters, and pages.

| | |
| --- | --- |
| Template id | `bookstack` |
| Category | Productivity |
| Last proven | 2026-10-25, by the catalog smoke run, see [Template status](/templates-status) |
| Platforms | linux/amd64, linux/arm64 |
| Recommended memory | 512 MB |

## Deploy

```bash
levelrail-cli templates deploy bookstack --name my-bookstack
```

## Upstream

[BookStack documentation](https://www.bookstackapp.com/docs/)

## See also

- [Template catalog](/template-catalog)
- [Template status](/templates-status)
- [Domains and ingress](/domains-and-ingress)
