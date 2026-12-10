<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:zh-Hans -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="GLINR Studios 出品的 Levelrail" height="72"></picture></a></p>
<h3>Levelrail：开源自托管 PaaS，Vercel 和 Coolify 的替代方案</h3>
<p><strong>在你自己的服务器上拥有自己的云：一次 git push 即可发布应用、数据库和 AI 工具。</strong><br>
开源 PaaS，提供 git push 部署、免费 HTTPS、托管数据库、预览环境、即时回滚和 660+ 个一键应用，全部来自一个空闲时占用 223 MB 内存的轻量级 Go 二进制文件。</p>
<p><code>brew install levelrail</code> &middot; <a href="#安装"><b>安装</b></a> &middot; <a href="https://demo.levelrail.com"><b>试用在线演示</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="GitHub 星标"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="总下载量"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Docker Hub 拉取量"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="许可证：Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="最新版本"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Homebrew formula"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="CI 状态"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="向 DeepWiki 提问"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="在线演示"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Reddit 上的 Levelrail"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Glama 上的 Levelrail MCP 服务器" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">官网</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">文档</a> &middot;
  <a href="#安装">安装</a> &middot;
  <a href="#快速开始">快速开始</a> &middot;
  <a href="#为什么选择-levelrail">为什么选择 Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">路线图</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">讨论区</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; 简体中文 &middot; <a href="README.es.md">Español</a> &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; <a href="README.de.md">Deutsch</a> &middot; <a href="README.fr.md">Français</a> &middot; <a href="README.ja.md">日本語</a> &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail：轻量级自托管部署平台。试用在线演示。" width="640"></picture></a>
</div>

> 本译文由 AI 生成，可能存在错误，欢迎指正：请参阅 [docs/i18n/README.md](README.md)。

## 仪表盘速览

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Levelrail 仪表盘导览：仪表盘、实时部署日志、数据库、分支、SQL 控制台和结构图" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Levelrail 仪表盘：所有应用尽在一屏" width="100%"></picture></a><br />
      <strong>所有应用尽在一屏</strong><br />健康状况、TLS、流量和错误一目了然。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Levelrail 仪表盘：从任何来源部署" width="100%"></picture></a><br />
      <strong>从任何来源部署</strong><br />仓库、模板、镜像或文件夹。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Levelrail 仪表盘：内置实时指标" width="100%"></picture></a><br />
      <strong>内置实时指标</strong><br />CPU、内存、网络和磁盘，并标注部署时间点。
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Levelrail 仪表盘：带 HTTPS 的域名" width="100%"></picture></a><br />
      <strong>带 HTTPS 的域名</strong><br />证书自动为你签发和续期。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Levelrail 仪表盘：查看每一个请求" width="100%"></picture></a><br />
      <strong>查看每一个请求</strong><br />实时检查状态、路径和耗时。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Levelrail 仪表盘：查询你的数据库" width="100%"></picture></a><br />
      <strong>查询你的数据库</strong><br />直接在浏览器中执行 SQL，并可保存查询。
    </td>
  </tr>
</table>

## 什么是 Levelrail？

<p align="center"><strong>Levelrail 是属于你自己的自托管平台，用于运行应用、数据库、AI 工具和域名。</strong><br />
把它安装到你的服务器上，执行 <code>git push</code> 或选择一个一键应用，它就能通过 HTTPS 上线。一个开源的 Go 二进制文件（Apache 2.0），可通过仪表盘、CLI、API、Terraform 或 MCP 操作。</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-zh-Hans-dark.svg"><img src="../../docs/assets/readme-stats-zh-Hans-light.svg" alt="660+ 个一键应用、13 种数据库引擎、259 个 MCP 工具、空闲时 223 MB 内存、1.2 秒从休眠中唤醒、每席位 $0" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>从 git 部署</strong></a><br />
      推送到 GitHub、GitLab、Bitbucket 或 Gitea。支持预览和一步回滚。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>数据库</strong></a><br />
      Postgres、MySQL、Redis、MongoDB 等，带备份和恢复演练。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>AI</strong></a><br />
      一键部署 Ollama 和 n8n。Claude Code、Cursor 等通过 MCP 进行部署。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>域名与 HTTPS</strong></a><br />
      通配符证书，DNS 支持 Cloudflare、Route 53 或 Google Cloud。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>任意服务器，任意云</strong></a><br />
      AWS、Azure、Google Cloud、Hetzner、你自己的机器或 Kubernetes。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>监控与安全</strong></a><br />
      指标、日志和告警。passkey、OIDC、IAM 和审计日志。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>正在从其他平台迁移？</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#安装">一条命令完成安装</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">试用在线演示</a></p>

