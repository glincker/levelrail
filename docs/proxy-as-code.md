---
title: "Proxy as code"
sidebarTitle: "Proxy as code"
description: "Keep the reverse proxy Levelrail manages (nginx, Traefik, Caddy) in your repository as a ProxyIntegration document: export, plan, apply and drift."
"og:url": "https://docs.levelrail.com/proxy-as-code"
---

The reverse proxy setup Levelrail manages is a resource kind, `ProxyIntegration`, so it goes through the same export, plan and apply as the rest of your files. It is beta. There is one per control plane and its name is always `default`.

```yaml
version: 1
kind: ProxyIntegration
metadata:
  name: default
spec:
  provider: nginx
  dynamic_dir: /srv/proxy/conf.d
  container: proxy
  cert_dir: /etc/nginx/certs
```

`provider` is `off`, `traefik`, `nginx`, `caddy` or `haproxy`. Caddy and HAProxy only get a configuration snippet to apply by hand, so they keep the managed integration off. Fields you leave out keep their live value. Static routes and redirects stay in the `Domain` documents of each app.

## Export

```
levelrail-cli proxy export
```

prints the document for the live settings. The API serves the same through `GET /api/v1/export?proxy=true` for a root caller. No secret is ever part of the document.

## Plan and drift

`levelrail-cli apply --dry-run` shows a changed field as one update. It also shows drift: when a managed route file on disk differs from what the provider would write now, or is missing, the plan lists the file names (never the content) and apply rewrites them. The Network page shows the same as a badge with an "Export as code" button.

## Apply

Apply saves the settings through the same call the dashboard uses. The proxy validates the generated files first (nginx runs `nginx -t`), and only then reloads. If validation fails, the previous settings and files stay.

## Import from an existing nginx host

```
levelrail-cli proxy import-nginx /etc/nginx --out ./proxy --container proxy --cert-dir /etc/nginx/certs --dynamic-dir /srv/proxy/conf.d
```

writes one `Domain` document per host, an import report, and, when all three of those flags are given, a `proxy-integration.yaml`. Review the files, then apply them.

See also the [IaC reference](/iac/reference) and [nginx import](/iac/nginx-import).
