<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/brand/levelrail-lockup-dark.svg"><img src="docs/assets/brand/levelrail-lockup.svg" alt="Levelrail by GLINR Studios" height="72"></picture></a></p>
<h3>Levelrail: open source self-hosted PaaS, a Vercel and Coolify alternative</h3>
<p><strong>Your own cloud, on your own servers: ship apps, databases and AI tools with one git push.</strong><br>
Open source PaaS with git push deploys, free HTTPS, managed databases, preview environments, instant rollbacks and 660+ one-click apps, from one lightweight Go binary that idles at 223 MB of RAM.</p>
<p><code>brew install levelrail</code> &middot; <a href="#install"><b>Install</b></a> &middot; <a href="https://demo.levelrail.com"><b>Try the live demo</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="GitHub stars"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Total downloads"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Docker Hub pulls"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="License: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Latest release"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Homebrew formula"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="Ask DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Live demo"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail on Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Levelrail MCP server on Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Website</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Docs</a> &middot;
  <a href="#install">Install</a> &middot;
  <a href="#quickstart">Quickstart</a> &middot;
  <a href="#why-levelrail">Why Levelrail</a> &middot;
  <a href="docs/faq.md">FAQ</a> &middot;
  <a href="docs/roadmap.md">Roadmap</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discussions</a>
</p>
<!-- i18n-nav:start -->
<sub>English &middot; <a href="docs/i18n/README.zh-Hans.md">简体中文</a> &middot; <a href="docs/i18n/README.es.md">Español</a> &middot; <a href="docs/i18n/README.pt-BR.md">Português (BR)</a> &middot; <a href="docs/i18n/README.de.md">Deutsch</a> &middot; <a href="docs/i18n/README.fr.md">Français</a> &middot; <a href="docs/i18n/README.ja.md">日本語</a> &middot; <a href="docs/i18n/README.ru.md">Русский</a></sub>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/brand/social/github-social-1280x640.jpg"><img src="docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: a lightweight, self-hosted deployment platform. Try the live demo." width="880"></picture></a>
</div>

<h2 align="center">A quick look at the dashboard</h2>

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/carousel-dark.webp"><img src="docs/assets/readme/carousel-light.webp" alt="Levelrail dashboard tour: dashboard, live deploy logs, databases, branches, SQL console and schema map" width="880"></picture></p>

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-apps-list-dark.webp"><img src="docs/assets/readme/gallery-apps-list-light.webp" alt="Levelrail dashboard: All your apps on one screen" width="100%"></picture></a><br />
      <strong>All your apps on one screen</strong><br />Health, TLS, traffic and errors at a glance.
    </td>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Levelrail dashboard: Deploy from anywhere" width="100%"></picture></a><br />
      <strong>Deploy from anywhere</strong><br />A repo, a template, an image or a folder.
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-app-metrics-dark.webp"><img src="docs/assets/readme/gallery-app-metrics-light.webp" alt="Levelrail dashboard: Live metrics, built in" width="100%"></picture></a><br />
      <strong>Live metrics, built in</strong><br />CPU, memory, network and disk, with deploys marked.
    </td>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-domains-list-dark.webp"><img src="docs/assets/readme/gallery-domains-list-light.webp" alt="Levelrail dashboard: Domains with HTTPS" width="100%"></picture></a><br />
      <strong>Domains with HTTPS</strong><br />Certificates are issued and renewed for you.
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="docs/assets/readme/gallery-app-request-capture-light.webp" alt="Levelrail dashboard: See every request" width="100%"></picture></a><br />
      <strong>See every request</strong><br />Inspect status, path and timing as it happens.
    </td>
    <td width="50%" align="center" valign="top">
      <a href="docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Levelrail dashboard: Query your database" width="100%"></picture></a><br />
      <strong>Query your database</strong><br />SQL with saved queries, right in the browser.
    </td>
  </tr>
</table>

<h2 align="center">What is Levelrail?</h2>