<details>
<summary><strong>Levelrail 简介：复制粘贴，或交给你的 AI</strong></summary>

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

## 等等，它连这个也能做？

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="带数据脱敏规则的 Postgres 数据库分支" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>每个拉取请求一份数据库副本</h3>
      <p>为你的 Postgres 创建分支，对邮箱和姓名脱敏，用形态真实的数据做测试，用完即丢。</p>
      <a href="../../docs/managing-databases.md">查看数据库分支</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>推送，看着它上线，一键回滚</h3>
      <p>每一步都有计时，密钥会被扫描，最后一个可用镜像保持固定以便回滚。</p>
      <a href="../../docs/deploy-safety.md">查看安全部署</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="部署日志显示应用在 39 秒内上线，并带有回滚按钮" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="数据库表及其关系的可视化结构图" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>你的数据库，有图可看、可直接查询</h3>
      <p>结构图和 SQL 编辑器就在同一个仪表盘里，无需安装额外工具。</p>
      <a href="../../docs/managing-databases.md">查看数据库工具</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#安装">装到你的服务器上</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">先在在线演示里随便点点</a></p>

## 安装

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> 服务器（Linux amd64 或 arm64，systemd）

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

请以可以使用 `sudo` 的用户身份运行。脚本会先保存到磁盘，方便你阅读；如果系统中已有 Docker 或 Podman，就直接使用（仅当两者都没有时才安装 Docker），并打印出管理员账号的设置链接。重复运行是安全的，`sudo sh install.sh check` 可以在不做任何改动的情况下进行预演。

### CLI（你的笔记本电脑或 CI）

