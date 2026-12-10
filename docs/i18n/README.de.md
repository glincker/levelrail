<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:de -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail von GLINR Studios" height="72"></picture></a></p>
<h3>Levelrail: selbst gehostete Open-Source-PaaS, eine Alternative zu Vercel und Coolify</h3>

> This translation was generated with AI and may contain mistakes. Corrections are welcome: see [docs/i18n/README.md](README.md).

<p><strong>Deine eigene Cloud auf deinen eigenen Servern: Apps, Datenbanken und KI-Tools mit einem Git push ausliefern.</strong><br>
Open-Source-PaaS mit Deployments per Git push, kostenlosem HTTPS, verwalteten Datenbanken, Preview-Umgebungen, sofortigen Rollbacks und 660+ Ein-Klick-Apps, aus einem schlanken Go-Binary, das im Leerlauf 223 MB RAM braucht.</p>
<p><code>brew install levelrail</code> &middot; <a href="#installation"><b>Installieren</b></a> &middot; <a href="https://demo.levelrail.com"><b>Live-Demo ausprobieren</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="GitHub-Sterne"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Downloads insgesamt"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Docker-Hub-Pulls"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="Lizenz: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Neuestes Release"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Homebrew-Formula"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="CI-Status"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="DeepWiki fragen"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Live-Demo"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail auf Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Levelrail-MCP-Server auf Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Website</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Doku</a> &middot;
  <a href="#installation">Installation</a> &middot;
  <a href="#schnellstart">Schnellstart</a> &middot;
  <a href="#warum-levelrail">Warum Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">Roadmap</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discussions</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; <a href="README.es.md">Español</a> &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; Deutsch &middot; <a href="README.fr.md">Français</a> &middot; <a href="README.ja.md">日本語</a> &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: eine schlanke, selbst gehostete Deployment-Plattform. Probiere die Live-Demo aus." width="640"></picture></a>
</div>

## Ein kurzer Blick auf das Dashboard

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Levelrail-Dashboard-Tour: Dashboard, Live-Deploy-Logs, Datenbanken, Branches, SQL-Konsole und Schema-Karte" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Levelrail-Dashboard: Alle deine Apps auf einem Bildschirm" width="100%"></picture></a><br />
      <strong>Alle deine Apps auf einem Bildschirm</strong><br />Zustand, TLS, Traffic und Fehler auf einen Blick.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Levelrail-Dashboard: Von überall deployen" width="100%"></picture></a><br />
      <strong>Von überall deployen</strong><br />Ein Repo, eine Vorlage, ein Image oder ein Ordner.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Levelrail-Dashboard: Live-Metriken, direkt eingebaut" width="100%"></picture></a><br />
      <strong>Live-Metriken, direkt eingebaut</strong><br />CPU, Speicher, Netzwerk und Festplatte, mit markierten Deployments.
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Levelrail-Dashboard: Domains mit HTTPS" width="100%"></picture></a><br />
      <strong>Domains mit HTTPS</strong><br />Zertifikate werden für dich ausgestellt und erneuert.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Levelrail-Dashboard: Jeden Request sehen" width="100%"></picture></a><br />
      <strong>Jeden Request sehen</strong><br />Status, Pfad und Timing prüfen, während es passiert.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Levelrail-Dashboard: Deine Datenbank abfragen" width="100%"></picture></a><br />
      <strong>Deine Datenbank abfragen</strong><br />SQL mit gespeicherten Abfragen, direkt im Browser.
    </td>
  </tr>
</table>

## Was ist Levelrail?