<p align="center"><strong>Levelrail is your own self-hosting platform for apps, databases, AI tools and domains.</strong><br />
Install it on your server, <code>git push</code> or pick a one-click app, and it is live with HTTPS. One open source Go binary (Apache 2.0), driven from the dashboard, CLI, API, Terraform or MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme-stats-dark.svg"><img src="docs/assets/readme-stats-light.svg" alt="660+ one-click apps, 13 database engines, 259 MCP tools, 223 MB RAM at idle, 1.2 s wake from sleep, $0 per seat" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="docs/deploying-apps.md"><strong>Deploy from git</strong></a><br />
      Push to GitHub, GitLab, Bitbucket or Gitea. Previews and one-step rollback.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="docs/managing-databases.md"><strong>Databases</strong></a><br />
      Postgres, MySQL, Redis, MongoDB and more, with backups and restore drills.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="docs/mcp.md"><strong>AI</strong></a><br />
      One-click Ollama and n8n. Claude Code, Cursor and others deploy over MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="docs/domains-and-ingress.md"><strong>Domains and HTTPS</strong></a><br />
      Wildcard certificates and DNS at Cloudflare, Route 53 or Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="docs/node-provisioning.md"><strong>Any server, any cloud</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, your own box or Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="docs/observability.md"><strong>Monitor and secure</strong></a><br />
      Metrics, logs and alerts. Passkeys, OIDC, IAM and an audit log.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>Moving from another platform?</strong><br /><a href="docs/migrate-from-coolify.md">Coolify</a> · <a href="docs/migrate-from-vercel.md">Vercel</a> · <a href="docs/migrate-from-heroku.md">Heroku</a> · <a href="docs/migrate-from-netlify.md">Netlify</a> · <a href="docs/migrate-from-railway.md">Railway</a> · <a href="docs/migrate-from-render.md">Render</a> · <a href="docs/migrate-from-dokploy.md">Dokploy</a> · <a href="docs/migrate-from-caprover.md">CapRover</a> · <a href="docs/migrate-from-dokku.md">Dokku</a> · <a href="docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#install">Install in one command</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Try the live demo</a></p>

<details>
<summary><strong>Levelrail in brief: copy and paste it, or hand it to your AI</strong></summary>

```text
Levelrail: open source, self-hosted PaaS (Apache 2.0) by GLINR Studios.

In one line
Your own cloud on your own servers: git push, and your app is live with HTTPS.

The problem it solves
To put an app online yourself, you usually set up separate tools for builds,
web addresses, HTTPS, databases, backups and monitoring, then keep each one
updated. Levelrail does all of it in one install, with no charge per user
or per app.

What you get
* Deploys from GitHub, GitLab, Bitbucket or Gitea, with previews and rollback
* 660+ one-click apps and 13 database engines with backups and restore drills
* Database branches with data masking, a schema map and a SQL editor
* Domains, wildcard certificates and DNS (Cloudflare, Route 53, Google Cloud)
* Metrics, logs, traces, alerts and a request inspector
* Passkeys, OIDC, IAM and a hash-chained audit log
* 259 MCP tools, so coding agents can deploy and operate it
* Dashboard, CLI, API, Terraform and OpenTofu

Numbers
* One Go binary, 223 MB RAM at idle (measured 2026-11-18)
* Apps wake from sleep in 1.2 s
* No per-seat price

Where it runs
Linux amd64 or arm64 with Docker or Podman: one VPS, many servers,
AWS, Azure, Google Cloud, Hetzner, DigitalOcean or Kubernetes.

Who it is for
Developers, startups, agencies, platform teams and homelabs.

An alternative to
Vercel, Heroku, Netlify, Railway, Render, Coolify, Dokploy, Dokku, CapRover.

Links
Site     https://levelrail.com
Docs     https://docs.levelrail.com
Demo     https://demo.levelrail.com
Code     https://github.com/glincker/levelrail
For AI   https://docs.levelrail.com/llms.txt
```

</details>

