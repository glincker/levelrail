<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:ja -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail by GLINR Studios" height="72"></picture></a></p>
<h3>Levelrail：オープンソースのセルフホスト型 PaaS、Vercel と Coolify の代替</h3>
<p><strong>自分のサーバー上に、自分だけのクラウドを。アプリ、データベース、AI ツールを git push 一回で公開できます。</strong><br>
git push デプロイ、無料の HTTPS、マネージドデータベース、プレビュー環境、即時ロールバック、660+ のワンクリックアプリを備えたオープンソースの PaaS です。アイドル時の RAM 使用量が 223 MB の軽量な Go 製単一バイナリで動きます。</p>
<p><code>brew install levelrail</code> &middot; <a href="#インストール"><b>インストール</b></a> &middot; <a href="https://demo.levelrail.com"><b>ライブデモを試す</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="GitHub スター数"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="総ダウンロード数"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Docker Hub のプル数"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="ライセンス：Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="最新リリース"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Homebrew formula"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="CI の状態"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="DeepWiki に質問"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="ライブデモ"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Reddit の Levelrail"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Glama の Levelrail MCP サーバー" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Web サイト</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">ドキュメント</a> &middot;
  <a href="#インストール">インストール</a> &middot;
  <a href="#クイックスタート">クイックスタート</a> &middot;
  <a href="#levelrail-の特長">Levelrail の特長</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">ロードマップ</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">ディスカッション</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; <a href="README.es.md">Español</a> &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; <a href="README.de.md">Deutsch</a> &middot; <a href="README.fr.md">Français</a> &middot; 日本語 &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail：軽量なセルフホスト型デプロイプラットフォーム。ライブデモを試せます。" width="640"></picture></a>
</div>

> この翻訳は AI によって生成されており、誤りが含まれている可能性があります。修正を歓迎します：[docs/i18n/README.md](README.md) を参照してください。

## ダッシュボードをひと目で

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Levelrail ダッシュボードのツアー：ダッシュボード、ライブデプロイログ、データベース、ブランチ、SQL コンソール、スキーママップ" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Levelrail ダッシュボード：すべてのアプリを 1 画面に" width="100%"></picture></a><br />
      <strong>すべてのアプリを 1 画面に</strong><br />ヘルス、TLS、トラフィック、エラーをひと目で確認。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Levelrail ダッシュボード：どこからでもデプロイ" width="100%"></picture></a><br />
      <strong>どこからでもデプロイ</strong><br />リポジトリ、テンプレート、イメージ、フォルダーから。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Levelrail ダッシュボード：ライブメトリクスを標準搭載" width="100%"></picture></a><br />
      <strong>ライブメトリクスを標準搭載</strong><br />CPU、メモリ、ネットワーク、ディスクを、デプロイの印付きで表示。
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Levelrail ダッシュボード：HTTPS 対応のドメイン" width="100%"></picture></a><br />
      <strong>HTTPS 対応のドメイン</strong><br />証明書の発行と更新は自動です。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Levelrail ダッシュボード：すべてのリクエストを確認" width="100%"></picture></a><br />
      <strong>すべてのリクエストを確認</strong><br />ステータス、パス、処理時間をリアルタイムで調査。
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Levelrail ダッシュボード：データベースにクエリ" width="100%"></picture></a><br />
      <strong>データベースにクエリ</strong><br />保存済みクエリが使える SQL を、ブラウザー上で。
    </td>
  </tr>
</table>

## Levelrail とは

