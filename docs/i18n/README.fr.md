<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:fr -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail par GLINR Studios" height="72"></picture></a></p>

> This translation was generated with AI and may contain mistakes. Corrections are welcome: see [docs/i18n/README.md](README.md).

<h3>Levelrail : un PaaS open source auto-hébergé, une alternative à Vercel et Coolify</h3>
<p><strong>Votre propre cloud, sur vos propres serveurs : livrez des apps, des bases de données et des outils d'IA avec un seul git push.</strong><br>
Un PaaS open source avec déploiements par git push, HTTPS gratuit, bases de données managées, environnements de prévisualisation, rollbacks instantanés et 660+ apps en un clic, le tout dans un binaire Go léger qui consomme au repos 223 Mo de RAM.</p>
<p><code>brew install levelrail</code> &middot; <a href="#installation"><b>Installer</b></a> &middot; <a href="https://demo.levelrail.com"><b>Essayer la démo en ligne</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="Étoiles GitHub"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Nombre total de téléchargements"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Pulls Docker Hub"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="Licence : Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Dernière version"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Formule Homebrew"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="Statut de la CI"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="Interroger DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Démo en ligne"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail sur Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Serveur MCP Levelrail sur Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Site web</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Docs</a> &middot;
  <a href="#installation">Installation</a> &middot;
  <a href="#démarrage-rapide">Démarrage rapide</a> &middot;
  <a href="#pourquoi-levelrail-">Pourquoi Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">Roadmap</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discussions</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; <a href="README.es.md">Español</a> &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; <a href="README.de.md">Deutsch</a> &middot; Français &middot; <a href="README.ja.md">日本語</a> &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail : une plateforme de déploiement légère et auto-hébergée. Essayez la démo en ligne." width="640"></picture></a>
</div>

## Un aperçu du tableau de bord

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Visite du tableau de bord Levelrail : tableau de bord, journaux de déploiement en direct, bases de données, branches, console SQL et carte du schéma" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Tableau de bord Levelrail : toutes vos apps sur un seul écran" width="100%"></picture></a><br />
      <strong>Toutes vos apps sur un seul écran</strong><br />Santé, TLS, trafic et erreurs en un coup d'œil.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Tableau de bord Levelrail : déployez depuis n'importe où" width="100%"></picture></a><br />
      <strong>Déployez depuis n'importe où</strong><br />Un dépôt, un modèle, une image ou un dossier.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Tableau de bord Levelrail : métriques en direct intégrées" width="100%"></picture></a><br />
      <strong>Métriques en direct intégrées</strong><br />CPU, mémoire, réseau et disque, avec les déploiements repérés.
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Tableau de bord Levelrail : des domaines en HTTPS" width="100%"></picture></a><br />
      <strong>Des domaines en HTTPS</strong><br />Les certificats sont émis et renouvelés pour vous.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Tableau de bord Levelrail : voyez chaque requête" width="100%"></picture></a><br />
      <strong>Voyez chaque requête</strong><br />Examinez le statut, le chemin et la durée en temps réel.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Tableau de bord Levelrail : interrogez votre base de données" width="100%"></picture></a><br />
      <strong>Interrogez votre base de données</strong><br />Du SQL avec des requêtes enregistrées, directement dans le navigateur.
    </td>
  </tr>
</table>

## Qu'est-ce que Levelrail ?

