---
title: "Deploy to Levelrail button"
description: Add a Deploy to Levelrail button to your project's README so readers can launch it on their own server, with every URL parameter, limits and copy-paste snippets
"og:url": "https://docs.levelrail.com/deploy-button"
---

This page is for the author who adds the button and needs every URL parameter. For the CLI command that builds the link and the badge, see [Deploy links and badge](/deploy-link).

A "Deploy to Levelrail" button is a link you put in your README. A reader who clicks it lands on a page that asks for the address of their own Levelrail server, then opens the new-app form on that server with your image, name, port and health check already filled in. Nothing is created until they review the form and press Deploy.

## How it works

1. The button links to `https://levelrail.com/deploy` with query parameters.
2. That page asks the reader for their server address and remembers it in their browser only. Nothing is sent to any other server.
3. It forwards the parameters to `https://<their-server>/apps/new?deploy=1&...`.
4. The reader's own dashboard validates every parameter, drops anything invalid (and says which ones), and shows a form to review.

## URL format

```text
https://levelrail.com/deploy?image=<image>&name=<name>&port=<port>&env=<KEY1,KEY2>&health=<path>&source=<url>
```

Percent-encode values (`:` as `%3A`, `/` as `%2F`). Only `image` is required for the prefilled form; without a valid `image` the reader sees the normal new-app wizard with a notice.

| Parameter | Meaning | Limits |
| --- | --- | --- |
| `image` | Container image reference, such as `ghcr.io/you/app:1.2` | 255 characters. Lower case path, optional registry host and port, optional tag or `@sha256:` digest. Anything else is rejected |
| `name` | App name | Lower case letters, digits and hyphens, 1 to 63 characters, starting and ending with a letter or digit. Defaults to a name derived from the image |
| `port` | Port the app listens on inside its container | Integer 1 to 65535 |
| `env` | Names of environment variables the app needs, comma separated | Names only, `[A-Z_][A-Z0-9_]*`, up to 64 characters each, at most 50 names. `NAME=value` is rejected |
| `health` | HTTP health check path | Starts with a single `/`, up to 256 characters, no spaces, control characters or backslashes |
| `source` | Project page shown to the reader as "filled in by a link from &lt;host&gt;" | `http` or `https` URL with no username or password, up to 2048 characters. Only the host is displayed; it is not used to build anything |

Unknown parameters are ignored and listed in a notice on the reader's form. The public page forwards only the parameters above, each cut to 2048 characters.

## Badge

Four SVG badges live in this repository under `docs/assets/brand`:

| File | Look | Use it on |
| --- | --- | --- |
| `deploy-button-split.svg` | Dark logo segment, yellow label, 1px border | Any README (the safe default) |
| `deploy-button-gradient-light.svg` | White fill, 2px teal-to-olive gradient border | Light backgrounds |
| `deploy-button-gradient-dark.svg` | Dark fill, 2px cyan-to-yellow gradient border | Dark backgrounds |
| `deploy-button-outline-light.svg` | Pale fill, 2px teal border | Light backgrounds, a quieter look |

