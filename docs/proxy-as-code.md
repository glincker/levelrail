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

`provider` is `off`, `traefik`, `nginx`, `caddy` or `haproxy`. Caddy and HAProxy only get a configuration snippet to apply by hand, so they keep the managed integration off. Fields you leave out keep their live value. Everything set per domain (sign-in, firewall, path rules, limits, cache, certificates) lives in the [`Domain`](/iac/resources#domain) documents of each app.

## Export

```
levelrail-cli proxy export
```

prints the document for the live settings. The API serves the same through `GET /api/v1/export?proxy=true` for a root caller. No secret is ever part of the document.

## Plan and drift

`levelrail-cli apply --dry-run` shows a changed field as one update. It also shows drift: when a managed route file on disk differs from what the provider would write now, or is missing, the plan lists the file names (never the content) and apply rewrites them. The Network page shows the same as a badge with an "Export as code" button.

## Apply

Apply saves the settings through the same call the dashboard uses. The proxy validates the generated files first (nginx runs `nginx -t`), and only then reloads. If validation fails, the previous settings and files stay.

A new host in a `Domain` document is attached to its app just before its protections (sign-in, firewall, limits) are stored, so it can answer without them for a moment. If one cannot be stored, the host is taken off again.

## Import from an existing nginx host

```
levelrail-cli proxy import-nginx /etc/nginx --out ./proxy --container proxy --cert-dir /etc/nginx/certs --dynamic-dir /srv/proxy/conf.d
```

writes one `Domain` document per host, an import report, and, when all three of those flags are given, a `proxy-integration.yaml`. Review the files, then apply them.

## Check a config repository

If your nginx or HAProxy configuration already lives in its own Git repository, Levelrail can watch it and check every new commit. It only reports. It never writes to the repository, and it never changes a running proxy.

```
levelrail-cli proxy repo connect edge --url https://github.com/acme/edge-proxy.git --engine nginx --path conf
levelrail-cli proxy repo check edge
levelrail-cli proxy repo releases edge
levelrail-cli proxy repo disconnect edge --yes
```

The same actions are in the dashboard at `/network/proxy-repos`. Only a root caller can see or change them. A private repository uses a saved git connection for the same host; the credential is never shown or logged.

The branch is fetched every `proxy.repo_interval_seconds`, and on request. A commit status is posted on GitHub when the connection allows it.

Each check ends in one of three verdicts:

| Verdict | Meaning |
|---|---|
| `passed` | The proxy accepted the files. |
| `failed` | The proxy rejected them, or the files hold a secret, a symbolic link or too much data. Each finding names a file and line where the proxy gives one. |
| `could_not_check` | No answer: the checker could not run, a host name did not resolve, a certificate is missing, a directive loads code (Lua, njs, Perl or a module), the output was too long, or the engine has no check command (Traefik). This is not a pass. |

`proxy repo check` exits 0 only on `passed`.

When the repository cannot be fetched there is no verdict. The card says which it was: the branch does not exist, the credentials were refused, no repository is at that address, or the saved connection can no longer be used.

An `include` of a file outside the checked folder, such as `/etc/nginx/conf.d/*.conf`, is reported with its file and line, and the proxy check is not run. The parameter files in the nginx image (`mime.types`, `fastcgi_params` and the like) are allowed.

A repository that cannot be fetched is retried less often, up to `proxy.repo_max_backoff_seconds`. At most `proxy.repo_max_parallel_checks` checks run at once, and one repository is never checked twice at the same time.

The check runs in a throwaway container with no network, no mounted folders, a read only root, no privileges, and limits on memory and CPU (`proxy.check_memory_mb`, `proxy.check_cpu_millis`). Set `proxy.check_image_nginx` or `proxy.check_image_haproxy` to the image your proxy really runs, so the answer matches it.

See also the [IaC reference](/iac/reference) and [nginx import](/iac/nginx-import).
