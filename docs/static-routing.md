---
title: "Static site routing rules"
sidebarTitle: "Static routing"
description: "Redirects, rewrites, response headers, single page app fallback, a custom 404 page and clean URLs for a static site, published with each deploy."
"og:url": "https://docs.levelrail.com/static-routing"
---

## What this covers

A static site (`build.type: static`, see [Static pages](/pages)) can carry its own routing rules in the repository. They are read at deploy time, compiled, and published together with the files, so a rollback restores the rules that went with that version of the site. This page covers the `_redirects` and `_headers` files, the matching `app.yaml` fields, the serving options, the order rules are evaluated in, and how to test them.

## Where rules come from

| Source | What it holds |
| --- | --- |
| `_redirects` in the published directory | Redirects, rewrites and status rules, in Netlify syntax |
| `_headers` in the published directory | Response headers per path, in Netlify syntax |
| `routes:` in `app.yaml` | The same rules as YAML |
| `headers:` in `app.yaml` | The same header rules as YAML |
| `static:` in `app.yaml` | Single page app fallback, clean URLs, trailing slash, 404 page |

The two files are removed from the served tree when the deploy is published, so visitors cannot download them. Rules from `app.yaml` rank before rules from `_redirects`.

## `_redirects`

One rule per line: `from [query matches] to [status[!]]`. Lines starting with `#` are comments.

```text
# Redirect a single page
/home            /                       301
# Splat: everything under /blog moves
/blog/*          /news/:splat
# Placeholders
/news/:year/:slug  /articles/:year/:slug
# Query string match
/store id=:id    /products/:id           301
# Rewrite (the URL does not change)
/app/*           /app/index.html         200
# Serve a page with a 404 status
/ecommerce/*     /store-closed.html      404
# Force a rule even when a file exists at the path
/index.html      /                       301!
```

- The default status is `301`. Supported statuses: `200` (rewrite), `301`, `302`, `303`, `307`, `308`, and `404`, `410`, `451` (answer with the page named by the destination).
- `:name` matches one path segment and `*` matches the rest of the path (last segment only). Both can be used in the destination. `*` is available as `:splat`.
- Matching ignores case and a trailing slash.
- The visitor's query string is passed on to a redirect destination that has no query of its own.
- A `200` rewrite must point at a path on this site. Rewriting to another site (a proxy) is not supported; use a path forwarder on the domain instead.
- Conditions such as `Country=`, `Language=`, `Role=` and `Cookie=` need an edge runtime and are not supported. A line that uses one is skipped and reported.

## `_headers`

A path line, then indented header lines. Use `! Name` to remove a header.

```text
/*
  X-Frame-Options: DENY
  X-Content-Type-Options: nosniff
/assets/*
  Cache-Control: public, max-age=31536000, immutable
  ! Server
```

Every block whose path matches the request applies. If the same header is set more than once, the values are joined with `, `. Headers the ingress manages (`Host`, `Content-Length`, `Connection`, `Transfer-Encoding`, `X-Forwarded-*` and a few others) cannot be set. Header names must be valid tokens and values must be a single line.

## `app.yaml`

```yaml
services:
  site:
    build: { type: static, command: npm run build, publish: dist }
    domains: [www.example.com]
    routes:
      - { from: /blog/*, to: "/news/:splat", status: 301 }
      - { from: /store, to: "/products/:id", query: { id: ":id" } }
      - { from: /index.html, to: /, status: 301, force: true }
    headers:
      - path: "/*"
        values: { X-Frame-Options: DENY }
        remove: [Server]
    static:
      spa: true
      cleanUrls: true
      trailingSlash: remove
      notFound: 404.html
```

| Field | Meaning |
| --- | --- |
| `routes[].from`, `to`, `status`, `force`, `query` | One rule, same meaning as a `_redirects` line. `query` maps a parameter name to a literal or `:name`. |
| `headers[].path`, `values`, `remove` | One header block. |
| `static.spa` | Serve `index.html` with status 200 for unknown paths that have no file extension. |
| `static.cleanUrls` | On by default for static sites: `/about` serves `about.html` or `about/index.html`, `/about.html` redirects to `/about` and `/docs` serves `docs/index.html`. Set `cleanUrls: false` (or the dashboard and CLI `clean-urls off`) to serve files only at their exact path. Dashboard settings win over `app.yaml`, which wins over `_redirects`. |
| `static.trailingSlash` | `add` or `remove` redirects to the chosen form; `off` (default) leaves paths as requested. |
| `static.notFound` | The page served with status 404. Defaults to `404.html` when it exists. |

These fields are only valid with `build.type: static`. A mistake in them fails the deploy before anything is published.

## Order of evaluation

1. **Rules**, in order: `app.yaml` `routes`, then `_redirects`. The first rule that matches wins. A rule that is not forced (`!` or `force: true`) is skipped when a file exists at the requested path, so a stray rule cannot hide real content.
2. **Files**: the exact file, then `path.html` when clean URLs are on, then `path/index.html`. Trailing slash and clean URL redirects happen here.
3. **Single page app fallback**, when `static.spa` is on: a path with no file and no extension serves `index.html` with status 200. A missing `/app.js` still returns 404.
4. **404 page**, served with status 404. If there is none, a plain 404 response.

