<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:ru -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail от GLINR Studios" height="72"></picture></a></p>

> Этот перевод выполнен с помощью ИИ и может содержать ошибки. Исправления приветствуются: см. [docs/i18n/README.md](README.md).
<h3>Levelrail: самохостируемая PaaS с открытым исходным кодом, альтернатива Vercel и Coolify</h3>
<p><strong>Ваше собственное облако на ваших серверах: разворачивайте приложения, базы данных и ИИ-инструменты одним git push.</strong><br>
PaaS с открытым исходным кодом: деплой по git push, бесплатный HTTPS, управляемые базы данных, превью-окружения, мгновенные откаты и 660+ приложений в один клик из одного лёгкого Go-бинарника, который в простое занимает 223 МБ ОЗУ.</p>
<p><code>brew install levelrail</code> &middot; <a href="#установка"><b>Установка</b></a> &middot; <a href="https://demo.levelrail.com"><b>Живая демо</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="Звезды на GitHub"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Всего загрузок"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Загрузки из Docker Hub"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="Лицензия: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Последний релиз"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Формула Homebrew"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="Статус CI"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="Спросить DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Живая демо"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail на Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="MCP-сервер Levelrail на Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Сайт</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Документация</a> &middot;
  <a href="#установка">Установка</a> &middot;
  <a href="#быстрый-старт">Быстрый старт</a> &middot;
  <a href="#почему-levelrail">Почему Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">Дорожная карта</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Обсуждения</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; <a href="README.es.md">Español</a> &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; <a href="README.de.md">Deutsch</a> &middot; <a href="README.fr.md">Français</a> &middot; <a href="README.ja.md">日本語</a> &middot; Русский</p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: лёгкая самохостируемая платформа деплоя. Откройте живую демо." width="640"></picture></a>
</div>

## Краткий обзор панели

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Обзор панели Levelrail: панель, логи деплоя в реальном времени, базы данных, ветки, SQL-консоль и карта схемы" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Панель Levelrail: все ваши приложения на одном экране" width="100%"></picture></a><br />
      <strong>Все ваши приложения на одном экране</strong><br />Состояние, TLS, трафик и ошибки с первого взгляда.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Панель Levelrail: деплой откуда угодно" width="100%"></picture></a><br />
      <strong>Деплой откуда угодно</strong><br />Репозиторий, шаблон, образ или папка.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Панель Levelrail: встроенные метрики в реальном времени" width="100%"></picture></a><br />
      <strong>Встроенные метрики в реальном времени</strong><br />CPU, память, сеть и диск с отметками деплоев.
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Панель Levelrail: домены с HTTPS" width="100%"></picture></a><br />
      <strong>Домены с HTTPS</strong><br />Сертификаты выпускаются и продлеваются за вас.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Панель Levelrail: каждый запрос на виду" width="100%"></picture></a><br />
      <strong>Каждый запрос на виду</strong><br />Статус, путь и время выполнения прямо по ходу работы.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Панель Levelrail: запросы к вашей базе данных" width="100%"></picture></a><br />
      <strong>Запросы к вашей базе данных</strong><br />SQL с сохранёнными запросами прямо в браузере.
    </td>
  </tr>
</table>

## Что такое Levelrail?

<p align="center"><strong>Levelrail: ваша собственная самохостинговая платформа для приложений, баз данных, ИИ-инструментов и доменов.</strong><br />
Установите её на свой сервер, сделайте <code>git push</code> или выберите приложение в один клик, и оно уже работает по HTTPS. Один Go-бинарник с открытым исходным кодом (Apache 2.0), которым можно управлять из панели, CLI, API, Terraform или MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-ru-dark.svg"><img src="../../docs/assets/readme-stats-ru-light.svg" alt="660+ приложений в один клик, 13 движков баз данных, 259 инструментов MCP, 223 МБ ОЗУ в простое, пробуждение из сна за 1,2 с, $0 за пользователя" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>Деплой из git</strong></a><br />
      Push в GitHub, GitLab, Bitbucket или Gitea. Превью и откат в один шаг.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>Базы данных</strong></a><br />
      Postgres, MySQL, Redis, MongoDB и другие, с резервными копиями и проверками восстановления.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>ИИ</strong></a><br />
      Ollama и n8n в один клик. Claude Code, Cursor и другие деплоят через MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>Домены и HTTPS</strong></a><br />
      Wildcard-сертификаты и DNS в Cloudflare, Route 53 или Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>Любой сервер, любое облако</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, ваша собственная машина или Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>Мониторинг и защита</strong></a><br />
      Метрики, логи и алерты. Passkey, OIDC, IAM и аудит-лог.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>Переходите с другой платформы?</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#установка">Установка одной командой</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Живая демо</a></p>