The two gradient badges are a matched light and dark pair for the HTML snippet below. Each also comes in a 32 px small size (`-small.svg`) and a 2x PNG fallback; see the [Brand kit](/brand#badges).

The snippets load the badge from the jsDelivr CDN, which serves the file straight from this public repository, so README views never hit the Levelrail site. The `@main` part follows the main branch; pin a release tag instead (for example `@v0.8.4`) if you want a badge that never changes. Only clicking the button reaches `levelrail.com/deploy`.

## Markdown snippet

```md
[![Deploy to Levelrail](https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deploy-button-split.svg)](https://levelrail.com/deploy?image=ghcr.io%2Fyou%2Fapp%3A1.2&port=3000&health=%2Fhealthz&env=DATABASE_URL)
```

## HTML snippet with matching light and dark badges

```html
<a href="https://levelrail.com/deploy?image=ghcr.io%2Fyou%2Fapp%3A1.2&amp;port=3000&amp;health=%2Fhealthz&amp;env=DATABASE_URL">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deploy-button-gradient-dark.svg">
    <img src="https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand/deploy-button-gradient-light.svg" alt="Deploy to Levelrail" height="40">
  </picture>
</a>
```

## Examples

An app published as a Docker image:

```text
https://levelrail.com/deploy?image=ghcr.io%2Fyou%2Fnotes%3A2.0&name=notes&port=8080&health=%2Fhealthz&env=DATABASE_URL,SESSION_KEY
```

An app that lives in a Git repository. `source` points readers at the project; the reader chooses the repository in the new-app wizard when the link has no image:

```text
https://levelrail.com/deploy?name=notes&port=3000&source=https%3A%2F%2Fgithub.com%2Fyou%2Fnotes
```

## Build the snippet in the dashboard

On your own server, open **Apps, New app** and use the "Add a Deploy to Levelrail button to your README" section below the wizard. A segmented control picks what the button deploys:

| Mode | Fields | Link |
| --- | --- | --- |
| Template (recommended) | A template from the catalog | `/deploy?template=<id>` |
| Git repo | Repository URL, branch, name, port, env names | `/deploy?repo=...&branch=...&env=...` |
| Container image | Image, name, port, health path, env names | `levelrail.com/deploy?image=...` |

Each mode shows a live badge preview and the Markdown and HTML snippets with copy buttons. All of them use the one badge above and the same validation as the CLI.

## Git repositories and templates

To prefill from a git repository instead of an image, link to your own dashboard's `/deploy` route. The reader signs in first (the link survives the sign-in), then sees a banner "Prefilled from a link, review before deploying" and the values that were read. Pressing Analyze and review starts the usual new-app flow with the repository filled in. Nothing is created until the final Deploy.

```text
https://<their-server>/deploy?repo=https%3A%2F%2Fgithub.com%2Fyou%2Fapp.git&branch=main&name=app&port=3000
```

| Parameter | Meaning | Limits |
| --- | --- | --- |
| `repo` | Git URL | `https://` or `ssh://` or `user@host:path`. Credentials (`user:pass@`, tokens in the URL), `file`, `javascript`, `data`, `ext` and plain `http` are rejected |
| `branch` | Branch or tag | Plain ref name, up to 200 characters. Needs `repo` |
| `name` | App name | Same rules as above |
| `template` | Catalog template id, instead of `repo` | Must exist in the catalog on that server |
| `port` | Port the app listens on | Integer 1 to 65535 |
| `env` | Names of variables the app needs, comma separated | Names only, same rules as above. They open as empty required inputs on the review step; `NAME=value` is rejected and listed in a warning |

Anything else, including secrets, is ignored and listed in a warning. The link also works when opened directly on a server, so a repository link for a server you run needs no launcher page.

Generate the link and snippets with the CLI, which uses the current profile's instance:

```bash
levelrail-cli deploy-link --repo https://github.com/you/app --branch main --open
```

It prints the link and the Markdown and HTML snippets with the same badge as every other mode. `--template <id>` does the same for a catalog template. In the dashboard, the same output is behind **Get a Deploy button link** on the new-app page and in the **More actions** menu of any app deployed from git. The CLI and the dashboard share their validation rules.

## No server yet

If the reader has no Levelrail server, one command installs it and prints the link that opens the new-app form on the template (use a catalog template id: lowercase letters, digits and hyphens, up to 64 characters):

```bash
curl -fsSL https://levelrail.com/install.sh | sudo sh -s -- --template <id>
```

The flag only changes the final message of the installer: it prints `<dashboard-url>/apps/new?deploy=1&template=<id>`, which the reader opens after creating the admin account. Nothing is deployed until they press Deploy. The same value can be set with `LEVELRAIL_TEMPLATE`.

## Snippets from a template page

Every template page has a Deploy button card with copyable Markdown, HTML and social card tags that point at `https://levelrail.com/deploy?template=<id>`. Paste the Markdown into a README, the HTML into a page, or the card tags into the page head so a shared link previews the button. The template id must be a lowercase DNS-style id (letters, digits and hyphens).

## Security

- The button never carries secrets. Environment variable values are not read from a link, even if someone puts one there; only names are accepted.
- Secrets are entered by the reader on their own server, in password fields, and stored as secrets there.
- The public page does not contact any Levelrail server. It only redirects the browser to the address the reader typed.
- Nothing is deployed from a link alone. The reader reviews the form and must press Deploy.
- Prefilled values are shown as plain text, repository URLs cannot carry credentials, and only https and ssh git URLs are accepted.
- Only deploy links you trust: a link can pick any public image, so check the image and source host shown on the form.

See also [Templates and registry](/templates-and-registry) and [Deploying apps](/deploying-apps).