| | 渠道 | 命令 | 下载 |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [formula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [软件包](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>脚本 | `sh install-cli.sh`（复制下方命令） | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64)、[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1`（复制下方命令） | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform、OpenTofu、Docker、软件包和桌面应用</strong></summary>

### 基础设施即代码

| | 工具 | 来源 | Registry |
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

### 镜像、软件包和桌面应用

| | 渠道 | 你能得到什么 | 下载 |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | 服务器和 agent 镜像（[运行命令](../../docs/docker.md)） | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail)、[Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian、Ubuntu | 节点 agent `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora、RHEL | 节点 agent `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | CLI PKGBUILD | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | CLI flake | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>桌面应用 | 适用于 Apple 芯片 Mac 的应用 | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>镜像、软件包和桌面应用的可复制粘贴命令</summary>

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

所有二进制文件、脚本和 `checksums.txt` 都在[最新版本](https://github.com/glincker/levelrail/releases/latest)中。若想先校验下载内容，请见下文。

<details>
<summary>进阶：先用 checksums.txt 校验安装程序</summary>

分三个独立步骤下载、校验和运行，不通过管道传给 shell。

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

在 macOS 上请用 `shasum -a 256 -c -` 代替 `sha256sum -c -`。`checksums.txt` 使用 cosign keyless 签名（`checksums.txt.sigstore.json` 与它放在一起）。如何检查签名参见[安装](../../docs/installing.md#verifying-release-binaries)。

</details>

## 快速开始

你需要一台带有 systemd 且拥有 root 权限的 Linux 服务器（amd64 或 arm64）。Levelrail 在容器中运行应用：安装程序会使用主机上已有的 Docker 或 Podman，仅当两者都找不到时才安装 Docker。请开放 80 和 443 端口。请先用[安装](#安装)中的任一方式完成安装。

1. 打开安装程序打印出的设置链接并设置密码，这样就创建了管理员账号。
2. 在仪表盘中，从**连接你的 CLI** 卡片复制登录命令并运行（形如 `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`）。
3. 部署你的第一个应用：

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

如果出现故障，请运行 `levelrail-cli doctor`，并参阅[安装](../../docs/installing.md#troubleshooting)。下一步：[前 15 分钟](../../docs/first-15-minutes.md)。仅需 CLI：`brew install levelrail` 或 `npx levelrail-cli --help`。

想先看看效果？[试用在线演示](https://demo.levelrail.com)，这是一个使用虚构数据的托管只读仪表盘演示（[运行方式](../../docs/run-a-read-only-demo.md)）。

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## 让编码 agent 替你发布

适用于任何 MCP 客户端。选择你的客户端：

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

259 个 [MCP 工具](../../docs/mcp.md)，按令牌的能力限定范围，写入操作需确认，并有审计。用 `npx skills add https://github.com/glincker/levelrail --skill levelrail` 添加该 skill，然后让你的 agent 部署你的仓库。若要借助 agent 安装，请把下面这段粘贴到 Claude Code、Cursor 或任何能在你的服务器上运行 shell 命令的 agent 中：

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## 为什么选择 Levelrail？

**一次安装，代替多种工具。**自己把应用放到网上，通常要分别搭建用于构建、获取网址和 HTTPS、运行数据库、做备份以及排查问题的工具，然后让每一个都保持更新。Levelrail 替你完成这一切。推送代码，它就在你自己的服务器上线，不按用户或应用收费。

<details>
<summary><b>全部内置功能：git 部署、数据库、AI、域名、访问控制、云等</b></summary>

| 内置功能 | 对你意味着什么 | 适配 |
| --- | --- | --- |
| **[Git push 部署](../../docs/deploying-apps.md)** | Dockerfile、Compose 或 Railpack 构建、经健康检查的发布、回滚、金丝雀发布，以及每个拉取请求一个预览 URL | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[数据库与备份](../../docs/managing-databases.md)** | 13 种引擎、定时备份、恢复演练，以及每个拉取请求一个数据库分支 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ 个一键应用](../../docs/template-catalog.md)** | 无需编写 Compose 文件即可自托管 AI、分析、CMS、监控和开发者工具 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[为 AI 做好准备](../../docs/cli-reference.md)** | 259 个 MCP 工具，让编码 agent 在你的权限规则下部署和调试 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[passkey 与访问控制](../../docs/identity-and-access.md)** | passkey、TOTP、OAuth 和 OIDC、团队、IAM 策略、部署审批和哈希链审计日志 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[域名与边缘](../../docs/domains-and-ingress.md)** | 自动证书（含通配符）、防火墙、机器人名单、重定向和按域名设置的响应头 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[无需开放端口](../../docs/cloudflare-tunnel.md)** | 粘贴一个令牌即可通过 Cloudflare Tunnel 对外发布 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[任意云，多台服务器](../../docs/node-provisioning.md)** | 在 6 家云上创建节点，或加入任意 Linux 主机。agent 通过 mTLS 主动向外连接，即使位于 NAT 之后也可以 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[可观测性](../../docs/observability.md)** | 指标、日志搜索、可用性监控、告警、OTLP 接入和状态页，无需另外搭建一套系统 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[空闲时休眠](../../docs/sleep-when-idle.md)** | 空闲的应用不占用内存和 CPU，并在下一个请求到来时唤醒 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[轻量控制平面](../../docs/performance.md)** | 一个带 SQLite 的 Go 二进制文件，空闲时占用 223 MB，把内存留给你的应用 | CLI、HTTP API、Terraform、OpenTofu |
| **[轻松迁入](../../docs/migrate-to-levelrail.md)** | 针对你现在所用平台的导入工具和指南，并有[逐项对比](../../docs/comparison.md) | Coolify、Heroku、Vercel 等 |
| **只有一个版本** | Apache 2.0，没有付费档位，也不按席位收费 | |

</details>

各领域的成熟度参见[功能状态](../../docs/feature-status.md)。

<details>
<summary>全部部署功能</summary>

- 通过 Git push 或 webhook 从 GitHub、GitLab、Bitbucket、Gitea 和 Forgejo 部署。参见 [Git 集成](../../docs/git-integrations.md)和 [Git push 部署](../../docs/git-push-deploy.md)。
- Dockerfile、Compose 和 Railpack 构建，带构建队列。参见[构建中心](../../docs/build-center.md)。
- 以就绪检查为门控的发布和一步回滚。参见[零停机部署](../../docs/zero-downtime-deploys.md)和[回滚](../../docs/rollback.md)。
- 金丝雀发布和分流测试。参见[金丝雀部署](../../docs/canary-deploys.md)和[分流测试](../../docs/split-testing.md)。
- GitHub、GitLab 和 Bitbucket 上每个拉取请求一个预览环境。参见[部署预览](../../docs/deploy-previews.md)。
- 部署审批和部署冻结。参见[部署安全](../../docs/deploy-safety.md)。
- 使用 Node、Python 或 Go 的函数。参见[函数](../../docs/functions.md)。
</details>
<details>
<summary>全部模板详情</summary>

- 22 个分类中共 660+ 个目录条目。
- 346 个条目有真实引擎上的运行记录。
- 228 个条目标记为预览：可以安装，但尚无运行记录。
</details>
<details>
<summary>全部边缘功能</summary>

- 内嵌入口，通过 HTTP-01 和 DNS-01 通配符自动签发 TLS 证书。
- 按域名设置的响应头、转发器、地理规则、缓存和重定向。参见[域名流量控制](../../docs/domain-traffic-controls.md)。
- 防火墙规则、IP 名单、浏览器验证、机器人名单和攻击模式。参见[防火墙](../../docs/firewall.md)。
- 按应用的速率限制和拒绝名单。参见[滥用防御](../../docs/abuse-defense.md)。
- 跨副本的轮询负载均衡。参见[负载均衡](../../docs/load-balancing.md)。
- 私有网络和 WireGuard 网格。参见[多节点](../../docs/multi-node.md)。
</details>
<details>
<summary>全部节点与云功能</summary>

- 在 Hetzner、DigitalOcean、AWS、Azure、GCP 或 Oracle Cloud 上创建节点。
- 通过 mTLS 使用一次性令牌加入任意 Linux 主机。参见[随处添加节点](../../docs/add-node-anywhere.md)。
- Cloudflare 和 Route53 上的 DNS，ECR、Artifact Registry 和 ACR 上的镜像仓库。各云的状态参见[云集成](../../docs/cloud-integrations.md)。
- 可与你已有的集群和云账户配合使用：连接已有的 Kubernetes 集群并部署到其中，默认关闭。参见 [Kubernetes 集群](../../docs/kubernetes-clusters.md)。
</details>
<details>
<summary>全部数据与备份功能</summary>

- 代码中有 13 种数据库引擎，其中 9 种已通过实机验证，4 种（Meilisearch、Qdrant、Typesense、Memcached）已实现但尚未通过实机验证。
- 备份到 S3 兼容存储、R2 或本地目标。参见[备份与存储](../../docs/backups-and-storage.md)。
- 用恢复演练证明备份可用。参见[证明你的备份可用](../../docs/prove-your-backups-work.md)。
- Postgres 时间点恢复。
</details>
<details>
<summary>全部可观测性功能</summary>

- 内置指标、日志搜索和日志归档。参见[日志浏览器](../../docs/log-explorer.md)和[日志归档](../../docs/log-archive.md)。
- OTLP 接入。参见 [OTLP 接入](../../docs/otlp-ingest.md)。
- 公开状态页。参见[状态页](../../docs/status-page.md)。
- 部署链路追踪和流量导出。参见[部署链路追踪](../../docs/deploy-trace.md)和[流量导出](../../docs/traffic-export.md)。
- 告警可发送到 18 种通知渠道。参见[告警](../../docs/alerts.md)。
- HTTP、TCP、心跳和 TLS 可用性监控。参见[监控](../../docs/monitors.md)。
</details>
<details>
<summary>全部安全与访问功能</summary>

- 密码、passkey 和 TOTP。
- 支持 20 个提供商的 OAuth 登录以及通用 OIDC。参见 [OIDC](../../docs/sso-oidc.md)。
- SAML 和 SCIM。参见 [SAML 和 SCIM](../../docs/sso-saml.md)。
- IAM 策略和团队。参见[团队与角色](../../docs/teams-and-roles.md)。
- 哈希链审计日志。参见[审计日志](../../docs/audit-log.md)。
- 加密的密钥。参见[环境与密钥](../../docs/environment-and-secrets.md)。
- 签名发布。参见[验证发布版本](../../docs/verify-a-release.md)。
</details>
<details>
<summary>全部自动化功能</summary>

- `levelrail-cli` 和 HTTP API。参见 [API 参考](../../docs/api-reference.md)。
- Terraform 和 OpenTofu provider。参见 [Terraform provider](../../docs/terraform-provider.md)、[Terraform registry](https://registry.terraform.io/providers/glincker/levelrail/latest) 和 [OpenTofu registry](https://search.opentofu.org/provider/glincker/levelrail/latest)。
- YAML 平台即代码。参见[平台即代码](../../docs/platform-as-code.md)。
- CI 流水线。参见[流水线](../../docs/pipelines.md)。
- 11 个按应用的集成：Sentry、PostHog、GlitchTip、OneUptime、Plausible、Datadog、Axiom、Better Stack、LogSnag、Bugsnag 和 New Relic。参见[告警](../../docs/alerts.md)。
- 用于通知渠道的签名插件。参见[插件](../../docs/plugins.md)。
- 面向编码 agent 的 259 个 MCP 工具。参见 [MCP](../../docs/mcp.md) 和[工具面](../../docs/mcp-tool-surface.md)。
- 带邮箱和 DNS 记录的邮件服务器模板。参见[邮件模板](../../docs/mail-template.md)。
</details>

全部功能及成熟度标签：[docs/features.md](../../docs/features.md)。

为开发者、初创公司、代理机构、平台团队和家庭实验室而建：从一台 VPS 到跨云、跨数据中心的多台服务器，使用同一个二进制文件、CLI 和 API。

<details>
<summary><b>你可以在哪里使用：仪表盘、CLI、API、Terraform、MCP、移动端和 Mac</b></summary>

| 入口 | 开始 | 文档 |
| --- | --- | --- |
| Web 仪表盘 | 打开安装程序打印出的设置链接 | [前 15 分钟](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`、`npx levelrail-cli --help` 或 `npm install --global levelrail-cli` | [安装](../../docs/installing.md) |
| HTTP API | Bearer 令牌，`/api/v1` | [API 参考](../../docs/api-reference.md) |
| Terraform 和 OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Terraform provider](../../docs/terraform-provider.md) |
| MCP 和编码 agent | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 个工具 | [MCP](../../docs/mcp.md) |
| 移动端 API | 在设置的 Beta 功能中启用 | [移动端 API](../../docs/mobile-api.md) |
| Mac 上的桌面运行时 | 在你的 Mac 上运行私有 Linux 虚拟机 | [桌面运行时](../../docs/desktop-runtime.md) |

</details>

## 可用于生产环境，并有佐证

每项声明都链接到支撑它的页面。

| 声明 | 证据 |
| --- | --- |
| 发布版本经过健康检查、自动回滚，并按镜像固定 | [部署安全](../../docs/deploy-safety.md)、[韧性](../../docs/resilience.md) |
| 备份经过验证，并可在临时资源中做恢复演练 | [证明你的备份可用](../../docs/prove-your-backups-work.md)、[备份与存储](../../docs/backups-and-storage.md) |
| 每项变更都记入可验证、可导出的哈希链审计日志 | [审计日志](../../docs/audit-log.md) |
| 节点 agent 通过 mTLS 主动向外连接，受管节点无需开放入站端口 | [架构](../../docs/architecture.md)、[多节点](../../docs/multi-node.md) |
| 编码 agent 获得按能力限定范围的工具，写入需确认 | [MCP](../../docs/mcp.md)、[工具面](../../docs/mcp-tool-surface.md) |
| 内存占用和唤醒时间是实测值，而非承诺 | [性能](../../docs/performance.md)、[基准测试](../../docs/benchmarks.md) |
| 每个功能都标明成熟度 | [功能状态](../../docs/feature-status.md) |
| 在真实容器上测试，并提供签名发布 | [CI](../../.github/workflows/ci.yml)、[`test/e2e`](../../test/e2e)、[验证发布版本](../../docs/installing.md#verifying-release-binaries) |

从其他平台迁移：[迁移到 Levelrail](../../docs/migrate-to-levelrail.md)。架构说明：[对比](../../docs/comparison.md)。

**开始使用：**[用一行命令安装到 Linux 服务器](#安装)，或先[试用在线演示](https://demo.levelrail.com)，也可以按照[前 15 分钟](../../docs/first-15-minutes.md)操作。正在使用 Coolify、Dokku、Dokploy、CapRover、Kamal、Heroku、Railway、Netlify、Vercel 或 Cloud Run？[逐项对比页面](../../docs/comparison.md)涵盖了每一个：[Coolify](../../docs/coolify-alternative.md)、[Dokku](../../docs/dokku-alternative.md)、[Dokploy](../../docs/dokploy-alternative.md)、[CapRover](../../docs/caprover-alternative.md)、[Kamal](../../docs/kamal-alternative.md)、[Heroku](../../docs/heroku-alternative.md)、[Railway](../../docs/railway-alternative.md)、[Netlify](../../docs/netlify-alternative.md)、[Vercel](../../docs/vercel-alternative.md)、[Cloud Run](../../docs/cloud-run-alternative.md)。

v1.x，稳定且可用于生产环境。Levelrail 可与你已有的 Kubernetes 集群和云账户配合使用。每个功能背后的依据参见[功能状态](../../docs/feature-status.md)。

<p align="center"><sub>Levelrail 是 <a href="https://glinr.com">GLINR Studios</a> 积极维护的产品，发布频繁。参见<a href="https://github.com/glincker/levelrail/releases">发布版本</a>和<a href="../../CHANGELOG.md">更新日志</a>。</sub></p>

## 常见问题

### 它能替代 Coolify、Dokku 或 Dokploy 吗？

它们解决的是同一个问题：把应用部署到你自己的服务器上。Levelrail 是单个 Go 二进制文件，其控制平面空闲时占用 223 MB（1 vCPU 的 Ampere A1 虚拟机，2026-11-18 实测），并自带数据库（备份和分支）、预览环境、多节点 agent 和一个 MCP 服务器。逐项对比：[Coolify](../../docs/coolify-alternative.md)、[Dokku](../../docs/dokku-alternative.md)、[Dokploy](../../docs/dokploy-alternative.md)。

### 它能替代 Heroku、Vercel、Netlify 或 Railway 吗？

如果你需要的是在自己服务器上实现 git push 部署、预览、HTTPS、回滚和数据库，那么可以。参见 [Heroku](../../docs/heroku-alternative.md)、[Vercel](../../docs/vercel-alternative.md)、[Netlify](../../docs/netlify-alternative.md) 和 [Railway](../../docs/railway-alternative.md) 页面，以及[迁移到 Levelrail](../../docs/migrate-to-levelrail.md)。

### 它可以运行在什么上面？

Linux（amd64 或 arm64，systemd），使用 Docker 或 Podman 运行容器。从一台 VPS 到跨云、跨数据中心的多台服务器都可以运行。

### 空闲的应用能释放内存吗？

可以。为应用开启[空闲时休眠](../../docs/sleep-when-idle.md)，它会在一段静默期后停止，并在下一个请求到来时唤醒。

### 不开放端口也能使用吗？

可以。把令牌粘贴到内置的 [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) 中，访问者就能通过你的 Cloudflare 账户访问到你。

### 它能与 Kubernetes 和云配合使用吗？

它可以把已有的 Kubernetes 集群用作部署目标，并在你已有的云账户上创建节点。每个功能的现状参见[功能状态](../../docs/feature-status.md)。

## 社区

[讨论区](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [安全策略](../../.github/SECURITY.md)

如果 Levelrail 帮你省下了一个周末，点一个[星](https://github.com/glincker/levelrail)能帮助其他自托管用户发现它。

## 星标历史

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="glincker/levelrail 的星标历史图表" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## 贡献者

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Levelrail 贡献者" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## 许可证

Apache 2.0，参见 [LICENSE](../../LICENSE)。Levelrail 由 [GLINR Studios](https://glinr.com)（Gagan Singh，又名 GDS K S）构建和维护，他们也是 [theSVG](https://thesvg.org) 的作者。欢迎贡献，参见 [CONTRIBUTING](../../.github/CONTRIBUTING.md)。Levelrail 名称和标志是 GLINR Studios 的商标，任何基于本代码构建的产品都必须保留 [NOTICE](../../NOTICE) 并注明 Levelrail，参见 [TRADEMARK.md](../../TRADEMARK.md)。