<p align="center"><strong>Levelrail est votre propre plateforme d'auto-hébergement pour les apps, les bases de données, les outils d'IA et les domaines.</strong><br />
Installez-le sur votre serveur, faites un <code>git push</code> ou choisissez une app en un clic, et elle est en ligne en HTTPS. Un seul binaire Go open source (Apache 2.0), piloté depuis le tableau de bord, la CLI, l'API, Terraform ou MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-fr-dark.svg"><img src="../../docs/assets/readme-stats-fr-light.svg" alt="660+ apps en un clic, 13 moteurs de base de données, 259 outils MCP, 223 Mo de RAM au repos, réveil en 1,2 s après mise en veille, 0 $ par utilisateur" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>Déployer depuis git</strong></a><br />
      Poussez vers GitHub, GitLab, Bitbucket ou Gitea. Prévisualisations et rollback en une étape.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>Bases de données</strong></a><br />
      Postgres, MySQL, Redis, MongoDB et d'autres, avec sauvegardes et exercices de restauration.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>IA</strong></a><br />
      Ollama et n8n en un clic. Claude Code, Cursor et d'autres déploient via MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>Domaines et HTTPS</strong></a><br />
      Certificats wildcard et DNS chez Cloudflare, Route 53 ou Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>N'importe quel serveur, n'importe quel cloud</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, votre propre machine ou Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>Surveiller et sécuriser</strong></a><br />
      Métriques, journaux et alertes. Passkeys, OIDC, IAM et un journal d'audit.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>Vous venez d'une autre plateforme ?</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#installation">Installer en une commande</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Essayer la démo en ligne</a></p>

<details>
<summary><strong>Levelrail en bref : copiez-collez ce résumé, ou confiez-le à votre IA</strong></summary>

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

## Attendez, il fait aussi ça ?

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="Branches de base de données Postgres avec règles de masquage des données" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Une copie de la base de données pour chaque pull request</h3>
      <p>Créez une branche de votre Postgres, masquez les e-mails et les noms, testez sur des données réalistes, puis jetez-la.</p>
      <a href="../../docs/managing-databases.md">Voir les branches de base de données</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Poussez, suivez la mise en ligne, revenez en arrière en un clic</h3>
      <p>Chaque étape est chronométrée, les secrets sont analysés et la dernière image saine reste épinglée pour le rollback.</p>
      <a href="../../docs/deploy-safety.md">Voir les déploiements sûrs</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="Journal de déploiement montrant une app en ligne en 39 secondes avec un bouton de rollback" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="Carte visuelle des tables de la base de données et de leurs relations" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Votre base de données, cartographiée et interrogeable</h3>
      <p>Une carte du schéma et un éditeur SQL dans le même tableau de bord, sans outil supplémentaire à installer.</p>
      <a href="../../docs/managing-databases.md">Voir les outils de base de données</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#installation">Installez-le sur votre serveur</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Explorez d'abord la démo en ligne</a></p>