<h2 align="center">Wait, it does that too?</h2>

<table>
  <tr>
    <td width="60%"><a href="docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/database-branches.png"><img src="docs/assets/screenshots/database-branches-light.png" alt="Postgres database branches with data masking rules" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>A database copy for every pull request</h3>
      <p>Branch your Postgres, mask emails and names, test on real shaped data, then throw it away.</p>
      <a href="docs/managing-databases.md">See database branches</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Push, watch it go live, roll back in a click</h3>
      <p>Every step is timed, secrets are scanned, and the last good image stays pinned for rollback.</p>
      <a href="docs/deploy-safety.md">See safe deploys</a>
    </td>
    <td width="60%"><a href="docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/deploy-live-log.png"><img src="docs/assets/screenshots/deploy-live-log-light.png" alt="Deploy log showing an app live in 39 seconds with a rollback button" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="60%"><a href="docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/database-schema-map.png"><img src="docs/assets/screenshots/database-schema-map-light.png" alt="Visual map of database tables and their relations" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Your database, mapped and queryable</h3>
      <p>A schema map and SQL editor in the same dashboard, with no extra tool to install.</p>
      <a href="docs/managing-databases.md">See the database tools</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#install">Put it on your server</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Click around the live demo first</a></p>

## Install

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Server (Linux amd64 or arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Run it as a user that can use `sudo`. It is saved to disk first so you can read it, uses Docker or Podman if present (and installs Docker only when neither is), and prints a setup link for the admin account. Re-running is safe, and `sudo sh install.sh check` previews it without changing anything.

<details>
<summary><b>CLI, Terraform, OpenTofu, Docker, packages and desktop</b></summary>

### CLI (your laptop or CI)

| | Channel | Command | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [formula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [package](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Script | `sh install-cli.sh` (copy below) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (copy below) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

### Infrastructure as code

| | Tool | Source | Registry |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [Terraform registry](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [OpenTofu registry](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Images, packages and desktop

| | Channel | What you get | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Server and agent images ([run command](docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | Node agent `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | Node agent `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | CLI PKGBUILD | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | CLI flake | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Desktop | App for Apple silicon Macs | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Copy-paste commands for images, packages and desktop</summary>

```bash
# Docker images
docker pull ghcr.io/glincker/levelrail:latest

# Debian and Ubuntu (node agent)
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb && sudo dpkg -i levelrail-agent-linux-amd64.deb

# Fedora and RHEL (node agent)
sudo rpm -i https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm

# Arch Linux (CLI)
curl -fsSL -o PKGBUILD https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD && makepkg -si

# Nix (CLI)
mkdir levelrail-cli && cd levelrail-cli && curl -fsSL -o flake.nix https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix && nix --extra-experimental-features 'nix-command flakes' profile install path:.

# macOS desktop app
curl -fsSLO https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg && open Levelrail_0.1.0_arm64.dmg

# Node agent on macOS
brew install glincker/tap/levelrail-agent
```

</details>

</details>

Every binary, script and `checksums.txt` is on the [latest release](https://github.com/glincker/levelrail/releases/latest). To check a download first, see below.

<details>
<summary>Advanced: verify the installer against checksums.txt first</summary>

Download, verify and run as three separate steps, with no pipe to a shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

On macOS use `shasum -a 256 -c -` instead of `sha256sum -c -`. `checksums.txt` is signed with cosign keyless (`checksums.txt.sigstore.json` sits next to it). See [Installing](docs/installing.md#verifying-release-binaries) for how to check the signature.

</details>

<h2 align="center">Quickstart</h2>

You need a Linux server (amd64 or arm64) with systemd and root. Levelrail runs apps in containers: the installer uses the Docker or Podman already on the host and installs Docker only if neither is found. Open ports 80 and 443. Install first with one of the options in [Install](#install).

1. Open the setup link the installer prints and choose a password. That creates the admin account.
2. In the dashboard, copy the login line from the **Connect your CLI** card and run it (it looks like `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Deploy your first app:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

If something fails, run `levelrail-cli doctor` and see [Installing](docs/installing.md#troubleshooting). Next: [First 15 minutes](docs/first-15-minutes.md). CLI only: `brew install levelrail` or `npx levelrail-cli --help`.

Want a look first? [Try the live demo](https://demo.levelrail.com), a hosted read-only demo of the dashboard with fictional data ([how it runs](docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

<h2 align="center">Let a coding agent ship for you</h2>

<p align="center">Works with any MCP client. Pick yours:</p>

<table align="center">
  <tr>
    <td align="center" width="11%"><a href="docs/coding-agents.md#claude-code"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude Code" width="28" height="28"><br /><sub>Claude Code</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#cursor"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/light.svg" alt="Cursor" width="28" height="28"></picture><br /><sub>Cursor</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#codex"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/light.svg" alt="Codex" width="28" height="28"></picture><br /><sub>Codex</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#gemini-cli"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-gemini/default.svg" alt="Gemini CLI" width="28" height="28"><br /><sub>Gemini CLI</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#github-copilot"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/light.svg" alt="GitHub Copilot" width="28" height="28"></picture><br /><sub>GitHub Copilot</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#windsurf"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/light.svg" alt="Windsurf" width="28" height="28"></picture><br /><sub>Windsurf</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#cline"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cline/default.svg" alt="Cline" width="28" height="28"><br /><sub>Cline</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#zed"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/light.svg" alt="Zed" width="28" height="28"></picture><br /><sub>Zed</sub></a></td>
    <td align="center" width="11%"><a href="docs/coding-agents.md#grok"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/light.svg" alt="Grok" width="28" height="28"></picture><br /><sub>Grok</sub></a></td>
  </tr>
</table>

259 [MCP tools](docs/mcp.md), scoped to the token's abilities, confirm-gated for writes and audited. Add the skill with `npx skills add https://github.com/glincker/levelrail --skill levelrail`, then ask your agent to deploy your repo. To install with an agent, paste this into Claude Code, Cursor or any agent that can run shell commands on your server:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Why Levelrail?

**One install instead of many tools.** To put an app online yourself, you usually set up separate tools for building it, getting a web address and HTTPS, running the database, taking backups and watching for problems, then keep every one updated. Levelrail does all of that for you. Push your code and it is live, on your own server, with no charge per user or per app.

<details>
<summary><b>Everything built in: git deploys, databases, AI, domains, access control, clouds and more</b></summary>

| Built in | What it means for you | Works with |
| --- | --- | --- |
| **[Git push deploys](docs/deploying-apps.md)** | Dockerfile, Compose or Railpack builds, health-checked releases, rollback, canaries and a preview URL per pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Databases and backups](docs/managing-databases.md)** | 13 engines, scheduled backups, restore drills and a database branch per pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ one-click apps](docs/template-catalog.md)** | Self-host AI, analytics, CMS, monitoring and developer tools without writing Compose files | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[AI ready](docs/cli-reference.md)** | 259 MCP tools, so coding agents deploy and debug under your permission rules | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkeys and access control](docs/identity-and-access.md)** | Passkeys, TOTP, OAuth and OIDC, teams, IAM policies, deploy approvals and a hash-chained audit log | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Domains and edge](docs/domains-and-ingress.md)** | Automatic certificates including wildcards, firewall, bot lists, redirects and per-domain headers | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[No open ports](docs/cloudflare-tunnel.md)** | Publish through Cloudflare Tunnel by pasting a token | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Any cloud, many servers](docs/node-provisioning.md)** | Create nodes at 6 clouds or join any Linux host. Agents dial out over mTLS, even from behind NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Observability](docs/observability.md)** | Metrics, log search, uptime monitors, alerts, OTLP ingest and a status page without a separate stack | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Sleep when idle](docs/sleep-when-idle.md)** | Idle apps use no memory or CPU and wake on the next request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Light control plane](docs/performance.md)** | One Go binary with SQLite, idling at 223 MB, so your memory goes to your apps | CLI, HTTP API, Terraform, OpenTofu |
| **[Easy to move in](docs/migrate-to-levelrail.md)** | Importers and guides for the platform you use today, [compared side by side](docs/comparison.md) | Coolify, Heroku, Vercel and more |
| **One edition** | Apache 2.0, no paid tier and no per-seat price | |

</details>

Maturity of each area is in [Feature status](docs/feature-status.md).

<details>
<summary>All deploy features</summary>

- Git push or webhook deploys from GitHub, GitLab, Bitbucket, Gitea and Forgejo. See [Git integrations](docs/git-integrations.md) and [Git push deploy](docs/git-push-deploy.md).
- Dockerfile, Compose and Railpack builds with a build queue. See [Build Center](docs/build-center.md).
- Readiness-gated rollouts and one-step rollback. See [Zero-downtime deploys](docs/zero-downtime-deploys.md) and [Rollback](docs/rollback.md).
- Canaries and split tests. See [Canary deploys](docs/canary-deploys.md) and [Split testing](docs/split-testing.md).
- Preview environments per pull request on GitHub, GitLab and Bitbucket. See [Deploy previews](docs/deploy-previews.md).
- Deploy approvals and deploy freezes. See [Deploy safety](docs/deploy-safety.md).
- Functions in Node, Python or Go. See [Functions](docs/functions.md).
</details>
<details>
<summary>All template details</summary>

- 660+ catalog entries in 22 categories.
- 346 entries have a recorded real-engine pass.
- 228 entries are marked preview: installable, with no recorded pass yet.
</details>
<details>
<summary>All edge features</summary>

- Embedded ingress with automatic TLS through HTTP-01 and DNS-01 wildcards.
- Per-domain headers, forwarders, geo rules, caching and redirects. See [Domain traffic controls](docs/domain-traffic-controls.md).
- Firewall rules, IP lists, browser challenge, bot lists and attack mode. See [Firewall](docs/firewall.md).
- Per-app rate limits and deny lists. See [Abuse defense](docs/abuse-defense.md).
- Round-robin balancing across replicas. See [Load balancing](docs/load-balancing.md).
- Private networks and a WireGuard mesh. See [Multi-node](docs/multi-node.md).
</details>
<details>
<summary>All node and cloud features</summary>

- Provision nodes at Hetzner, DigitalOcean, AWS, Azure, GCP or Oracle Cloud.
- Join any Linux host with a single-use token over mTLS. See [Add a node anywhere](docs/add-node-anywhere.md).
- DNS at Cloudflare and Route53, image registries on ECR, Artifact Registry and ACR. See [Cloud integrations](docs/cloud-integrations.md) for per-cloud status.
- Works with the clusters and cloud accounts you already have: connect existing Kubernetes clusters and deploy to them, off by default. See [Kubernetes clusters](docs/kubernetes-clusters.md).
</details>
<details>
<summary>All data and backup features</summary>

- 13 database engines in code. 9 are live-verified. 4 (Meilisearch, Qdrant, Typesense, Memcached) are built but not yet live-verified.
- Backups to S3-compatible, R2 or local targets. See [Backups and storage](docs/backups-and-storage.md).
- Restore drills that prove a backup works. See [Prove your backups work](docs/prove-your-backups-work.md).
- Point-in-time recovery for Postgres.
</details>
<details>
<summary>All observability features</summary>

- Built-in metrics, log search and log archive. See [Log explorer](docs/log-explorer.md) and [Log archive](docs/log-archive.md).
- OTLP ingest. See [OTLP ingest](docs/otlp-ingest.md).
- Public status page. See [Status page](docs/status-page.md).
- Deploy traces and traffic export. See [Deploy trace](docs/deploy-trace.md) and [Traffic export](docs/traffic-export.md).
- Alerts to 18 notification channel kinds. See [Alerts](docs/alerts.md).
- HTTP, TCP, heartbeat and TLS uptime monitors. See [Monitors](docs/monitors.md).
</details>
<details>
<summary>All security and access features</summary>

- Passwords, passkeys and TOTP.
- OAuth sign-in with 20 providers plus generic OIDC. See [OIDC](docs/sso-oidc.md).
- SAML and SCIM. See [SAML and SCIM](docs/sso-saml.md).
- IAM policies and teams. See [Teams and roles](docs/teams-and-roles.md).
- Hash-chained audit log. See [Audit log](docs/audit-log.md).
- Encrypted secrets. See [Environment and secrets](docs/environment-and-secrets.md).
- Signed releases. See [Verify a release](docs/verify-a-release.md).
</details>
<details>
<summary>All automation features</summary>

- `levelrail-cli` and an HTTP API. See [API reference](docs/api-reference.md).
- Terraform and OpenTofu provider. See [Terraform provider](docs/terraform-provider.md), the [Terraform registry](https://registry.terraform.io/providers/glincker/levelrail/latest) and the [OpenTofu registry](https://search.opentofu.org/provider/glincker/levelrail/latest).
- YAML platform as code. See [Platform as code](docs/platform-as-code.md).
- CI pipelines. See [Pipelines](docs/pipelines.md).
- 11 per-app integrations: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag and New Relic. See [Alerts](docs/alerts.md).
- Signed plugins for notification channels. See [Plugins](docs/plugins.md).
- 259 MCP tools for coding agents. See [MCP](docs/mcp.md) and [Tool surface](docs/mcp-tool-surface.md).
- A mail server template with mailboxes and DNS records. See [Mail template](docs/mail-template.md).
</details>

All features, with maturity labels: [docs/features.md](docs/features.md).

Built for developers, startups, agencies, platform teams and homelabs: from one VPS to many servers across clouds and data centers, with the same binary, CLI and API.

<details>
<summary><b>Where you can use it: dashboard, CLI, API, Terraform, MCP, mobile and Mac</b></summary>

| Surface | Start | Docs |
| --- | --- | --- |
| Web dashboard | Open the setup link the installer prints | [First 15 minutes](docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` or `npm install --global levelrail-cli` | [Installing](docs/installing.md) |
| HTTP API | Bearer token, `/api/v1` | [API reference](docs/api-reference.md) |
| Terraform and OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Terraform provider](docs/terraform-provider.md) |
| MCP and coding agents | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 tools | [MCP](docs/mcp.md) |
| Mobile API | Enable in Settings, Beta features | [Mobile API](docs/mobile-api.md) |
| Desktop runtime on Mac | Private Linux VM on your Mac | [Desktop runtime](docs/desktop-runtime.md) |

</details>

<h2 align="center">Production ready, with receipts</h2>

Each claim links to the page that backs it.

| Claim | Evidence |
| --- | --- |
| Releases are health checked, rolled back automatically and pinned by image | [Deploy safety](docs/deploy-safety.md), [Resilience](docs/resilience.md) |
| Backups are verified, with restore drills into a scratch resource | [Prove your backups work](docs/prove-your-backups-work.md), [Backups and storage](docs/backups-and-storage.md) |
| Every change lands in a hash-chained audit log you can verify and export | [Audit log](docs/audit-log.md) |
| Node agents dial out over mTLS, so managed nodes need no inbound ports | [Architecture](docs/architecture.md), [Multi-node](docs/multi-node.md) |
| Coding agents get ability-scoped tools and confirm-gated writes | [MCP](docs/mcp.md), [Tool surface](docs/mcp-tool-surface.md) |
| Memory and wake times are measured, not promised | [Performance](docs/performance.md), [Benchmarks](docs/benchmarks.md) |
| Every feature states its maturity | [Feature status](docs/feature-status.md) |
| Tested against real containers, with signed releases | [CI](.github/workflows/ci.yml), [`test/e2e`](test/e2e), [Verify a release](docs/installing.md#verifying-release-binaries) |

Moving from another platform: [Migrate to Levelrail](docs/migrate-to-levelrail.md). Architecture notes: [Comparison](docs/comparison.md).

**Get started:** [install on a Linux server in one line](#install), [try the live demo](https://demo.levelrail.com) first, or follow [First 15 minutes](docs/first-15-minutes.md). Coming from Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel or Cloud Run? The [side by side pages](docs/comparison.md) cover each: [Coolify](docs/coolify-alternative.md), [Dokku](docs/dokku-alternative.md), [Dokploy](docs/dokploy-alternative.md), [CapRover](docs/caprover-alternative.md), [Kamal](docs/kamal-alternative.md), [Heroku](docs/heroku-alternative.md), [Railway](docs/railway-alternative.md), [Netlify](docs/netlify-alternative.md), [Vercel](docs/vercel-alternative.md), [Cloud Run](docs/cloud-run-alternative.md).

v1.x, stable and production ready. Levelrail works with the Kubernetes clusters and cloud accounts you already have. See [Feature status](docs/feature-status.md) for the evidence behind each feature.

<p align="center"><sub>Levelrail is an actively maintained product of <a href="https://glinr.com">GLINR Studios</a>, with frequent releases. See the <a href="https://github.com/glincker/levelrail/releases">releases</a> and the <a href="CHANGELOG.md">changelog</a>.</sub></p>

<h2 align="center">Questions people ask</h2>

### Is it an alternative to Coolify, Dokku or Dokploy?

They solve the same problem: deploying apps to your own servers. Levelrail is one Go binary whose control plane idles at 223 MB (1 vCPU Ampere A1 VM, measured 2026-11-18), and it comes with databases (backups and branches), preview environments, a multi-node agent and an MCP server. Side by side: [Coolify](docs/coolify-alternative.md), [Dokku](docs/dokku-alternative.md), [Dokploy](docs/dokploy-alternative.md).

### Can it replace Heroku, Vercel, Netlify or Railway?

For git push deploys, previews, HTTPS, rollbacks and databases on your own servers, yes. See the [Heroku](docs/heroku-alternative.md), [Vercel](docs/vercel-alternative.md), [Netlify](docs/netlify-alternative.md) and [Railway](docs/railway-alternative.md) pages, and [Migrate to Levelrail](docs/migrate-to-levelrail.md).

### What does it run on?

Linux (amd64 or arm64, systemd), using Docker or Podman for containers. It runs on anything from a single VPS to many servers across clouds and data centers.

### Can idle apps free up memory?

Yes. Turn on [Sleep when idle](docs/sleep-when-idle.md) for an app and it stops after a quiet period, then wakes on the next request.

### Can I use it without opening a port?

Yes. Paste a token into the built-in [Cloudflare Tunnel](docs/cloudflare-tunnel.md) and visitors reach you through your Cloudflare account.

### Does it work with Kubernetes and the cloud?

It can use existing Kubernetes clusters as deploy targets and create nodes on cloud accounts you already have. [Feature status](docs/feature-status.md) shows where each feature stands.

<h2 align="center">Community</h2>

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Security policy](.github/SECURITY.md)

If Levelrail saves you a weekend, a [star](https://github.com/glincker/levelrail) helps other self-hosters find it.

<h2 align="center">Star history</h2>

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Star history chart for glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

<h2 align="center">Contributors</h2>

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Levelrail contributors" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

<h2 align="center">License</h2>

Apache 2.0, see [LICENSE](LICENSE). Levelrail is built and maintained by [GLINR Studios](https://glinr.com) (Gagan Singh, aka GDS K S), who also make [theSVG](https://thesvg.org). Contributions are welcome, see [CONTRIBUTING](.github/CONTRIBUTING.md). The Levelrail name and logos are trademarks of GLINR Studios, and anything built on the code must keep the [NOTICE](NOTICE) and credit Levelrail, see [TRADEMARK.md](TRADEMARK.md).