A redirect that would send a request to the path it came from is skipped rather than looping.

## Proxy a path to another app

A rule whose target is `app://<name>/<path>` with status `200` forwards matching requests to another app on the same Levelrail. The browser sees one origin, so the page needs no CORS setup.

```
# _redirects
/api/*  app://my-api/:splat  200
/health app://my-api/healthz 200
```

```yaml
# app.yaml
routes:
  - from: /api/*
    to: app://my-api/v1/:splat
    status: 200
```

The same rule can be added in the dashboard rules or with `pages routes add my-site '/api/*' 'app://my-api/:splat'` (status defaults to 200 for an `app://` target).

How it behaves:

- The target is an app name on this Levelrail, never a URL. The control plane resolves it to the app's internal address, so a rule cannot reach an arbitrary host.
- `from` takes literal segments and an optional trailing `*`. `:splat` in the target is replaced by what `*` matched. `/api/*` with `app://my-api/v1/:splat` sends `/api/users/7` to `/v1/users/7`. The query string is carried over.
- All methods are forwarded and request and response bodies stream. Hop by hop headers are dropped, and `X-Forwarded-*` headers are set by the proxy, never taken from the client.
- A proxy rule applies even when a file exists at the path, so keep it to paths that are not files. The site password gate, when set, is checked first.
- Request paths with `.` or `..` segments get a 400. A captured path holding a space, `?`, `#` or a non ASCII character does not match the rule and falls through to the files.
- Proxy rules are served on the live site only. Per-deploy hosts and pull request previews serve files only.
- When the target app does not exist, is not running, or is the site itself, the path answers 502 with a fixed message. The routing rules API marks the rule with `kind: proxy` and `target_state` (`ok`, `missing` or `self`), and the site checks card lists a proxy target that is not reachable.
- Writing a dashboard rule needs read access to the target app. A rule for an app you cannot read, or one that does not exist, is refused with the same message. A rule that is the site itself is refused.
- Who may name a target: a deploy that carries proxy rules is checked against the target app the same way as the dashboard rules, so the acting principal needs deploy access to it. A target behind an access gate (auth gate or basic auth on any of its domains), with a geo, shield (rate limit) or forwarder policy on any domain, or in a protected environment is refused with the same message as a missing one. The controller applies the same check on every pass, so a target that gains one of these later answers 502, and so does a rollback to an older tree. A target that does not exist and one you cannot read fail with the same message, which names the target. A manual or upload deploy, including `source_url`, acts as the caller. A git push, hook, replay or queued deploy has no interactive caller, so the target must be in the site's own team and project, pass the same checks, and already be served by the site's live rules. A new target is refused with the same message plus a hint to deploy from the dashboard or CLI, where you approve it. An app with no domain is internal only: you need deploy access to it, and only an interactive deploy can add it. Pull request previews drop proxy rules and say so in the deploy log.
- The target's team and project are recorded at deploy. If the app is later moved elsewhere the path answers 502 until the site is redeployed. A site deployed before this record keeps serving until its next deploy.
- Proxy responses never set cookies on the site origin: `Set-Cookie` from the target is removed, and `X-Content-Type-Options: nosniff` is added. A `Location` header that names the target's internal address is made relative.
- At most `APP_PAGES_PROXY_MAX_RULES` proxy rules per site. A proxy route caps the request body at the `pages.proxy_max_body_mb` runtime setting (default 10 MiB, seeded by `APP_PAGES_PROXY_MAX_BODY_MB`) and waits at most the `pages.proxy_response_timeout` runtime setting (default 30s, seeded by `APP_PAGES_PROXY_RESPONSE_TIMEOUT`) for the target to start answering, then returns 502. WebSocket upgrades stay allowed. Both apply at the next ingress refresh.
- Rule paths and targets must not contain `{` or `}`. The `Cookie` header is never forwarded, and when the site has a password gate the `Authorization` header is dropped too.
- The controller re-checks each target's team and project on every pass. A proxy with no recorded scope (rules written before scopes existed) answers 502 until the site is redeployed. Saving settings or rules never widens a recorded scope: a target that moved teams loses its scope and answers 502 until a real deploy, and a scope is only added for a target the saving request was just authorized for.

## Safety

- Redirect destinations are either a path on this site or an absolute `http` or `https` URL. A destination that starts with `//`, contains backslashes or whitespace, carries credentials, or uses a placeholder in its host is rejected, so a rule cannot become an open redirect.
- Values captured from the request are re-escaped before they are placed in a `Location` header.
- Header names and values are checked for control characters, so a rule cannot inject a second header.
- Matching uses linear time regular expressions, so a crafted URL cannot stall the ingress.

## Limits

