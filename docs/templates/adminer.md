---
title: "Run Adminer on Levelrail"
description: "Deploy Adminer from the template catalog: command, ports, required settings and when it was last proven."
"og:url": "https://docs.levelrail.com/templates/adminer"
---

A single-file database admin tool for MySQL, PostgreSQL, SQLite, and more.

| | |
| --- | --- |
| Template id | `adminer` |
| Category | Database Tools |
| Last proven | 2026-10-25, by the catalog smoke run, see [Template status](/templates-status) |
| Platforms | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| Recommended memory | 128 MB |

## Deploy

```bash
levelrail-cli templates deploy adminer --name my-adminer
```

## Upstream

[Adminer documentation](https://www.adminer.org)

## See also

- [Template catalog](/template-catalog)
- [Template status](/templates-status)
- [Domains and ingress](/domains-and-ingress)