<p align="center"><strong>Levelrail は、アプリ、データベース、AI ツール、ドメインのための、あなた自身のセルフホスティングプラットフォームです。</strong><br />
サーバーにインストールし、<code>git push</code> するかワンクリックアプリを選ぶだけで、HTTPS で公開されます。オープンソースの Go 製単一バイナリ（Apache 2.0）を、ダッシュボード、CLI、API、Terraform、MCP から操作できます。</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-ja-dark.svg"><img src="../../docs/assets/readme-stats-ja-light.svg" alt="660+ のワンクリックアプリ、13 のデータベースエンジン、259 の MCP ツール、アイドル時 223 MB の RAM、スリープから 1.2 秒で復帰、1 ユーザーあたり $0" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>git からデプロイ</strong></a><br />
      GitHub、GitLab、Bitbucket、Gitea に push。プレビューとワンステップのロールバック。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>データベース</strong></a><br />
      Postgres、MySQL、Redis、MongoDB など。バックアップとリストアの訓練付き。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>AI</strong></a><br />
      Ollama と n8n をワンクリックで。Claude Code、Cursor などが MCP 経由でデプロイします。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>ドメインと HTTPS</strong></a><br />
      ワイルドカード証明書と、Cloudflare、Route 53、Google Cloud の DNS。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>どんなサーバーでも、どのクラウドでも</strong></a><br />
      AWS、Azure、Google Cloud、Hetzner、手元のマシン、Kubernetes。<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>監視と保護</strong></a><br />
      メトリクス、ログ、アラート。パスキー、OIDC、IAM、監査ログ。<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>他のプラットフォームから移行しますか？</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#インストール">コマンド 1 つでインストール</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">ライブデモを試す</a></p>

<details>
<summary><strong>Levelrail の概要：コピーして貼り付けるか、お使いの AI に渡してください</strong></summary>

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

## そんなこともできるの？

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="データマスキングルール付きの Postgres データベースブランチ" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>プルリクエストごとにデータベースのコピーを</h3>
      <p>Postgres をブランチし、メールアドレスや名前をマスクして、実データに近い形のデータでテストしたら、破棄できます。</p>
      <a href="../../docs/managing-databases.md">データベースブランチを見る</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>push して公開を見守り、ワンクリックでロールバック</h3>
      <p>すべてのステップの時間が計測され、シークレットはスキャンされ、最後に正常だったイメージはロールバック用に固定されます。</p>
      <a href="../../docs/deploy-safety.md">安全なデプロイを見る</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="アプリが 39 秒で公開されたことと、ロールバックボタンを表示するデプロイログ" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="データベースのテーブルとリレーションを可視化したマップ" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>データベースをマップ表示して、クエリも実行</h3>
      <p>スキーママップと SQL エディターを同じダッシュボードに搭載。追加のツールをインストールする必要はありません。</p>
      <a href="../../docs/managing-databases.md">データベースツールを見る</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#インストール">自分のサーバーに導入する</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">まずはライブデモを触ってみる</a></p>

## インストール

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> サーバー（Linux amd64 または arm64、systemd）

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

`sudo` を使えるユーザーで実行してください。内容を確認できるように、スクリプトはまずディスクに保存されます。Docker または Podman があればそれを使い（どちらもない場合にのみ Docker をインストールします）、管理者アカウント用のセットアップリンクを表示します。再実行しても安全で、`sudo sh install.sh check` を使うと何も変更せずに事前確認できます。

### CLI（手元のノート PC または CI）