<details>
<summary><strong>Коротко о Levelrail: скопируйте и вставьте или передайте своему ИИ</strong></summary>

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

## Постойте, он и это умеет?

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="Ветки базы данных Postgres с правилами маскирования данных" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Копия базы данных для каждого pull request</h3>
      <p>Создайте ветку Postgres, замаскируйте адреса почты и имена, протестируйте на данных, похожих на настоящие, а затем удалите её.</p>
      <a href="../../docs/managing-databases.md">О ветках баз данных</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Сделайте push, следите за запуском, откатывайтесь одним кликом</h3>
      <p>Время каждого шага измеряется, код сканируется на секреты, а последний рабочий образ остаётся закреплённым для отката.</p>
      <a href="../../docs/deploy-safety.md">О безопасных деплоях</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="Лог деплоя: приложение запущено за 39 секунд, есть кнопка отката" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="Визуальная карта таблиц базы данных и связей между ними" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Ваша база данных: на карте и доступна для запросов</h3>
      <p>Карта схемы и SQL-редактор в той же панели, без установки дополнительных инструментов.</p>
      <a href="../../docs/managing-databases.md">Об инструментах для баз данных</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#установка">Установите на свой сервер</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Сначала пощёлкайте по живой демо</a></p>

## Установка

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Сервер (Linux amd64 или arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Запустите от имени пользователя, которому доступен `sudo`. Скрипт сначала сохраняется на диск, чтобы вы могли его прочитать, использует Docker или Podman, если они есть (и устанавливает Docker, только когда нет ни того, ни другого), и выводит ссылку настройки для учётной записи администратора. Повторный запуск безопасен, а `sudo sh install.sh check` показывает, что будет сделано, ничего не меняя.

### CLI (ваш ноутбук или CI)

| | Канал | Команда | Загрузки |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [формула](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [пакет](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Скрипт | `sh install-cli.sh` (команда ниже) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (команда ниже) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform, OpenTofu, Docker, пакеты и десктоп</strong></summary>

### Инфраструктура как код

| | Инструмент | Источник | Реестр |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [реестр Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [реестр OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Образы, пакеты и десктоп

| | Канал | Что вы получаете | Загрузки |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Образы сервера и агента ([команда запуска](../../docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | Агент узла `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | Агент узла `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | PKGBUILD для CLI | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | Flake для CLI | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Десктоп | Приложение для Mac на Apple silicon | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Готовые команды для образов, пакетов и десктопа</summary>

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

Все бинарники, скрипты и `checksums.txt` есть в [последнем релизе](https://github.com/glincker/levelrail/releases/latest). Как сначала проверить загрузку, см. ниже.

<details>
<summary>Дополнительно: сначала проверьте установщик по checksums.txt</summary>

Скачайте, проверьте и запустите тремя отдельными шагами, без передачи в оболочку через пайп.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

На macOS вместо `sha256sum -c -` используйте `shasum -a 256 -c -`. Файл `checksums.txt` подписан через cosign keyless (рядом лежит `checksums.txt.sigstore.json`). Как проверить подпись, см. [Установка](../../docs/installing.md#verifying-release-binaries).

</details>

## Быстрый старт

Нужен Linux-сервер (amd64 или arm64) с systemd и правами root. Levelrail запускает приложения в контейнерах: установщик использует уже имеющийся на хосте Docker или Podman и устанавливает Docker, только если не найден ни один из них. Откройте порты 80 и 443. Сначала установите Levelrail одним из способов в разделе [Установка](#установка).

1. Откройте ссылку настройки, которую выводит установщик, и задайте пароль. Так создаётся учётная запись администратора.
2. В панели скопируйте строку входа из карточки **Connect your CLI** и выполните её (она выглядит так: `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Разверните первое приложение:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

Если что-то пошло не так, запустите `levelrail-cli doctor` и загляните в [Установка](../../docs/installing.md#troubleshooting). Дальше: [Первые 15 минут](../../docs/first-15-minutes.md). Только CLI: `brew install levelrail` или `npx levelrail-cli --help`.

Хотите сначала посмотреть? [Откройте живую демо](https://demo.levelrail.com), размещённую демо-версию панели только для чтения с вымышленными данными ([как она работает](../../docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## Пусть кодинг-агент деплоит за вас

Работает с любым MCP-клиентом. Выберите свой:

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

259 [инструментов MCP](../../docs/mcp.md), ограниченных правами токена, с подтверждением записи и аудитом. Добавьте навык командой `npx skills add https://github.com/glincker/levelrail --skill levelrail`, затем попросите агента задеплоить ваш репозиторий. Чтобы установить через агента, вставьте это в Claude Code, Cursor или любой агент, который умеет выполнять команды оболочки на вашем сервере:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Почему Levelrail?

**Одна установка вместо множества инструментов.** Чтобы самостоятельно выложить приложение в интернет, обычно приходится настраивать отдельные инструменты для сборки, веб-адреса и HTTPS, базы данных, резервных копий и отслеживания проблем, а потом обновлять каждый из них. Levelrail делает всё это за вас. Отправьте код через push, и он работает на вашем собственном сервере, без платы за пользователя или за приложение.

<details>
<summary><b>Всё встроенное: git-деплои, базы данных, ИИ, домены, контроль доступа, облака и многое другое</b></summary>

| Встроено | Что это даёт вам | Работает с |
| --- | --- | --- |
| **[Деплой по git push](../../docs/deploying-apps.md)** | Сборки Dockerfile, Compose или Railpack, релизы с проверкой работоспособности, откат, канареечные релизы и превью-URL для каждого pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Базы данных и резервные копии](../../docs/managing-databases.md)** | 13 движков, резервные копии по расписанию, проверки восстановления и ветка базы данных для каждого pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ приложений в один клик](../../docs/template-catalog.md)** | Самостоятельный хостинг ИИ, аналитики, CMS, мониторинга и инструментов разработчика без написания Compose-файлов | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[Готов к ИИ](../../docs/cli-reference.md)** | 259 инструментов MCP, чтобы кодинг-агенты деплоили и отлаживали по вашим правилам доступа | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkey и контроль доступа](../../docs/identity-and-access.md)** | Passkey, TOTP, OAuth и OIDC, команды, политики IAM, подтверждения деплоя и аудит-лог с хеш-цепочкой | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Домены и edge](../../docs/domains-and-ingress.md)** | Автоматические сертификаты, включая wildcard, файрвол, списки ботов, редиректы и заголовки для каждого домена | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Без открытых портов](../../docs/cloudflare-tunnel.md)** | Публикация через Cloudflare Tunnel: достаточно вставить токен | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Любое облако, много серверов](../../docs/node-provisioning.md)** | Создавайте узлы в 6 облаках или подключайте любой Linux-хост. Агенты сами устанавливают соединение по mTLS, даже из-за NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Наблюдаемость](../../docs/observability.md)** | Метрики, поиск по логам, мониторы доступности, алерты, приём OTLP и страница статуса без отдельного стека | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Сон в простое](../../docs/sleep-when-idle.md)** | Простаивающие приложения не расходуют память и CPU и просыпаются при следующем запросе | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Лёгкая плоскость управления](../../docs/performance.md)** | Один Go-бинарник с SQLite, занимающий в простое 223 МБ, так что память достаётся вашим приложениям | CLI, HTTP API, Terraform, OpenTofu |
| **[Лёгкий переезд](../../docs/migrate-to-levelrail.md)** | Импортёры и руководства для платформы, которой вы пользуетесь сейчас, и [сравнения бок о бок](../../docs/comparison.md) | Coolify, Heroku, Vercel и другие |
| **Одна редакция** | Apache 2.0, без платного тарифа и без цены за пользователя | |

</details>

Зрелость каждой области указана в [статусе функций](../../docs/feature-status.md).

<details>
<summary>Все функции деплоя</summary>

- Деплой по Git push или вебхуку из GitHub, GitLab, Bitbucket, Gitea и Forgejo. См. [Интеграции с Git](../../docs/git-integrations.md) и [Деплой по Git push](../../docs/git-push-deploy.md).
- Сборки Dockerfile, Compose и Railpack с очередью сборок. См. [Build Center](../../docs/build-center.md).
- Выкатка с проверкой готовности и откат в один шаг. См. [Деплой без простоя](../../docs/zero-downtime-deploys.md) и [Откат](../../docs/rollback.md).
- Канареечные релизы и сплит-тесты. См. [Канареечные деплои](../../docs/canary-deploys.md) и [Сплит-тестирование](../../docs/split-testing.md).
- Превью-окружения для каждого pull request на GitHub, GitLab и Bitbucket. См. [Превью деплоев](../../docs/deploy-previews.md).
- Подтверждения деплоя и заморозки деплоя. См. [Безопасность деплоя](../../docs/deploy-safety.md).
- Функции на Node, Python или Go. См. [Функции](../../docs/functions.md).
</details>
<details>
<summary>Все подробности о шаблонах</summary>

- 660+ записей в каталоге в 22 категориях.
- У 346 записей есть записанный прогон на реальном движке.
- 228 записей помечены как превью: их можно установить, но записанного прогона пока нет.
</details>
<details>
<summary>Все функции Edge</summary>

- Встроенный ingress с автоматическим TLS через HTTP-01 и wildcard DNS-01.
- Заголовки, форвардеры, гео-правила, кеширование и редиректы для каждого домена. См. [Управление трафиком домена](../../docs/domain-traffic-controls.md).
- Правила файрвола, списки IP, проверка браузера, списки ботов и режим атаки. См. [Файрвол](../../docs/firewall.md).
- Лимиты запросов и списки блокировки для каждого приложения. См. [Защита от злоупотреблений](../../docs/abuse-defense.md).
- Round-robin балансировка между репликами. См. [Балансировка нагрузки](../../docs/load-balancing.md).
- Частные сети и mesh на WireGuard. См. [Несколько узлов](../../docs/multi-node.md).
</details>
<details>
<summary>Все функции узлов и облаков</summary>

- Создание узлов в Hetzner, DigitalOcean, AWS, Azure, GCP или Oracle Cloud.
- Подключение любого Linux-хоста одноразовым токеном по mTLS. См. [Добавьте узел где угодно](../../docs/add-node-anywhere.md).
- DNS в Cloudflare и Route53, реестры образов в ECR, Artifact Registry и ACR. Статус по каждому облаку см. в [Облачных интеграциях](../../docs/cloud-integrations.md).
- Работает с уже имеющимися у вас кластерами и облачными аккаунтами: подключайте существующие кластеры Kubernetes и деплойте в них, по умолчанию выключено. См. [Кластеры Kubernetes](../../docs/kubernetes-clusters.md).
</details>
<details>
<summary>Все функции данных и резервных копий</summary>

- 13 движков баз данных в коде. 9 проверены вживую. 4 (Meilisearch, Qdrant, Typesense, Memcached) реализованы, но ещё не проверены вживую.
- Резервные копии в S3-совместимые хранилища, R2 или локальные цели. См. [Резервные копии и хранилище](../../docs/backups-and-storage.md).
- Проверки восстановления, которые доказывают, что резервная копия работает. См. [Докажите, что ваши резервные копии работают](../../docs/prove-your-backups-work.md).
- Восстановление на момент времени для Postgres.
</details>
<details>
<summary>Все функции наблюдаемости</summary>

- Встроенные метрики, поиск по логам и архив логов. См. [Обозреватель логов](../../docs/log-explorer.md) и [Архив логов](../../docs/log-archive.md).
- Приём OTLP. См. [Приём OTLP](../../docs/otlp-ingest.md).
- Публичная страница статуса. См. [Страница статуса](../../docs/status-page.md).
- Трейсы деплоя и экспорт трафика. См. [Трейс деплоя](../../docs/deploy-trace.md) и [Экспорт трафика](../../docs/traffic-export.md).
- Алерты в 18 видов каналов уведомлений. См. [Алерты](../../docs/alerts.md).
- Мониторы доступности HTTP, TCP, heartbeat и TLS. См. [Мониторы](../../docs/monitors.md).
</details>
<details>
<summary>Все функции безопасности и доступа</summary>

- Пароли, passkey и TOTP.
- Вход через OAuth с 20 провайдерами и универсальный OIDC. См. [OIDC](../../docs/sso-oidc.md).
- SAML и SCIM. См. [SAML и SCIM](../../docs/sso-saml.md).
- Политики IAM и команды. См. [Команды и роли](../../docs/teams-and-roles.md).
- Аудит-лог с хеш-цепочкой. См. [Аудит-лог](../../docs/audit-log.md).
- Зашифрованные секреты. См. [Окружение и секреты](../../docs/environment-and-secrets.md).
- Подписанные релизы. См. [Проверка релиза](../../docs/verify-a-release.md).
</details>
<details>
<summary>Все функции автоматизации</summary>

- `levelrail-cli` и HTTP API. См. [Справочник API](../../docs/api-reference.md).
- Провайдер Terraform и OpenTofu. См. [Провайдер Terraform](../../docs/terraform-provider.md), [реестр Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) и [реестр OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest).
- Платформа как код в YAML. См. [Платформа как код](../../docs/platform-as-code.md).
- CI-пайплайны. См. [Пайплайны](../../docs/pipelines.md).
- 11 интеграций для каждого приложения: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag и New Relic. См. [Алерты](../../docs/alerts.md).
- Подписанные плагины для каналов уведомлений. См. [Плагины](../../docs/plugins.md).
- 259 инструментов MCP для кодинг-агентов. См. [MCP](../../docs/mcp.md) и [Набор инструментов](../../docs/mcp-tool-surface.md).
- Шаблон почтового сервера с ящиками и DNS-записями. См. [Почтовый шаблон](../../docs/mail-template.md).
</details>

Все функции с метками зрелости: [docs/features.md](../../docs/features.md).

Создан для разработчиков, стартапов, агентств, платформенных команд и домашних лабораторий: от одного VPS до множества серверов в разных облаках и дата-центрах, с одним и тем же бинарником, CLI и API.

<details>
<summary><b>Где можно использовать: панель, CLI, API, Terraform, MCP, мобильные устройства и Mac</b></summary>

| Поверхность | Старт | Документация |
| --- | --- | --- |
| Веб-панель | Откройте ссылку настройки, которую выводит установщик | [Первые 15 минут](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` или `npm install --global levelrail-cli` | [Установка](../../docs/installing.md) |
| HTTP API | Bearer-токен, `/api/v1` | [Справочник API](../../docs/api-reference.md) |
| Terraform и OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Провайдер Terraform](../../docs/terraform-provider.md) |
| MCP и кодинг-агенты | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 инструментов | [MCP](../../docs/mcp.md) |
| Мобильный API | Включите в Настройки, Бета-функции | [Мобильный API](../../docs/mobile-api.md) |
| Desktop-рантайм на Mac | Частная Linux-ВМ на вашем Mac | [Desktop-рантайм](../../docs/desktop-runtime.md) |

</details>

## Готов к продакшену, с доказательствами

Каждое утверждение ведёт на страницу, которая его подтверждает.

| Утверждение | Доказательство |
| --- | --- |
| Релизы проверяются на работоспособность, автоматически откатываются и фиксируются по образу | [Безопасность деплоя](../../docs/deploy-safety.md), [Отказоустойчивость](../../docs/resilience.md) |
| Резервные копии проверяются: есть проверки восстановления в тестовый ресурс | [Докажите, что ваши резервные копии работают](../../docs/prove-your-backups-work.md), [Резервные копии и хранилище](../../docs/backups-and-storage.md) |
| Каждое изменение попадает в аудит-лог с хеш-цепочкой, который можно проверять и экспортировать | [Аудит-лог](../../docs/audit-log.md) |
| Агенты узлов сами устанавливают соединение по mTLS, поэтому управляемым узлам не нужны входящие порты | [Архитектура](../../docs/architecture.md), [Несколько узлов](../../docs/multi-node.md) |
| Кодинг-агенты получают инструменты, ограниченные правами, и запись с подтверждением | [MCP](../../docs/mcp.md), [Набор инструментов](../../docs/mcp-tool-surface.md) |
| Расход памяти и время пробуждения измерены, а не обещаны | [Производительность](../../docs/performance.md), [Бенчмарки](../../docs/benchmarks.md) |
| Для каждой функции указана её зрелость | [Статус функций](../../docs/feature-status.md) |
| Проверено на реальных контейнерах, релизы подписаны | [CI](../../.github/workflows/ci.yml), [`test/e2e`](../../test/e2e), [Проверка релиза](../../docs/installing.md#verifying-release-binaries) |

Переходите с другой платформы? См. [Переход на Levelrail](../../docs/migrate-to-levelrail.md). Заметки об архитектуре: [Сравнение](../../docs/comparison.md).

**С чего начать:** [установите на Linux-сервер одной строкой](#установка), сначала [откройте живую демо](https://demo.levelrail.com) или пройдите [Первые 15 минут](../../docs/first-15-minutes.md). Переходите с Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel или Cloud Run? Каждой платформе посвящена [страница сравнения](../../docs/comparison.md): [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md), [CapRover](../../docs/caprover-alternative.md), [Kamal](../../docs/kamal-alternative.md), [Heroku](../../docs/heroku-alternative.md), [Railway](../../docs/railway-alternative.md), [Netlify](../../docs/netlify-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Cloud Run](../../docs/cloud-run-alternative.md).

v1.x, стабильная и готовая к продакшену. Levelrail работает с уже имеющимися у вас кластерами Kubernetes и облачными аккаунтами. Подтверждения по каждой функции см. в [статусе функций](../../docs/feature-status.md).

<p align="center"><sub>Levelrail это активно поддерживаемый продукт <a href="https://glinr.com">GLINR Studios</a> с частыми релизами. См. <a href="https://github.com/glincker/levelrail/releases">релизы</a> и <a href="../../CHANGELOG.md">список изменений</a>.</sub></p>

## Частые вопросы

### Это альтернатива Coolify, Dokku или Dokploy?

Они решают одну и ту же задачу: деплой приложений на ваши серверы. Levelrail это один Go-бинарник, плоскость управления которого в простое занимает 223 МБ (ВМ Ampere A1 с 1 vCPU, замер 2026-11-18), и в него входят базы данных (резервные копии и ветки), превью-окружения, агент для нескольких узлов и MCP-сервер. Сравнения бок о бок: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md).

### Может ли он заменить Heroku, Vercel, Netlify или Railway?

Для деплоя по git push, превью, HTTPS, откатов и баз данных на ваших собственных серверах: да. См. страницы про [Heroku](../../docs/heroku-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Netlify](../../docs/netlify-alternative.md) и [Railway](../../docs/railway-alternative.md), а также [Переход на Levelrail](../../docs/migrate-to-levelrail.md).

### На чём он работает?

На Linux (amd64 или arm64, systemd), с Docker или Podman для контейнеров. Он работает на чём угодно: от одного VPS до множества серверов в разных облаках и дата-центрах.

### Могут ли простаивающие приложения освобождать память?

Да. Включите для приложения [сон в простое](../../docs/sleep-when-idle.md), и оно будет останавливаться после периода без запросов, а затем просыпаться при следующем запросе.

### Можно ли пользоваться им, не открывая порты?

Да. Вставьте токен во встроенный [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md), и посетители будут попадать к вам через ваш аккаунт Cloudflare.

### Работает ли он с Kubernetes и облаками?

Он может использовать существующие кластеры Kubernetes как цели деплоя и создавать узлы в уже имеющихся у вас облачных аккаунтах. [Статус функций](../../docs/feature-status.md) показывает, в каком состоянии каждая функция.

## Сообщество

[Обсуждения](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Политика безопасности](../../.github/SECURITY.md)

Если Levelrail сэкономит вам выходные, [звезда](https://github.com/glincker/levelrail) поможет другим самохостерам его найти.

## История звёзд

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="График истории звёзд glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Участники

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Участники Levelrail" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## Лицензия

Apache 2.0, см. [LICENSE](../../LICENSE). Levelrail создаётся и поддерживается [GLINR Studios](https://glinr.com) (Gagan Singh, aka GDS K S), которые также делают [theSVG](https://thesvg.org). Мы рады вкладу в проект, см. [CONTRIBUTING](../../.github/CONTRIBUTING.md). Название и логотипы Levelrail являются товарными знаками GLINR Studios, и всё, что построено на этом коде, должно сохранять [NOTICE](../../NOTICE) и упоминать Levelrail, см. [TRADEMARK.md](../../TRADEMARK.md).