| Environment variable | Default | Meaning |
| --- | --- | --- |
| `APP_STATIC_ROUTES_MAX_RULES` | `1000` | Redirect and rewrite rules per site |
| `APP_STATIC_ROUTES_MAX_HEADER_BLOCKS` | `100` | Header blocks per site |
| `APP_STATIC_ROUTES_MAX_FILE_BYTES` | `262144` | Size of each of `_redirects` and `_headers` |
| `APP_STATIC_ROUTES_MAX_VALUE_LEN` | `2048` | Length of one path, destination or header value |
| `APP_PAGES_PROXY_MAX_RULES` | `20` | Proxy rules per site |
| `APP_PAGES_PROXY_MAX_BODY_MB` | `10` | Request body cap on proxy routes, in MiB (runtime setting `pages.proxy_max_body_mb`) |
| `APP_PAGES_PROXY_RESPONSE_TIMEOUT` | `30s` | Wait for a proxy target's response headers (runtime setting `pages.proxy_response_timeout`) |

Going over a cap fails the deploy with the variable's name in the message.

## Problems and the deploy log

A bad line in `_redirects` or `_headers` is skipped, never applied half understood, and reported in the deploy log under **Compile routing rules** with its file and line number. The same problems are listed on the **Routing rules** page of the app. The previous deploy keeps serving until the new one is published, and a failed deploy leaves its rules untouched.

## See the rules and test a URL

The **Routing rules** page of a static app (Traffic section of the app menu) shows the parsed rules, header blocks, options and any problems. **Test a URL** runs a path through the live rules and files and shows which rule or file answered, the status, and each step considered. **Check rules before deploying** parses pasted `_redirects` or `_headers` text without deploying.

The same from the CLI and the API:

```bash
levelrail-cli static-sites routes show my-site
levelrail-cli static-sites routes test my-site /old --request-query "ref=x"
levelrail-cli static-sites routes lint my-site --redirects ./public/_redirects --headers ./public/_headers
```

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/apps/{name}/static-routes` | `read` |
| `POST` | `/api/v1/apps/{name}/static-routes/test` | `read` |
| `POST` | `/api/v1/apps/{name}/static-routes/lint` | `read` |

`lint` exits non-zero when the text has problems, so it fits a CI step.

## Site checks

`levelrail-cli pages checks my-site` prints the health score and findings shown
in the dashboard: broken links, large files, missing tags. In CI, add
`--fail-on warn` or `--fail-on fail` to exit non-zero when a finding is that bad.
`--json` prints the full result.

## Redirect broken links

After you move pages, list the most requested addresses that answer 404 and redirect the clear matches in one save:

```bash
levelrail-cli pages broken-links my-site --dir ./dist
levelrail-cli pages broken-links my-site --dir ./dist --fix
```

- `--window` is `24h`, `7d` (default) or `30d`. The list is a top list, not every broken address.
- A target is suggested only when the live site serves it and it matches apart from `.html`, or has the same file name in another folder. Redirect rules ignore case and trailing slashes, so for those publish the page at the old address. With two equal matches nothing is added. The front page is never a target.
- `--dir` is your local build folder. Without it, targets come from the most visited pages.
- Redirects use status 302. `--permanent` uses 301, which browsers keep for a long time.
- Scanner requests and addresses that a rule already covers are skipped. Existing rules and headers are kept, and the run stops if they changed since the plan.
- `--dry-run` shows the plan, `--yes` skips the question. If the save gets no clear answer, check `pages routes list` before you run it again.

## Default caching and compression

Static sites get these defaults when your rules set nothing for the path.

- **Fingerprinted assets** (a content hash in the file name such as `app.abc123def.js` or `index-9f8e7d6c.css`, or hashed bundles under `/assets/`, `/_astro/`, `/_next/static/` and `/static/`) are sent as `Cache-Control: public, max-age=<N>, immutable`. `N` comes from `APP_STATIC_ASSET_MAX_AGE` (seconds, default 31536000).
- **Everything else** (HTML, JSON manifests, `sw.js`, `service-worker.js`) is sent as `Cache-Control: no-cache`, so browsers revalidate with the ETag.
- A `Cache-Control` set or removed in `_headers` or `app.yaml` always wins.
- Text responses (HTML, CSS, JavaScript, JSON, SVG) are compressed with zstd or gzip when at least `APP_STATIC_COMPRESS_MIN_LENGTH` bytes (default 256). Images, fonts, video and archives are sent as they are.
- **Precompressed files.** If your build writes `app.js.br`, `app.js.zst` or `app.js.gz` beside `app.js`, a browser that accepts that encoding gets the file as written. When a site is published, Levelrail writes the `.br`, `.zst` and `.gz` files for text assets of at least `APP_STATIC_PRECOMPRESS_MIN_LENGTH` bytes (default 1024) that your build did not ship; `APP_STATIC_PRECOMPRESS=off` turns this off. `APP_STATIC_PRECOMPRESS_BROTLI_QUALITY` (0 to 11, default 9) trades publish time for size. `APP_STATIC_PRECOMPRESSED` sets which are served and in what order of preference (default `br,zstd,gzip`, `off` serves none). A changed value applies the next time the ingress configuration reloads.

## Rollback

Rules are stored beside the published files of each deploy. Rolling back to an earlier deploy (see [Rollback](/rollback)) serves that deploy's files and its rules together. Sites published before routing rules existed have none; deploy them once to enable the options.