<p align="center"><strong>Levelrail ist deine eigene Self-Hosting-Plattform für Apps, Datenbanken, KI-Tools und Domains.</strong><br />
Installiere es auf deinem Server, mach einen <code>git push</code> oder wähle eine Ein-Klick-App, und sie ist mit HTTPS live. Ein Open-Source-Go-Binary (Apache 2.0), gesteuert über Dashboard, CLI, API, Terraform oder MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-de-dark.svg"><img src="../../docs/assets/readme-stats-de-light.svg" alt="660+ Ein-Klick-Apps, 13 Datenbank-Engines, 259 MCP-Tools, 223 MB RAM im Leerlauf, 1,2 s Aufwachen aus dem Schlaf, 0 $ pro Nutzer" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>Aus Git deployen</strong></a><br />
      Push zu GitHub, GitLab, Bitbucket oder Gitea. Vorschauen und Rollback in einem Schritt.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>Datenbanken</strong></a><br />
      Postgres, MySQL, Redis, MongoDB und mehr, mit Backups und Restore-Übungen.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>KI</strong></a><br />
      Ollama und n8n mit einem Klick. Claude Code, Cursor und andere deployen über MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>Domains und HTTPS</strong></a><br />
      Wildcard-Zertifikate und DNS bei Cloudflare, Route 53 oder Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>Jeder Server, jede Cloud</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, deine eigene Maschine oder Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>Überwachen und absichern</strong></a><br />
      Metriken, Logs und Alarme. Passkeys, OIDC, IAM und ein Audit-Log.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>Du wechselst von einer anderen Plattform?</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#installation">Mit einem Befehl installieren</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Live-Demo ausprobieren</a></p>

<details>
<summary><strong>Levelrail in Kürze: kopieren und einfügen, oder deiner KI geben</strong></summary>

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

## Moment, das kann es auch?

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="Postgres-Datenbank-Branches mit Regeln zur Datenmaskierung" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Eine Datenbankkopie für jeden Pull Request</h3>
      <p>Erstelle einen Branch deiner Postgres-Datenbank, maskiere E-Mail-Adressen und Namen, teste mit Daten in echter Form und wirf ihn danach weg.</p>
      <a href="../../docs/managing-databases.md">Datenbank-Branches ansehen</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Pushen, live gehen sehen, mit einem Klick zurückrollen</h3>
      <p>Jeder Schritt wird gemessen, Secrets werden gescannt, und das letzte gute Image bleibt für den Rollback fixiert.</p>
      <a href="../../docs/deploy-safety.md">Sichere Deployments ansehen</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="Deploy-Log einer App, die in 39 Sekunden live ist, mit Rollback-Button" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="Visuelle Karte der Datenbanktabellen und ihrer Beziehungen" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Deine Datenbank, kartiert und abfragbar</h3>
      <p>Eine Schema-Karte und ein SQL-Editor im selben Dashboard, ohne ein zusätzliches Tool zu installieren.</p>
      <a href="../../docs/managing-databases.md">Die Datenbank-Tools ansehen</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#installation">Bring es auf deinen Server</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Klick dich zuerst durch die Live-Demo</a></p>