## Installation

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Serveur (Linux amd64 ou arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Exécutez-le avec un utilisateur qui peut utiliser `sudo`. Le script est d'abord enregistré sur le disque pour que vous puissiez le lire, utilise Docker ou Podman s'il est présent (et n'installe Docker que si aucun des deux ne l'est), et affiche un lien de configuration pour le compte administrateur. Le relancer est sans risque, et `sudo sh install.sh check` en donne un aperçu sans rien modifier.

### CLI (votre ordinateur portable ou la CI)

| | Canal | Commande | Téléchargements |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [formule](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [paquet](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Script | `sh install-cli.sh` (à copier ci-dessous) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (à copier ci-dessous) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform, OpenTofu, Docker, paquets et application de bureau</strong></summary>

### Infrastructure as code

| | Outil | Source | Registre |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [registre Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [registre OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Images, paquets et application de bureau

| | Canal | Ce que vous obtenez | Téléchargements |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Images du serveur et de l'agent ([commande d'exécution](../../docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | Agent de nœud `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | Agent de nœud `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | PKGBUILD de la CLI | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | Flake de la CLI | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Bureau | Application pour les Mac Apple silicon | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Commandes à copier-coller pour les images, les paquets et l'application de bureau</summary>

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

Tous les binaires, les scripts et `checksums.txt` se trouvent sur la [dernière release](https://github.com/glincker/levelrail/releases/latest). Pour vérifier d'abord un téléchargement, voir ci-dessous.

<details>
<summary>Avancé : vérifier d'abord l'installateur avec checksums.txt</summary>

Téléchargez, vérifiez et exécutez en trois étapes distinctes, sans pipe vers un shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

Sous macOS, utilisez `shasum -a 256 -c -` au lieu de `sha256sum -c -`. `checksums.txt` est signé avec cosign keyless (`checksums.txt.sigstore.json` se trouve à côté). Consultez [Installation](../../docs/installing.md#verifying-release-binaries) pour savoir comment vérifier la signature.

</details>

## Démarrage rapide

Il vous faut un serveur Linux (amd64 ou arm64) avec systemd et les droits root. Levelrail exécute les apps dans des conteneurs : l'installateur utilise le Docker ou le Podman déjà présent sur l'hôte et n'installe Docker que si aucun des deux n'est trouvé. Ouvrez les ports 80 et 443. Installez d'abord avec l'une des options de la section [Installation](#installation).

1. Ouvrez le lien de configuration affiché par l'installateur et choisissez un mot de passe. Cela crée le compte administrateur.
2. Dans le dashboard, copiez la ligne de connexion de la carte **Connect your CLI** et exécutez-la (elle ressemble à `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Déployez votre première app :

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

En cas d'échec, exécutez `levelrail-cli doctor` et consultez [Installation](../../docs/installing.md#troubleshooting). Ensuite : [Les 15 premières minutes](../../docs/first-15-minutes.md). CLI uniquement : `brew install levelrail` ou `npx levelrail-cli --help`.

Envie d'un aperçu d'abord ? [Essayez la démo en ligne](https://demo.levelrail.com), une démo hébergée du dashboard en lecture seule avec des données fictives ([comment elle fonctionne](../../docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## Laissez un agent de codage livrer pour vous

Fonctionne avec n'importe quel client MCP. Choisissez le vôtre :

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

259 [outils MCP](../../docs/mcp.md), limités aux capacités du jeton, avec confirmation obligatoire pour les écritures et audités. Ajoutez le skill avec `npx skills add https://github.com/glincker/levelrail --skill levelrail`, puis demandez à votre agent de déployer votre dépôt. Pour installer avec un agent, collez ceci dans Claude Code, Cursor ou tout agent capable d'exécuter des commandes shell sur votre serveur :

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Pourquoi Levelrail ?

**Une seule installation au lieu de nombreux outils.** Pour mettre soi-même une app en ligne, il faut généralement configurer des outils séparés pour la construire, obtenir une adresse web et le HTTPS, faire tourner la base de données, faire des sauvegardes et surveiller les problèmes, puis tenir chacun à jour. Levelrail fait tout cela pour vous. Poussez votre code et il est en ligne, sur votre propre serveur, sans frais par utilisateur ni par app.

<details>
<summary><b>Tout ce qui est intégré : déploiements git, bases de données, IA, domaines, contrôle d'accès, clouds et plus</b></summary>

| Intégré | Ce que cela change pour vous | Compatible avec |
| --- | --- | --- |
| **[Déploiements par git push](../../docs/deploying-apps.md)** | Builds Dockerfile, Compose ou Railpack, releases soumises à un contrôle de santé, rollback, canaries et une URL de prévisualisation par pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Bases de données et sauvegardes](../../docs/managing-databases.md)** | 13 moteurs, sauvegardes planifiées, exercices de restauration et une branche de base de données par pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ apps en un clic](../../docs/template-catalog.md)** | Auto-hébergez des outils d'IA, d'analytics, de CMS, de supervision et de développement sans écrire de fichiers Compose | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[Prêt pour l'IA](../../docs/cli-reference.md)** | 259 outils MCP, pour que les agents de codage déploient et déboguent selon vos règles de permission | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkeys et contrôle d'accès](../../docs/identity-and-access.md)** | Passkeys, TOTP, OAuth et OIDC, équipes, politiques IAM, approbations de déploiement et un journal d'audit à chaînage de hachages | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Domaines et edge](../../docs/domains-and-ingress.md)** | Certificats automatiques, wildcards compris, pare-feu, listes de bots, redirections et en-têtes par domaine | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Aucun port ouvert](../../docs/cloudflare-tunnel.md)** | Publiez via Cloudflare Tunnel en collant un jeton | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[N'importe quel cloud, plusieurs serveurs](../../docs/node-provisioning.md)** | Créez des nœuds chez 6 clouds ou rejoignez n'importe quel hôte Linux. Les agents initient la connexion en mTLS, même derrière un NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Observabilité](../../docs/observability.md)** | Métriques, recherche dans les journaux, moniteurs de disponibilité, alertes, ingestion OTLP et une page de statut sans pile séparée | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Mise en veille au repos](../../docs/sleep-when-idle.md)** | Les apps inactives n'utilisent ni mémoire ni CPU et se réveillent à la requête suivante | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Plan de contrôle léger](../../docs/performance.md)** | Un seul binaire Go avec SQLite, à 223 Mo au repos, pour que votre mémoire serve à vos apps | CLI, API HTTP, Terraform, OpenTofu |
| **[Migration facile](../../docs/migrate-to-levelrail.md)** | Des importateurs et des guides pour la plateforme que vous utilisez aujourd'hui, [comparées côte à côte](../../docs/comparison.md) | Coolify, Heroku, Vercel et d'autres |
| **Une seule édition** | Apache 2.0, aucune offre payante et aucun prix par utilisateur | |

</details>

La maturité de chaque domaine figure dans [Feature status](../../docs/feature-status.md).

<details>
<summary>Toutes les fonctionnalités de déploiement</summary>

- Déploiements par Git push ou webhook depuis GitHub, GitLab, Bitbucket, Gitea et Forgejo. Voir [Intégrations Git](../../docs/git-integrations.md) et [Déploiement par Git push](../../docs/git-push-deploy.md).
- Builds Dockerfile, Compose et Railpack avec une file d'attente de builds. Voir [Build Center](../../docs/build-center.md).
- Rollouts conditionnés à la disponibilité et rollback en une étape. Voir [Déploiements sans interruption](../../docs/zero-downtime-deploys.md) et [Rollback](../../docs/rollback.md).
- Canaries et tests A/B. Voir [Déploiements canary](../../docs/canary-deploys.md) et [Tests A/B](../../docs/split-testing.md).
- Environnements de prévisualisation par pull request sur GitHub, GitLab et Bitbucket. Voir [Prévisualisations de déploiement](../../docs/deploy-previews.md).
- Approbations de déploiement et gels de déploiement. Voir [Sécurité des déploiements](../../docs/deploy-safety.md).
- Fonctions en Node, Python ou Go. Voir [Fonctions](../../docs/functions.md).
</details>
<details>
<summary>Tous les détails sur les templates</summary>

- 660+ entrées de catalogue dans 22 catégories.
- 346 entrées ont une exécution enregistrée sur un moteur réel.
- 228 entrées sont marquées en prévisualisation : installables, sans exécution enregistrée pour l'instant.
</details>
<details>
<summary>Toutes les fonctionnalités d'edge</summary>

- Ingress embarqué avec TLS automatique via HTTP-01 et wildcards DNS-01.
- En-têtes, redirecteurs, règles géographiques, cache et redirections par domaine. Voir [Contrôles du trafic par domaine](../../docs/domain-traffic-controls.md).
- Règles de pare-feu, listes d'IP, défi navigateur, listes de bots et mode attaque. Voir [Pare-feu](../../docs/firewall.md).
- Limites de débit et listes de blocage par app. Voir [Défense contre les abus](../../docs/abuse-defense.md).
- Répartition round-robin entre les réplicas. Voir [Répartition de charge](../../docs/load-balancing.md).
- Réseaux privés et maillage WireGuard. Voir [Multi-nœud](../../docs/multi-node.md).
</details>
<details>
<summary>Toutes les fonctionnalités de nœuds et de clouds</summary>

- Provisionnez des nœuds chez Hetzner, DigitalOcean, AWS, Azure, GCP ou Oracle Cloud.
- Rejoignez n'importe quel hôte Linux avec un jeton à usage unique via mTLS. Voir [Ajouter un nœud n'importe où](../../docs/add-node-anywhere.md).
- DNS chez Cloudflare et Route53, registres d'images sur ECR, Artifact Registry et ACR. Voir [Intégrations cloud](../../docs/cloud-integrations.md) pour le statut par cloud.
- Fonctionne avec les clusters et les comptes cloud que vous avez déjà : connectez des clusters Kubernetes existants et déployez dessus, désactivé par défaut. Voir [Clusters Kubernetes](../../docs/kubernetes-clusters.md).
</details>
<details>
<summary>Toutes les fonctionnalités de données et de sauvegardes</summary>

- 13 moteurs de base de données dans le code. 9 sont vérifiés en réel. 4 (Meilisearch, Qdrant, Typesense, Memcached) sont construits mais pas encore vérifiés en réel.
- Sauvegardes vers des cibles compatibles S3, R2 ou locales. Voir [Sauvegardes et stockage](../../docs/backups-and-storage.md).
- Exercices de restauration qui prouvent qu'une sauvegarde fonctionne. Voir [Prouvez que vos sauvegardes fonctionnent](../../docs/prove-your-backups-work.md).
- Récupération à un instant donné pour Postgres.
</details>
<details>
<summary>Toutes les fonctionnalités d'observabilité</summary>

- Métriques intégrées, recherche dans les logs et archive de logs. Voir [Explorateur de logs](../../docs/log-explorer.md) et [Archive de logs](../../docs/log-archive.md).
- Ingestion OTLP. Voir [Ingestion OTLP](../../docs/otlp-ingest.md).
- Page de statut publique. Voir [Page de statut](../../docs/status-page.md).
- Traces de déploiement et export du trafic. Voir [Trace de déploiement](../../docs/deploy-trace.md) et [Export du trafic](../../docs/traffic-export.md).
- Alertes vers 18 types de canaux de notification. Voir [Alertes](../../docs/alerts.md).
- Moniteurs de disponibilité HTTP, TCP, heartbeat et TLS. Voir [Moniteurs](../../docs/monitors.md).
</details>
<details>
<summary>Toutes les fonctionnalités de sécurité et d'accès</summary>

- Mots de passe, passkeys et TOTP.
- Connexion OAuth avec 20 fournisseurs plus OIDC générique. Voir [OIDC](../../docs/sso-oidc.md).
- SAML et SCIM. Voir [SAML et SCIM](../../docs/sso-saml.md).
- Politiques IAM et équipes. Voir [Équipes et rôles](../../docs/teams-and-roles.md).
- Journal d'audit à chaînage de hachages. Voir [Journal d'audit](../../docs/audit-log.md).
- Secrets chiffrés. Voir [Environnement et secrets](../../docs/environment-and-secrets.md).
- Releases signées. Voir [Vérifier une release](../../docs/verify-a-release.md).
</details>
<details>
<summary>Toutes les fonctionnalités d'automatisation</summary>

- `levelrail-cli` et une API HTTP. Voir [Référence de l'API](../../docs/api-reference.md).
- Fournisseur Terraform et OpenTofu. Voir [Fournisseur Terraform](../../docs/terraform-provider.md), le [registre Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) et le [registre OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest).
- Plateforme as code en YAML. Voir [Platform as code](../../docs/platform-as-code.md).
- Pipelines de CI. Voir [Pipelines](../../docs/pipelines.md).
- 11 intégrations par app : Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag et New Relic. Voir [Alertes](../../docs/alerts.md).
- Plugins signés pour les canaux de notification. Voir [Plugins](../../docs/plugins.md).
- 259 outils MCP pour les agents de codage. Voir [MCP](../../docs/mcp.md) et [Surface d'outils](../../docs/mcp-tool-surface.md).
- Un template de serveur de messagerie avec boîtes aux lettres et enregistrements DNS. Voir [Template de messagerie](../../docs/mail-template.md).
</details>

Toutes les fonctionnalités, avec leurs étiquettes de maturité : [docs/features.md](../../docs/features.md).

Conçu pour les développeurs, les startups, les agences, les équipes plateforme et les homelabs : d'un seul VPS à de nombreux serveurs répartis entre clouds et centres de données, avec le même binaire, la même CLI et la même API.

<details>
<summary><b>Où l'utiliser : tableau de bord, CLI, API, Terraform, MCP, mobile et Mac</b></summary>

| Surface | Démarrer | Docs |
| --- | --- | --- |
| Dashboard web | Ouvrez le lien de configuration affiché par l'installateur | [Les 15 premières minutes](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` ou `npm install --global levelrail-cli` | [Installation](../../docs/installing.md) |
| API HTTP | Jeton Bearer, `/api/v1` | [Référence de l'API](../../docs/api-reference.md) |
| Terraform et OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Fournisseur Terraform](../../docs/terraform-provider.md) |
| MCP et agents de codage | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 outils | [MCP](../../docs/mcp.md) |
| API mobile | À activer dans Settings, Beta features | [API mobile](../../docs/mobile-api.md) |
| Runtime de bureau sur Mac | VM Linux privée sur votre Mac | [Runtime de bureau](../../docs/desktop-runtime.md) |

</details>

## Prêt pour la production, avec preuves

Chaque affirmation renvoie à la page qui la prouve.

| Affirmation | Preuve |
| --- | --- |
| Les releases sont soumises à un contrôle de santé, annulées automatiquement par rollback et épinglées par image | [Sûreté des déploiements](../../docs/deploy-safety.md), [Résilience](../../docs/resilience.md) |
| Les sauvegardes sont vérifiées, avec des exercices de restauration dans une ressource temporaire | [Prouver que vos sauvegardes fonctionnent](../../docs/prove-your-backups-work.md), [Sauvegardes et stockage](../../docs/backups-and-storage.md) |
| Chaque changement est inscrit dans un journal d'audit à chaînage de hachages que vous pouvez vérifier et exporter | [Journal d'audit](../../docs/audit-log.md) |
| Les agents de nœud initient la connexion en mTLS, donc les nœuds gérés n'ont besoin d'aucun port entrant | [Architecture](../../docs/architecture.md), [Multi-nœud](../../docs/multi-node.md) |
| Les agents de codage disposent d'outils limités par capacités et d'écritures soumises à confirmation | [MCP](../../docs/mcp.md), [Surface d'outils](../../docs/mcp-tool-surface.md) |
| La mémoire et les temps de réveil sont mesurés, pas promis | [Performance](../../docs/performance.md), [Benchmarks](../../docs/benchmarks.md) |
| Chaque fonctionnalité indique sa maturité | [Feature status](../../docs/feature-status.md) |
| Testé sur de vrais conteneurs, avec des releases signées | [CI](../../.github/workflows/ci.yml), [`test/e2e`](../../test/e2e), [Vérifier une release](../../docs/installing.md#verifying-release-binaries) |

Venir d'une autre plateforme : [Migrer vers Levelrail](../../docs/migrate-to-levelrail.md). Notes d'architecture : [Comparaison](../../docs/comparison.md).

**Pour commencer :** [installez-le sur un serveur Linux en une ligne](#installation), [essayez d'abord la démo en ligne](https://demo.levelrail.com), ou suivez [Les 15 premières minutes](../../docs/first-15-minutes.md). Vous venez de Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel ou Cloud Run ? Les [pages de comparaison côte à côte](../../docs/comparison.md) couvrent chacun d'eux : [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md), [CapRover](../../docs/caprover-alternative.md), [Kamal](../../docs/kamal-alternative.md), [Heroku](../../docs/heroku-alternative.md), [Railway](../../docs/railway-alternative.md), [Netlify](../../docs/netlify-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Cloud Run](../../docs/cloud-run-alternative.md).

v1.x, stable et prêt pour la production. Levelrail fonctionne avec les clusters Kubernetes et les comptes cloud que vous avez déjà. Consultez [Feature status](../../docs/feature-status.md) pour les preuves derrière chaque fonctionnalité.

<p align="center"><sub>Levelrail est un produit activement maintenu par <a href="https://glinr.com">GLINR Studios</a>, avec des releases fréquentes. Voir les <a href="https://github.com/glincker/levelrail/releases">releases</a> et le <a href="../../CHANGELOG.md">changelog</a>.</sub></p>

## Questions fréquentes

### Est-ce une alternative à Coolify, Dokku ou Dokploy ?

Ils résolvent le même problème : déployer des apps sur vos propres serveurs. Levelrail est un seul binaire Go dont le plan de contrôle consomme 223 Mo au repos (VM Ampere A1 à 1 vCPU, mesuré le 2026-11-18), et il est livré avec des bases de données (sauvegardes et branches), des environnements de prévisualisation, un agent multi-nœud et un serveur MCP. Côte à côte : [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md).

### Peut-il remplacer Heroku, Vercel, Netlify ou Railway ?

Pour les déploiements par git push, les prévisualisations, le HTTPS, les rollbacks et les bases de données sur vos propres serveurs, oui. Voir les pages [Heroku](../../docs/heroku-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Netlify](../../docs/netlify-alternative.md) et [Railway](../../docs/railway-alternative.md), ainsi que [Migrer vers Levelrail](../../docs/migrate-to-levelrail.md).

### Sur quoi fonctionne-t-il ?

Linux (amd64 ou arm64, systemd), avec Docker ou Podman pour les conteneurs. Il fonctionne aussi bien sur un seul VPS que sur de nombreux serveurs répartis entre clouds et centres de données.

### Les apps inactives peuvent-elles libérer de la mémoire ?

Oui. Activez la [mise en veille au repos](../../docs/sleep-when-idle.md) pour une app : elle s'arrête après une période d'inactivité, puis se réveille à la requête suivante.

### Puis-je l'utiliser sans ouvrir de port ?

Oui. Collez un jeton dans le [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) intégré et les visiteurs vous atteignent via votre compte Cloudflare.

### Fonctionne-t-il avec Kubernetes et le cloud ?

Il peut utiliser des clusters Kubernetes existants comme cibles de déploiement et créer des nœuds sur les comptes cloud que vous avez déjà. [Feature status](../../docs/feature-status.md) indique où en est chaque fonctionnalité.

## Communauté

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Politique de sécurité](../../.github/SECURITY.md)

Si Levelrail vous fait gagner un week-end, une [étoile](https://github.com/glincker/levelrail) aide d'autres auto-hébergeurs à le trouver.

## Historique des étoiles

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Graphique de l'historique des étoiles de glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Contributeurs

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Contributeurs de Levelrail" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## Licence

Apache 2.0, voir [LICENSE](../../LICENSE). Levelrail est développé et maintenu par [GLINR Studios](https://glinr.com) (Gagan Singh, alias GDS K S), qui crée aussi [theSVG](https://thesvg.org). Les contributions sont les bienvenues, voir [CONTRIBUTING](../../.github/CONTRIBUTING.md). Le nom et les logos Levelrail sont des marques de GLINR Studios, et tout ce qui est construit à partir du code doit conserver le fichier [NOTICE](../../NOTICE) et créditer Levelrail, voir [TRADEMARK.md](../../TRADEMARK.md).