| | チャンネル | コマンド | ダウンロード |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [formula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [package](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>スクリプト | `sh install-cli.sh`（下からコピー） | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64)、[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1`（下からコピー） | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform、OpenTofu、Docker、パッケージ、デスクトップ</strong></summary>

### Infrastructure as Code

| | ツール | ソース | レジストリ |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [Terraform レジストリ](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [OpenTofu レジストリ](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### イメージ、パッケージ、デスクトップ

| | チャンネル | 内容 | ダウンロード |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | サーバーとエージェントのイメージ（[実行コマンド](../../docs/docker.md)） | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail)、[Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian、Ubuntu | ノードエージェントの `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora、RHEL | ノードエージェントの `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm)、[arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | CLI の PKGBUILD | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | CLI の flake | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>デスクトップ | Apple シリコン搭載 Mac 向けアプリ | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>イメージ、パッケージ、デスクトップ用のコピー＆ペーストコマンド</summary>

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

すべてのバイナリ、スクリプト、`checksums.txt` は[最新リリース](https://github.com/glincker/levelrail/releases/latest)にあります。ダウンロードしたファイルを先に確認するには、以下を参照してください。

<details>
<summary>上級者向け：先にインストーラーを checksums.txt で検証する</summary>

シェルにパイプせず、ダウンロード、検証、実行を 3 つの別々の手順で行います。

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

macOS では `sha256sum -c -` の代わりに `shasum -a 256 -c -` を使います。`checksums.txt` は cosign のキーレス方式で署名されています（`checksums.txt.sigstore.json` が同じ場所にあります）。署名の確認方法は[インストール](../../docs/installing.md#verifying-release-binaries)を参照してください。

</details>

## クイックスタート

systemd と root 権限を持つ Linux サーバー（amd64 または arm64）が必要です。Levelrail はアプリをコンテナで実行します。インストーラーはホストにすでにある Docker または Podman を使い、どちらも見つからない場合にのみ Docker をインストールします。ポート 80 と 443 を開けてください。先に[インストール](#インストール)のいずれかの方法でインストールしてください。

1. インストーラーが表示するセットアップリンクを開き、パスワードを設定します。これで管理者アカウントが作成されます。
2. ダッシュボードの **CLI を接続する** カードからログイン用の行をコピーして実行します（`levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23` のような形です）。
3. 最初のアプリをデプロイします。

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

うまくいかない場合は `levelrail-cli doctor` を実行し、[インストール](../../docs/installing.md#troubleshooting)を参照してください。次に読むもの：[最初の 15 分](../../docs/first-15-minutes.md)。CLI だけを使う場合：`brew install levelrail` または `npx levelrail-cli --help`。

まず見てみたい場合は、[ライブデモを試す](https://demo.levelrail.com)をご利用ください。架空のデータを使った、ダッシュボードの読み取り専用のホスト型デモです（[動作の仕組み](../../docs/run-a-read-only-demo.md)）。

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## コーディングエージェントに出荷を任せる

どの MCP クライアントでも使えます。お使いのものを選んでください。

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

259 の [MCP ツール](../../docs/mcp.md)は、トークンの権限にスコープが限定され、書き込みは確認が必須で、監査されます。`npx skills add https://github.com/glincker/levelrail --skill levelrail` でスキルを追加し、エージェントにリポジトリのデプロイを頼んでください。エージェントでインストールするには、サーバー上でシェルコマンドを実行できる Claude Code、Cursor などのエージェントに、次の内容を貼り付けます。

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Levelrail の特長

**多くのツールの代わりに、インストールは 1 回。** アプリを自分で公開するには、たいていビルド、Web アドレスと HTTPS の取得、データベースの運用、バックアップ、問題の監視のためのツールを別々に用意し、そのすべてを更新し続ける必要があります。Levelrail はそのすべてを引き受けます。コードを push すれば、自分のサーバー上で公開されます。ユーザー単位やアプリ単位の課金はありません。

<details>
<summary><b>標準搭載の機能一覧：git デプロイ、データベース、AI、ドメイン、アクセス制御、クラウドなど</b></summary>

| 組み込み機能 | あなたにとっての意味 | 連携先 |
| --- | --- | --- |
| **[Git push デプロイ](../../docs/deploying-apps.md)** | Dockerfile、Compose、Railpack ビルド、ヘルスチェック付きのリリース、ロールバック、カナリア、プルリクエストごとのプレビュー URL | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[データベースとバックアップ](../../docs/managing-databases.md)** | 13 のエンジン、スケジュールバックアップ、リストアの訓練、プルリクエストごとのデータベースブランチ | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ のワンクリックアプリ](../../docs/template-catalog.md)** | Compose ファイルを書かずに、AI、分析、CMS、監視、開発者ツールをセルフホスト | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[AI 対応](../../docs/cli-reference.md)** | 259 の MCP ツールにより、コーディングエージェントがあなたの権限ルールの下でデプロイとデバッグを実行 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[パスキーとアクセス制御](../../docs/identity-and-access.md)** | パスキー、TOTP、OAuth と OIDC、チーム、IAM ポリシー、デプロイの承認、ハッシュチェーン式の監査ログ | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[ドメインとエッジ](../../docs/domains-and-ingress.md)** | ワイルドカードを含む自動証明書、ファイアウォール、ボットリスト、リダイレクト、ドメインごとのヘッダー | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[ポート開放不要](../../docs/cloudflare-tunnel.md)** | トークンを貼り付けるだけで Cloudflare Tunnel 経由で公開 | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[どのクラウドでも、複数サーバー](../../docs/node-provisioning.md)** | 6 つのクラウドでノードを作成するか、任意の Linux ホストを参加させます。エージェントは NAT の内側からでも mTLS で外向きに接続します | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[オブザーバビリティ](../../docs/observability.md)** | 別のスタックなしで、メトリクス、ログ検索、稼働監視、アラート、OTLP 取り込み、ステータスページ | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[アイドル時はスリープ](../../docs/sleep-when-idle.md)** | アイドル状態のアプリはメモリも CPU も使わず、次のリクエストで復帰します | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[軽量なコントロールプレーン](../../docs/performance.md)** | SQLite を使う単一の Go バイナリで、アイドル時は 223 MB。メモリはアプリに回せます | CLI、HTTP API、Terraform、OpenTofu |
| **[簡単に移行](../../docs/migrate-to-levelrail.md)** | 現在使っているプラットフォーム向けのインポーターとガイド、[並べて比較](../../docs/comparison.md) | Coolify、Heroku、Vercel など |
| **単一エディション** | Apache 2.0。有料プランもユーザー単位の課金もありません | |

</details>

各分野の成熟度は[機能ステータス](../../docs/feature-status.md)を参照してください。

<details>
<summary>デプロイ機能の一覧</summary>

- GitHub、GitLab、Bitbucket、Gitea、Forgejo からの Git push または Webhook によるデプロイ。[Git 連携](../../docs/git-integrations.md)と [Git push デプロイ](../../docs/git-push-deploy.md)を参照してください。
- ビルドキュー付きの Dockerfile、Compose、Railpack ビルド。[Build Center](../../docs/build-center.md)を参照してください。
- 準備完了ゲート付きのロールアウトと、ワンステップのロールバック。[ゼロダウンタイムデプロイ](../../docs/zero-downtime-deploys.md)と[ロールバック](../../docs/rollback.md)を参照してください。
- カナリアとスプリットテスト。[カナリアデプロイ](../../docs/canary-deploys.md)と[スプリットテスト](../../docs/split-testing.md)を参照してください。
- GitHub、GitLab、Bitbucket でのプルリクエストごとのプレビュー環境。[デプロイプレビュー](../../docs/deploy-previews.md)を参照してください。
- デプロイの承認とデプロイのフリーズ。[デプロイの安全性](../../docs/deploy-safety.md)を参照してください。
- Node、Python、Go の関数。[関数](../../docs/functions.md)を参照してください。
</details>
<details>
<summary>テンプレートの詳細</summary>

- 22 カテゴリに 660+ のカタログエントリ。
- 346 件のエントリに、実エンジンでの実行記録があります。
- 228 件のエントリはプレビューとしてマークされています：インストールは可能ですが、実行記録はまだありません。
</details>
<details>
<summary>エッジ機能の一覧</summary>

- HTTP-01 と DNS-01 ワイルドカードによる自動 TLS を備えた組み込みイングレス。
- ドメインごとのヘッダー、フォワーダー、地域ルール、キャッシュ、リダイレクト。[ドメインのトラフィック制御](../../docs/domain-traffic-controls.md)を参照してください。
- ファイアウォールルール、IP リスト、ブラウザーチャレンジ、ボットリスト、アタックモード。[ファイアウォール](../../docs/firewall.md)を参照してください。
- アプリごとのレート制限と拒否リスト。[不正利用対策](../../docs/abuse-defense.md)を参照してください。
- レプリカ間のラウンドロビン負荷分散。[ロードバランシング](../../docs/load-balancing.md)を参照してください。
- プライベートネットワークと WireGuard メッシュ。[マルチノード](../../docs/multi-node.md)を参照してください。
</details>
<details>
<summary>ノードとクラウド機能の一覧</summary>

- Hetzner、DigitalOcean、AWS、Azure、GCP、Oracle Cloud でのノードのプロビジョニング。
- mTLS 経由で、1 回限りのトークンを使って任意の Linux ホストを参加させます。[どこにでもノードを追加](../../docs/add-node-anywhere.md)を参照してください。
- Cloudflare と Route53 の DNS、ECR、Artifact Registry、ACR のイメージレジストリ。クラウドごとのステータスは[クラウド連携](../../docs/cloud-integrations.md)を参照してください。
- すでにお持ちのクラスターやクラウドアカウントと連携：既存の Kubernetes クラスターを接続してデプロイできます。デフォルトでは無効です。[Kubernetes クラスター](../../docs/kubernetes-clusters.md)を参照してください。
</details>
<details>
<summary>データとバックアップ機能の一覧</summary>

- コード上で 13 のデータベースエンジンに対応。9 件は実環境で検証済み。4 件（Meilisearch、Qdrant、Typesense、Memcached）は実装済みですが、まだ実環境で検証されていません。
- S3 互換、R2、ローカルのターゲットへのバックアップ。[バックアップとストレージ](../../docs/backups-and-storage.md)を参照してください。
- バックアップが機能することを証明するリストアの訓練。[バックアップが機能することを証明する](../../docs/prove-your-backups-work.md)を参照してください。
- Postgres のポイントインタイムリカバリ。
</details>
<details>
<summary>オブザーバビリティ機能の一覧</summary>

- 組み込みのメトリクス、ログ検索、ログアーカイブ。[ログエクスプローラー](../../docs/log-explorer.md)と[ログアーカイブ](../../docs/log-archive.md)を参照してください。
- OTLP 取り込み。[OTLP 取り込み](../../docs/otlp-ingest.md)を参照してください。
- 公開ステータスページ。[ステータスページ](../../docs/status-page.md)を参照してください。
- デプロイのトレースとトラフィックのエクスポート。[デプロイトレース](../../docs/deploy-trace.md)と[トラフィックのエクスポート](../../docs/traffic-export.md)を参照してください。
- 18 種類の通知チャンネルへのアラート。[アラート](../../docs/alerts.md)を参照してください。
- HTTP、TCP、ハートビート、TLS の稼働監視。[モニター](../../docs/monitors.md)を参照してください。
</details>
<details>
<summary>セキュリティとアクセス機能の一覧</summary>

- パスワード、パスキー、TOTP。
- 20 プロバイダーの OAuth サインインと汎用 OIDC。[OIDC](../../docs/sso-oidc.md)を参照してください。
- SAML と SCIM。[SAML と SCIM](../../docs/sso-saml.md)を参照してください。
- IAM ポリシーとチーム。[チームとロール](../../docs/teams-and-roles.md)を参照してください。
- ハッシュチェーン式の監査ログ。[監査ログ](../../docs/audit-log.md)を参照してください。
- 暗号化されたシークレット。[環境とシークレット](../../docs/environment-and-secrets.md)を参照してください。
- 署名付きリリース。[リリースを検証する](../../docs/verify-a-release.md)を参照してください。
</details>
<details>
<summary>自動化機能の一覧</summary>

- `levelrail-cli` と HTTP API。[API リファレンス](../../docs/api-reference.md)を参照してください。
- Terraform と OpenTofu のプロバイダー。[Terraform プロバイダー](../../docs/terraform-provider.md)、[Terraform レジストリ](https://registry.terraform.io/providers/glincker/levelrail/latest)、[OpenTofu レジストリ](https://search.opentofu.org/provider/glincker/levelrail/latest)を参照してください。
- YAML によるプラットフォームのコード化。[プラットフォームのコード化](../../docs/platform-as-code.md)を参照してください。
- CI パイプライン。[パイプライン](../../docs/pipelines.md)を参照してください。
- アプリごとの 11 の連携：Sentry、PostHog、GlitchTip、OneUptime、Plausible、Datadog、Axiom、Better Stack、LogSnag、Bugsnag、New Relic。[アラート](../../docs/alerts.md)を参照してください。
- 通知チャンネル用の署名付きプラグイン。[プラグイン](../../docs/plugins.md)を参照してください。
- コーディングエージェント向けの 259 の MCP ツール。[MCP](../../docs/mcp.md)と[ツールの範囲](../../docs/mcp-tool-surface.md)を参照してください。
- メールボックスと DNS レコード付きのメールサーバーテンプレート。[メールテンプレート](../../docs/mail-template.md)を参照してください。
</details>

成熟度ラベル付きのすべての機能：[docs/features.md](../../docs/features.md)。

開発者、スタートアップ、代理店、プラットフォームチーム、ホームラボ向けに構築されています。1 台の VPS から、複数のクラウドやデータセンターにまたがる多数のサーバーまで、同じバイナリ、CLI、API で扱えます。

<details>
<summary><b>利用できる場所：ダッシュボード、CLI、API、Terraform、MCP、モバイル、Mac</b></summary>

| 利用面 | 開始方法 | ドキュメント |
| --- | --- | --- |
| Web ダッシュボード | インストーラーが表示するセットアップリンクを開く | [最初の 15 分](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`、`npx levelrail-cli --help` または `npm install --global levelrail-cli` | [インストール](../../docs/installing.md) |
| HTTP API | Bearer トークン、`/api/v1` | [API リファレンス](../../docs/api-reference.md) |
| Terraform と OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Terraform プロバイダー](../../docs/terraform-provider.md) |
| MCP とコーディングエージェント | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 ツール | [MCP](../../docs/mcp.md) |
| モバイル API | 設定の「ベータ機能」で有効化 | [モバイル API](../../docs/mobile-api.md) |
| Mac 上のデスクトップランタイム | Mac 上のプライベート Linux VM | [デスクトップランタイム](../../docs/desktop-runtime.md) |

</details>

## 本番運用可能と根拠

各主張は、それを裏付けるページにリンクしています。

| 主張 | 根拠 |
| --- | --- |
| リリースはヘルスチェックされ、自動でロールバックされ、イメージで固定される | [デプロイの安全性](../../docs/deploy-safety.md)、[レジリエンス](../../docs/resilience.md) |
| バックアップは検証され、スクラッチリソースへのリストア訓練を行う | [バックアップが機能することを証明する](../../docs/prove-your-backups-work.md)、[バックアップとストレージ](../../docs/backups-and-storage.md) |
| すべての変更は、検証とエクスポートができるハッシュチェーン式の監査ログに記録される | [監査ログ](../../docs/audit-log.md) |
| ノードエージェントは mTLS で外向きに接続するため、管理対象ノードに受信ポートは不要 | [アーキテクチャ](../../docs/architecture.md)、[マルチノード](../../docs/multi-node.md) |
| コーディングエージェントには、権限でスコープされたツールと、確認が必要な書き込みが提供される | [MCP](../../docs/mcp.md)、[ツール一覧](../../docs/mcp-tool-surface.md) |
| メモリ使用量と復帰時間は、約束ではなく計測 | [パフォーマンス](../../docs/performance.md)、[ベンチマーク](../../docs/benchmarks.md) |
| すべての機能が成熟度を明示している | [機能ステータス](../../docs/feature-status.md) |
| 実際のコンテナでテスト済みで、リリースは署名付き | [CI](../../.github/workflows/ci.yml)、[`test/e2e`](../../test/e2e)、[リリースを検証する](../../docs/installing.md#verifying-release-binaries) |

他のプラットフォームからの移行は[Levelrail への移行](../../docs/migrate-to-levelrail.md)を参照してください。アーキテクチャの補足は[比較](../../docs/comparison.md)にあります。

**はじめる：** [Linux サーバーに 1 行でインストール](#インストール)するか、まず[ライブデモを試す](https://demo.levelrail.com)か、[最初の 15 分](../../docs/first-15-minutes.md)に沿って進めてください。Coolify、Dokku、Dokploy、CapRover、Kamal、Heroku、Railway、Netlify、Vercel、Cloud Run からの乗り換えですか？[比較ページ](../../docs/comparison.md)でそれぞれを取り上げています：[Coolify](../../docs/coolify-alternative.md)、[Dokku](../../docs/dokku-alternative.md)、[Dokploy](../../docs/dokploy-alternative.md)、[CapRover](../../docs/caprover-alternative.md)、[Kamal](../../docs/kamal-alternative.md)、[Heroku](../../docs/heroku-alternative.md)、[Railway](../../docs/railway-alternative.md)、[Netlify](../../docs/netlify-alternative.md)、[Vercel](../../docs/vercel-alternative.md)、[Cloud Run](../../docs/cloud-run-alternative.md)。

v1.x。安定版で、本番運用可能です。Levelrail は、すでにお持ちの Kubernetes クラスターやクラウドアカウントとも連携します。各機能の根拠は[機能ステータス](../../docs/feature-status.md)を参照してください。

<p align="center"><sub>Levelrail は <a href="https://glinr.com">GLINR Studios</a> が積極的にメンテナンスしている製品で、頻繁にリリースしています。<a href="https://github.com/glincker/levelrail/releases">リリース</a>と<a href="../../CHANGELOG.md">変更履歴</a>を参照してください。</sub></p>

## よくある質問

### Coolify、Dokku、Dokploy の代替になりますか？

どれも同じ課題、つまり自分のサーバーへのアプリのデプロイを解決します。Levelrail は単一の Go バイナリで、コントロールプレーンはアイドル時に 223 MB を使います（1 vCPU の Ampere A1 VM、2026-11-18 計測）。データベース（バックアップとブランチ）、プレビュー環境、マルチノードエージェント、MCP サーバーも備えています。個別の比較：[Coolify](../../docs/coolify-alternative.md)、[Dokku](../../docs/dokku-alternative.md)、[Dokploy](../../docs/dokploy-alternative.md)。

### Heroku、Vercel、Netlify、Railway の代わりになりますか？

自分のサーバー上での git push デプロイ、プレビュー、HTTPS、ロールバック、データベースについては、はい。[Heroku](../../docs/heroku-alternative.md)、[Vercel](../../docs/vercel-alternative.md)、[Netlify](../../docs/netlify-alternative.md)、[Railway](../../docs/railway-alternative.md) の各ページと、[Levelrail への移行](../../docs/migrate-to-levelrail.md)を参照してください。

### 何の上で動きますか？

Linux（amd64 または arm64、systemd）上で動き、コンテナには Docker または Podman を使います。1 台の VPS から、複数のクラウドやデータセンターにまたがる多数のサーバーまで対応します。

### アイドル状態のアプリのメモリは解放できますか？

はい。アプリで[アイドル時はスリープ](../../docs/sleep-when-idle.md)を有効にすると、一定時間アクセスがない場合に停止し、次のリクエストで復帰します。

### ポートを開けずに使えますか？

はい。組み込みの [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) にトークンを貼り付けると、訪問者は Cloudflare アカウント経由でアクセスできます。

### Kubernetes やクラウドと連携できますか？

既存の Kubernetes クラスターをデプロイ先として使い、すでにお持ちのクラウドアカウント上にノードを作成できます。各機能の状況は[機能ステータス](../../docs/feature-status.md)で確認できます。

## コミュニティ

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [セキュリティポリシー](../../.github/SECURITY.md)

Levelrail があなたの週末を節約できたなら、[スター](https://github.com/glincker/levelrail)を付けていただけると、ほかのセルフホストユーザーが見つけやすくなります。

## スター数の推移

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="glincker/levelrail のスター数推移グラフ" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## コントリビューター

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Levelrail のコントリビューター" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## ライセンス

Apache 2.0。[LICENSE](../../LICENSE) を参照してください。Levelrail は [GLINR Studios](https://glinr.com)（Gagan Singh aka GDS K S）が開発・メンテナンスしており、[theSVG](https://thesvg.org) も手がけています。コントリビューションを歓迎します。[CONTRIBUTING](../../.github/CONTRIBUTING.md) を参照してください。Levelrail の名称とロゴは GLINR Studios の商標です。このコードを基に構築するものは、[NOTICE](../../NOTICE) を保持し、Levelrail のクレジットを表示する必要があります。[TRADEMARK.md](../../TRADEMARK.md) を参照してください。