## Installation

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Server (Linux amd64 oder arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Führe den Befehl als Benutzer aus, der `sudo` verwenden darf. Das Skript wird zuerst auf der Festplatte gespeichert, damit du es lesen kannst, nutzt Docker oder Podman, falls vorhanden (und installiert Docker nur, wenn keines von beiden da ist), und gibt einen Setup-Link für das Admin-Konto aus. Erneutes Ausführen ist sicher, und `sudo sh install.sh check` zeigt eine Vorschau, ohne etwas zu ändern.

### CLI (dein Laptop oder CI)

| | Kanal | Befehl | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [Formula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [Paket](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [Bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Skript | `sh install-cli.sh` (unten kopieren) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (unten kopieren) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform, OpenTofu, Docker, Pakete und Desktop</strong></summary>

### Infrastructure as Code

| | Tool | Quelle | Registry |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [Terraform-Registry](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [OpenTofu-Registry](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Images, Pakete und Desktop

| | Kanal | Was du bekommst | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Server- und Agent-Images ([Run-Befehl](../../docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | Node-Agent als `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | Node-Agent als `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | PKGBUILD für die CLI | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | Flake für die CLI | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Desktop | App für Macs mit Apple Silicon | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Befehle zum Kopieren für Images, Pakete und Desktop</summary>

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

Jedes Binary, jedes Skript und `checksums.txt` liegen im [neuesten Release](https://github.com/glincker/levelrail/releases/latest). Wie du einen Download vorher prüfst, steht unten.

<details>
<summary>Fortgeschritten: den Installer zuerst gegen checksums.txt prüfen</summary>

Herunterladen, prüfen und ausführen in drei getrennten Schritten, ohne Pipe in eine Shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

Unter macOS verwendest du `shasum -a 256 -c -` statt `sha256sum -c -`. `checksums.txt` ist mit cosign keyless signiert (`checksums.txt.sigstore.json` liegt daneben). Wie du die Signatur prüfst, steht unter [Installation](../../docs/installing.md#verifying-release-binaries).

</details>

## Schnellstart

Voraussetzung ist ein Linux-Server (amd64 oder arm64) mit systemd und Root-Zugriff. Levelrail betreibt Apps in Containern: Der Installer nutzt das Docker oder Podman, das schon auf dem Host ist, und installiert Docker nur, wenn keines von beiden gefunden wird. Die Ports 80 und 443 öffnen. Installiere zuerst mit einer der Optionen unter [Installation](#installation).

1. Den vom Installer ausgegebenen Setup-Link öffnen und ein Passwort wählen. Damit wird das Admin-Konto angelegt.
2. Im Dashboard die Login-Zeile aus der Karte **Connect your CLI** kopieren und ausführen (sie sieht aus wie `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Die erste App deployen:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

Wenn etwas fehlschlägt, `levelrail-cli doctor` ausführen und [Installation](../../docs/installing.md#troubleshooting) ansehen. Weiter geht es mit [Die ersten 15 Minuten](../../docs/first-15-minutes.md). Nur die CLI: `brew install levelrail` oder `npx levelrail-cli --help`.

Erst mal reinschauen? [Die Live-Demo ausprobieren](https://demo.levelrail.com), eine gehostete Nur-Lese-Demo des Dashboards mit fiktiven Daten ([so läuft sie](../../docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## Lass einen Coding-Agent für dich ausliefern

Funktioniert mit jedem MCP-Client. Wähle deinen:

<table>
  <tr>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#claude-code"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude Code" width="28" height="28"><br /><sub>Claude Code</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#cursor"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/light.svg" alt="Cursor" width="28" height="28"></picture><br /><sub>Cursor</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#codex"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/light.svg" alt="Codex" width="28" height="28"></picture><br /><sub>Codex</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#gemini-cli"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-gemini/default.svg" alt="Gemini CLI" width="28" height="28"><br /><sub>Gemini CLI</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#github-copilot"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/light.svg" alt="GitHub Copilot" width="28" height="28"></picture><br /><sub>GitHub Copilot</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#windsurf"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/light.svg" alt="Windsurf" width="28" height="28"></picture><br /><sub>Windsurf</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#cline"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cline/default.svg" alt="Cline" width="28" height="28"><br /><sub>Cline</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#zed"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/light.svg" alt="Zed" width="28" height="28"></picture><br /><sub>Zed</sub></a></td>
    <td align="center" width="11%"><a href="../../docs/coding-agents.md#grok"><picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/light.svg" alt="Grok" width="28" height="28"></picture><br /><sub>Grok</sub></a></td>
  </tr>
</table>

259 [MCP-Tools](../../docs/mcp.md), auf die Fähigkeiten des Tokens begrenzt, bei Schreibzugriffen mit Bestätigung und auditiert. Den Skill mit `npx skills add https://github.com/glincker/levelrail --skill levelrail` hinzufügen und den Agent dann bitten, das eigene Repo zu deployen. Um mit einem Agent zu installieren, den folgenden Text in Claude Code, Cursor oder einen beliebigen Agent einfügen, der Shell-Befehle auf deinem Server ausführen kann:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Warum Levelrail?

**Eine Installation statt vieler Tools.** Um eine App selbst online zu bringen, richtet man meist separate Tools für den Build, für Webadresse und HTTPS, für den Datenbankbetrieb, für Backups und für die Fehlerüberwachung ein und hält dann jedes davon aktuell. Levelrail erledigt all das für dich. Pushe deinen Code, und er ist live, auf deinem eigenen Server, ohne Gebühr pro Nutzer oder pro App.

<details>
<summary><b>Alles eingebaut: Git-Deployments, Datenbanken, KI, Domains, Zugriffskontrolle, Clouds und mehr</b></summary>

| Eingebaut | Was das für dich bedeutet | Funktioniert mit |
| --- | --- | --- |
| **[Deployments per Git push](../../docs/deploying-apps.md)** | Builds mit Dockerfile, Compose oder Railpack, Releases mit Health-Check, Rollback, Canaries und eine Vorschau-URL pro Pull Request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Datenbanken und Backups](../../docs/managing-databases.md)** | 13 Engines, geplante Backups, Restore-Übungen und ein Datenbank-Branch pro Pull Request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ Ein-Klick-Apps](../../docs/template-catalog.md)** | KI, Analytics, CMS, Monitoring und Entwickler-Tools selbst hosten, ohne Compose-Dateien zu schreiben | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[Bereit für KI](../../docs/cli-reference.md)** | 259 MCP-Tools, damit Coding-Agents unter deinen Berechtigungsregeln deployen und debuggen | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkeys und Zugriffskontrolle](../../docs/identity-and-access.md)** | Passkeys, TOTP, OAuth und OIDC, Teams, IAM-Richtlinien, Deploy-Freigaben und ein hash-verkettetes Audit-Log | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Domains und Edge](../../docs/domains-and-ingress.md)** | Automatische Zertifikate einschließlich Wildcards, Firewall, Bot-Listen, Weiterleitungen und Header pro Domain | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Keine offenen Ports](../../docs/cloudflare-tunnel.md)** | Über Cloudflare Tunnel veröffentlichen, indem du ein Token einfügst | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Jede Cloud, viele Server](../../docs/node-provisioning.md)** | Knoten bei 6 Clouds anlegen oder jeden Linux-Host einbinden. Agents verbinden sich ausgehend über mTLS, auch hinter NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Observability](../../docs/observability.md)** | Metriken, Log-Suche, Uptime-Monitore, Alarme, OTLP-Ingest und eine Statusseite ohne separaten Stack | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Schlafen im Leerlauf](../../docs/sleep-when-idle.md)** | Untätige Apps verbrauchen weder Speicher noch CPU und wachen beim nächsten Request auf | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Schlanke Control Plane](../../docs/performance.md)** | Ein Go-Binary mit SQLite, das im Leerlauf 223 MB braucht, damit dein Speicher deinen Apps bleibt | CLI, HTTP-API, Terraform, OpenTofu |
| **[Einfacher Umstieg](../../docs/migrate-to-levelrail.md)** | Importer und Anleitungen für die Plattform, die du heute nutzt, [im direkten Vergleich](../../docs/comparison.md) | Coolify, Heroku, Vercel und mehr |
| **Nur eine Edition** | Apache 2.0, kein kostenpflichtiger Tarif und kein Preis pro Nutzer | |

</details>

Den Reifegrad jedes Bereichs findest du im [Feature-Status](../../docs/feature-status.md).

<details>
<summary>Alle Deployment-Funktionen</summary>

- Deployments per Git push oder Webhook von GitHub, GitLab, Bitbucket, Gitea und Forgejo. Siehe [Git-Integrationen](../../docs/git-integrations.md) und [Git-push-Deployment](../../docs/git-push-deploy.md).
- Builds mit Dockerfile, Compose und Railpack mit Build-Warteschlange. Siehe [Build Center](../../docs/build-center.md).
- Rollouts mit Readiness-Gate und Rollback in einem Schritt. Siehe [Deployments ohne Ausfallzeit](../../docs/zero-downtime-deploys.md) und [Rollback](../../docs/rollback.md).
- Canaries und Split-Tests. Siehe [Canary-Deployments](../../docs/canary-deploys.md) und [Split-Tests](../../docs/split-testing.md).
- Preview-Umgebungen pro Pull Request auf GitHub, GitLab und Bitbucket. Siehe [Deploy-Vorschauen](../../docs/deploy-previews.md).
- Deploy-Freigaben und Deploy-Freezes. Siehe [Deploy-Sicherheit](../../docs/deploy-safety.md).
- Funktionen in Node, Python oder Go. Siehe [Funktionen](../../docs/functions.md).
</details>
<details>
<summary>Alle Details zu Vorlagen</summary>

- 660+ Katalogeinträge in 22 Kategorien.
- 346 Einträge haben einen aufgezeichneten Lauf auf einer echten Engine.
- 228 Einträge sind als Vorschau markiert: installierbar, noch ohne aufgezeichneten Lauf.
</details>
<details>
<summary>Alle Edge-Funktionen</summary>

- Eingebetteter Ingress mit automatischem TLS über HTTP-01 und DNS-01-Wildcards.
- Header, Weiterleitungen, Geo-Regeln, Caching und Redirects pro Domain. Siehe [Traffic-Steuerung pro Domain](../../docs/domain-traffic-controls.md).
- Firewall-Regeln, IP-Listen, Browser-Challenge, Bot-Listen und Angriffsmodus. Siehe [Firewall](../../docs/firewall.md).
- Ratenbegrenzung und Sperrlisten pro App. Siehe [Missbrauchsabwehr](../../docs/abuse-defense.md).
- Round-Robin-Lastverteilung über Replikate. Siehe [Lastverteilung](../../docs/load-balancing.md).
- Private Netzwerke und ein WireGuard-Mesh. Siehe [Multi-Node](../../docs/multi-node.md).
</details>
<details>
<summary>Alle Knoten- und Cloud-Funktionen</summary>

- Knoten bei Hetzner, DigitalOcean, AWS, Azure, GCP oder Oracle Cloud bereitstellen.
- Jeden Linux-Host mit einem Einmal-Token über mTLS einbinden. Siehe [Knoten überall hinzufügen](../../docs/add-node-anywhere.md).
- DNS bei Cloudflare und Route53, Image-Registries auf ECR, Artifact Registry und ACR. Siehe [Cloud-Integrationen](../../docs/cloud-integrations.md) für den Status je Cloud.
- Arbeitet mit den Clustern und Cloud-Konten, die du bereits hast: vorhandene Kubernetes-Cluster verbinden und darauf deployen, standardmäßig aus. Siehe [Kubernetes-Cluster](../../docs/kubernetes-clusters.md).
</details>
<details>
<summary>Alle Daten- und Backup-Funktionen</summary>

- 13 Datenbank-Engines im Code. 9 sind live verifiziert. 4 (Meilisearch, Qdrant, Typesense, Memcached) sind gebaut, aber noch nicht live verifiziert.
- Backups auf S3-kompatible, R2- oder lokale Ziele. Siehe [Backups und Speicher](../../docs/backups-and-storage.md).
- Restore-Übungen, die beweisen, dass ein Backup funktioniert. Siehe [Backups auf Funktion prüfen](../../docs/prove-your-backups-work.md).
- Point-in-Time-Recovery für Postgres.
</details>
<details>
<summary>Alle Observability-Funktionen</summary>

- Eingebaute Metriken, Log-Suche und Log-Archiv. Siehe [Log-Explorer](../../docs/log-explorer.md) und [Log-Archiv](../../docs/log-archive.md).
- OTLP-Ingest. Siehe [OTLP-Ingest](../../docs/otlp-ingest.md).
- Öffentliche Statusseite. Siehe [Statusseite](../../docs/status-page.md).
- Deploy-Traces und Traffic-Export. Siehe [Deploy-Trace](../../docs/deploy-trace.md) und [Traffic-Export](../../docs/traffic-export.md).
- Alarme an 18 Benachrichtigungskanalarten. Siehe [Alarme](../../docs/alerts.md).
- HTTP-, TCP-, Heartbeat- und TLS-Uptime-Monitore. Siehe [Monitore](../../docs/monitors.md).
</details>
<details>
<summary>Alle Sicherheits- und Zugriffsfunktionen</summary>

- Passwörter, Passkeys und TOTP.
- OAuth-Anmeldung mit 20 Anbietern plus generisches OIDC. Siehe [OIDC](../../docs/sso-oidc.md).
- SAML und SCIM. Siehe [SAML und SCIM](../../docs/sso-saml.md).
- IAM-Richtlinien und Teams. Siehe [Teams und Rollen](../../docs/teams-and-roles.md).
- Hash-verketteter Audit-Log. Siehe [Audit-Log](../../docs/audit-log.md).
- Verschlüsselte Secrets. Siehe [Umgebung und Secrets](../../docs/environment-and-secrets.md).
- Signierte Releases. Siehe [Ein Release verifizieren](../../docs/verify-a-release.md).
</details>
<details>
<summary>Alle Automatisierungsfunktionen</summary>

- `levelrail-cli` und eine HTTP-API. Siehe [API-Referenz](../../docs/api-reference.md).
- Terraform- und OpenTofu-Provider. Siehe [Terraform-Provider](../../docs/terraform-provider.md), die [Terraform-Registry](https://registry.terraform.io/providers/glincker/levelrail/latest) und die [OpenTofu-Registry](https://search.opentofu.org/provider/glincker/levelrail/latest).
- YAML-Platform-as-Code. Siehe [Platform as Code](../../docs/platform-as-code.md).
- CI-Pipelines. Siehe [Pipelines](../../docs/pipelines.md).
- 11 Integrationen pro App: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag und New Relic. Siehe [Alarme](../../docs/alerts.md).
- Signierte Plugins für Benachrichtigungskanäle. Siehe [Plugins](../../docs/plugins.md).
- 259 MCP-Tools für Coding-Agents. Siehe [MCP](../../docs/mcp.md) und [Tool-Oberfläche](../../docs/mcp-tool-surface.md).
- Eine Mailserver-Vorlage mit Postfächern und DNS-Einträgen. Siehe [Mail-Vorlage](../../docs/mail-template.md).
</details>

Alle Funktionen mit Reifegrad-Kennzeichnung: [docs/features.md](../../docs/features.md).

Gebaut für Entwickler, Startups, Agenturen, Plattform-Teams und Homelabs: von einem VPS bis zu vielen Servern über Clouds und Rechenzentren hinweg, mit demselben Binary, derselben CLI und derselben API.

<details>
<summary><b>Wo man es nutzen kann: Dashboard, CLI, API, Terraform, MCP, Mobil und Mac</b></summary>

| Oberfläche | Start | Doku |
| --- | --- | --- |
| Web-Dashboard | Den vom Installer ausgegebenen Setup-Link öffnen | [Die ersten 15 Minuten](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` oder `npm install --global levelrail-cli` | [Installation](../../docs/installing.md) |
| HTTP-API | Bearer-Token, `/api/v1` | [API-Referenz](../../docs/api-reference.md) |
| Terraform und OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Terraform-Provider](../../docs/terraform-provider.md) |
| MCP und Coding-Agents | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 Tools | [MCP](../../docs/mcp.md) |
| Mobile-API | In den Einstellungen unter Beta-Funktionen aktivieren | [Mobile-API](../../docs/mobile-api.md) |
| Desktop-Runtime auf dem Mac | Private Linux-VM auf dem Mac | [Desktop-Runtime](../../docs/desktop-runtime.md) |

</details>

## Produktionsreif, mit Belegen

Jede Aussage verlinkt auf die Seite, die sie belegt.

| Aussage | Beleg |
| --- | --- |
| Releases werden per Health-Check geprüft, automatisch zurückgerollt und per Image fixiert | [Deploy-Sicherheit](../../docs/deploy-safety.md), [Resilienz](../../docs/resilience.md) |
| Backups werden verifiziert, mit Restore-Übungen in eine Scratch-Ressource | [Backups auf Funktion prüfen](../../docs/prove-your-backups-work.md), [Backups und Speicher](../../docs/backups-and-storage.md) |
| Jede Änderung landet in einem hash-verketteten Audit-Log, das du verifizieren und exportieren kannst | [Audit-Log](../../docs/audit-log.md) |
| Node-Agents verbinden sich ausgehend über mTLS, sodass verwaltete Knoten keine eingehenden Ports brauchen | [Architektur](../../docs/architecture.md), [Multi-Node](../../docs/multi-node.md) |
| Coding-Agents bekommen auf Fähigkeiten begrenzte Tools und Schreibzugriffe nur nach Bestätigung | [MCP](../../docs/mcp.md), [Tool-Oberfläche](../../docs/mcp-tool-surface.md) |
| Speicherbedarf und Aufwachzeiten sind gemessen, nicht versprochen | [Performance](../../docs/performance.md), [Benchmarks](../../docs/benchmarks.md) |
| Jede Funktion nennt ihren Reifegrad | [Feature-Status](../../docs/feature-status.md) |
| Gegen echte Container getestet, mit signierten Releases | [CI](../../.github/workflows/ci.yml), [`test/e2e`](../../test/e2e), [Ein Release verifizieren](../../docs/installing.md#verifying-release-binaries) |

Umstieg von einer anderen Plattform: [Zu Levelrail migrieren](../../docs/migrate-to-levelrail.md). Architekturnotizen: [Vergleich](../../docs/comparison.md).

**Loslegen:** [in einer Zeile auf einem Linux-Server installieren](#installation), zuerst [die Live-Demo ausprobieren](https://demo.levelrail.com) oder [Die ersten 15 Minuten](../../docs/first-15-minutes.md) folgen. Du kommst von Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel oder Cloud Run? Die [Seiten im direkten Vergleich](../../docs/comparison.md) behandeln jede davon: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md), [CapRover](../../docs/caprover-alternative.md), [Kamal](../../docs/kamal-alternative.md), [Heroku](../../docs/heroku-alternative.md), [Railway](../../docs/railway-alternative.md), [Netlify](../../docs/netlify-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Cloud Run](../../docs/cloud-run-alternative.md).

v1.x, stabil und produktionsreif. Levelrail arbeitet mit den Kubernetes-Clustern und Cloud-Konten, die du bereits hast. Die Belege zu jeder Funktion findest du im [Feature-Status](../../docs/feature-status.md).

<p align="center"><sub>Levelrail ist ein aktiv gepflegtes Produkt von <a href="https://glinr.com">GLINR Studios</a> mit häufigen Releases. Siehe die <a href="https://github.com/glincker/levelrail/releases">Releases</a> und das <a href="../../CHANGELOG.md">Changelog</a>.</sub></p>

## Häufige Fragen

### Ist es eine Alternative zu Coolify, Dokku oder Dokploy?

Sie lösen dasselbe Problem: Apps auf deine eigenen Server zu deployen. Levelrail ist ein einziges Go-Binary, dessen Control Plane im Leerlauf 223 MB braucht (Ampere-A1-VM mit 1 vCPU, gemessen am 2026-11-18), und es bringt Datenbanken (mit Backups und Branches), Preview-Umgebungen, einen Multi-Node-Agent und einen MCP-Server mit. Im direkten Vergleich: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md).

### Kann es Heroku, Vercel, Netlify oder Railway ersetzen?

Für Deployments per Git push, Vorschauen, HTTPS, Rollbacks und Datenbanken auf deinen eigenen Servern: ja. Siehe die Seiten zu [Heroku](../../docs/heroku-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Netlify](../../docs/netlify-alternative.md) und [Railway](../../docs/railway-alternative.md) sowie [Zu Levelrail migrieren](../../docs/migrate-to-levelrail.md).

### Worauf läuft es?

Linux (amd64 oder arm64, systemd), mit Docker oder Podman für Container. Es läuft auf allem von einem einzelnen VPS bis zu vielen Servern über Clouds und Rechenzentren hinweg.

### Können untätige Apps Speicher freigeben?

Ja. Aktiviere [Schlafen im Leerlauf](../../docs/sleep-when-idle.md) für eine App, dann stoppt sie nach einer Ruhephase und wacht beim nächsten Request auf.

### Kann ich es nutzen, ohne einen Port zu öffnen?

Ja. Füge ein Token in den eingebauten [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) ein, und Besucher erreichen dich über dein Cloudflare-Konto.

### Funktioniert es mit Kubernetes und der Cloud?

Es kann vorhandene Kubernetes-Cluster als Deploy-Ziele nutzen und Knoten in Cloud-Konten anlegen, die du bereits hast. Der [Feature-Status](../../docs/feature-status.md) zeigt, wie weit jede Funktion ist.

## Community

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Sicherheitsrichtlinie](../../.github/SECURITY.md)

Wenn Levelrail ein Wochenende spart, hilft ein [Stern](https://github.com/glincker/levelrail) anderen Selbsthostern, es zu finden.

## Sterne-Verlauf

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Diagramm des Sterne-Verlaufs für glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Mitwirkende

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Mitwirkende an Levelrail" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## Lizenz

Apache 2.0, siehe [LICENSE](../../LICENSE). Levelrail wird von [GLINR Studios](https://glinr.com) (Gagan Singh, aka GDS K S) entwickelt und gepflegt, die auch [theSVG](https://thesvg.org) machen. Beiträge sind willkommen, siehe [CONTRIBUTING](../../.github/CONTRIBUTING.md). Der Name Levelrail und die Logos sind Marken von GLINR Studios, und alles, was auf dem Code aufbaut, muss die [NOTICE](../../NOTICE) beibehalten und Levelrail nennen, siehe [TRADEMARK.md](../../TRADEMARK.md).
