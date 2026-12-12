---
title: "Run Changedetection.io on Levelrail"
description: "Deploy Changedetection.io from the template catalog: command, ports, required settings and when it was last proven."
"og:url": "https://docs.levelrail.com/templates/changedetection"
---

Monitor any webpage for changes and get notified the moment content updates.

| | |
| --- | --- |
| Template id | `changedetection` |
| Category | Monitoring |
| Last proven | 2026-10-25, by the catalog smoke run, see [Template status](/templates-status) |
| Platforms | linux/amd64, linux/arm, linux/arm64 |
| Recommended memory | 256 MB |

## Deploy

```bash
levelrail-cli templates deploy changedetection --name my-changedetection
```

## Upstream

[Changedetection.io documentation](https://github.com/dgtlmoon/changedetection.io/wiki)

## See also

- [Template catalog](/template-catalog)
- [Template status](/templates-status)
- [Domains and ingress](/domains-and-ingress)
