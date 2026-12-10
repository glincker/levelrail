<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:pt-BR -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail da GLINR Studios" height="72"></picture></a></p>

> This translation was generated with AI and may contain mistakes. Corrections are welcome: see [docs/i18n/README.md](README.md).
>
> Esta tradução foi gerada com IA e pode conter erros. Correções são bem-vindas: veja [docs/i18n/README.md](README.md).

<h3>Levelrail: PaaS auto-hospedado de código aberto, uma alternativa ao Vercel e ao Coolify</h3>
<p><strong>Sua própria nuvem, nos seus próprios servidores: publique apps, bancos de dados e ferramentas de IA com um único git push.</strong><br>
PaaS de código aberto com implantações por git push, HTTPS gratuito, bancos de dados gerenciados, ambientes de pré-visualização, rollbacks instantâneos e 660+ apps de um clique, a partir de um único binário Go leve que consome 223 MB de RAM em repouso.</p>
<p><code>brew install levelrail</code> &middot; <a href="#instalação"><b>Instalar</b></a> &middot; <a href="https://demo.levelrail.com"><b>Experimente a demo ao vivo</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="Estrelas no GitHub"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Total de downloads"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Pulls no Docker Hub"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="Licença: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Última versão"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Fórmula do Homebrew"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="Status do CI"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="Pergunte ao DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Demo ao vivo"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail no Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Servidor MCP do Levelrail no Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Site</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Docs</a> &middot;
  <a href="#instalação">Instalação</a> &middot;
  <a href="#início-rápido">Início rápido</a> &middot;
  <a href="#por-que-o-levelrail">Por que o Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">Roadmap</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discussões</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; <a href="README.es.md">Español</a> &middot; Português (BR) &middot; <a href="README.de.md">Deutsch</a> &middot; <a href="README.fr.md">Français</a> &middot; <a href="README.ja.md">日本語</a> &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: uma plataforma de implantação leve e auto-hospedada. Experimente a demo ao vivo." width="640"></picture></a>
</div>

## Uma olhada rápida no painel

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Tour do painel do Levelrail: painel, logs de implantação ao vivo, bancos de dados, branches, console SQL e mapa do esquema" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Painel do Levelrail: Todos os seus apps em uma só tela" width="100%"></picture></a><br />
      <strong>Todos os seus apps em uma só tela</strong><br />Saúde, TLS, tráfego e erros num relance.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Painel do Levelrail: Implante a partir de qualquer lugar" width="100%"></picture></a><br />
      <strong>Implante a partir de qualquer lugar</strong><br />Um repositório, um modelo, uma imagem ou uma pasta.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Painel do Levelrail: Métricas ao vivo, integradas" width="100%"></picture></a><br />
      <strong>Métricas ao vivo, integradas</strong><br />CPU, memória, rede e disco, com as implantações marcadas.
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Painel do Levelrail: Domínios com HTTPS" width="100%"></picture></a><br />
      <strong>Domínios com HTTPS</strong><br />Os certificados são emitidos e renovados para você.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Painel do Levelrail: Veja cada requisição" width="100%"></picture></a><br />
      <strong>Veja cada requisição</strong><br />Inspecione status, caminho e tempo enquanto acontece.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Painel do Levelrail: Consulte seu banco de dados" width="100%"></picture></a><br />
      <strong>Consulte seu banco de dados</strong><br />SQL com consultas salvas, direto no navegador.
    </td>
  </tr>
</table>

## O que é o Levelrail?

<p align="center"><strong>O Levelrail é a sua própria plataforma de auto-hospedagem para apps, bancos de dados, ferramentas de IA e domínios.</strong><br />
Instale no seu servidor, faça <code>git push</code> ou escolha um app de um clique, e ele estará no ar com HTTPS. Um único binário Go de código aberto (Apache 2.0), controlado pelo painel, CLI, API, Terraform ou MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-pt-BR-dark.svg"><img src="../../docs/assets/readme-stats-pt-BR-light.svg" alt="660+ apps de um clique, 13 motores de banco de dados, 259 ferramentas MCP, 223 MB de RAM em repouso, 1,2 s para despertar, US$ 0 por usuário" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>Implante a partir do git</strong></a><br />
      Faça push para GitHub, GitLab, Bitbucket ou Gitea. Pré-visualizações e rollback em um passo.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>Bancos de dados</strong></a><br />
      Postgres, MySQL, Redis, MongoDB e mais, com backups e simulações de restauração.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>IA</strong></a><br />
      Ollama e n8n com um clique. Claude Code, Cursor e outros implantam via MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>Domínios e HTTPS</strong></a><br />
      Certificados wildcard e DNS na Cloudflare, Route 53 ou Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>Qualquer servidor, qualquer nuvem</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, sua própria máquina ou Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>Monitore e proteja</strong></a><br />
      Métricas, logs e alertas. Passkeys, OIDC, IAM e um log de auditoria.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>Vindo de outra plataforma?</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#instalação">Instale com um comando</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Experimente a demo ao vivo</a></p>

<details>
<summary><strong>Levelrail em resumo: copie e cole, ou entregue para a sua IA</strong></summary>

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

## Espera, ele faz isso também?

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="Branches de banco de dados Postgres com regras de mascaramento de dados" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Uma cópia do banco de dados para cada pull request</h3>
      <p>Crie uma branch do seu Postgres, mascare e-mails e nomes, teste com dados de formato real e depois descarte.</p>
      <a href="../../docs/managing-databases.md">Veja as branches de banco de dados</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Faça push, veja entrar no ar e reverta com um clique</h3>
      <p>Cada etapa é cronometrada, os segredos são verificados e a última imagem boa fica fixada para rollback.</p>
      <a href="../../docs/deploy-safety.md">Veja as implantações seguras</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="Log de implantação mostrando um app no ar em 39 segundos com um botão de rollback" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="Mapa visual das tabelas do banco de dados e suas relações" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Seu banco de dados, mapeado e consultável</h3>
      <p>Um mapa do esquema e um editor SQL no mesmo painel, sem nenhuma ferramenta extra para instalar.</p>
      <a href="../../docs/managing-databases.md">Veja as ferramentas de banco de dados</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#instalação">Coloque no seu servidor</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Explore a demo ao vivo antes</a></p>

## Instalação

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Servidor (Linux amd64 ou arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Execute com um usuário que possa usar `sudo`. O script é salvo em disco primeiro para que você possa lê-lo, usa o Docker ou o Podman se houver (e só instala o Docker quando nenhum dos dois está presente) e imprime um link de configuração para a conta de administrador. Executar de novo é seguro, e `sudo sh install.sh check` mostra uma prévia sem alterar nada.

### CLI (seu laptop ou CI)

| | Canal | Comando | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [fórmula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [pacote](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Script | `sh install-cli.sh` (copie abaixo) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (copie abaixo) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform, OpenTofu, Docker, pacotes e desktop</strong></summary>

### Infraestrutura como código

| | Ferramenta | Source | Registry |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [registry do Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [registry do OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Imagens, pacotes e desktop

| | Canal | O que você recebe | Downloads |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Imagens do servidor e do agente ([comando de execução](../../docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | Agente de nó `.deb` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | Agente de nó `.rpm` | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | PKGBUILD da CLI | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | Flake da CLI | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Desktop | App para Macs com Apple silicon | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Comandos para copiar e colar: imagens, pacotes e desktop</summary>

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

Todos os binários, scripts e o `checksums.txt` estão na [última versão](https://github.com/glincker/levelrail/releases/latest). Para conferir um download antes, veja abaixo.

<details>
<summary>Avançado: verifique o instalador contra o checksums.txt antes</summary>

Baixe, verifique e execute em três passos separados, sem pipe para um shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

No macOS, use `shasum -a 256 -c -` em vez de `sha256sum -c -`. O `checksums.txt` é assinado com cosign keyless (`checksums.txt.sigstore.json` fica ao lado dele). Veja [Instalação](../../docs/installing.md#verifying-release-binaries) para saber como conferir a assinatura.

</details>

## Início rápido

Você precisa de um servidor Linux (amd64 ou arm64) com systemd e acesso root. O Levelrail roda os apps em contêineres: o instalador usa o Docker ou o Podman que já estiver no host e só instala o Docker se nenhum dos dois for encontrado. Abra as portas 80 e 443. Primeiro, instale usando uma das opções em [Instalação](#instalação).

1. Abra o link de configuração que o instalador imprime e escolha uma senha. Isso cria a conta de administrador.
2. No dashboard, copie a linha de login do cartão **Connect your CLI** e execute-a (ela se parece com `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Faça o deploy do seu primeiro app:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

Se algo falhar, execute `levelrail-cli doctor` e veja [Instalação](../../docs/installing.md#troubleshooting). Em seguida: [Primeiros 15 minutos](../../docs/first-15-minutes.md). Só a CLI: `brew install levelrail` ou `npx levelrail-cli --help`.

Quer dar uma olhada antes? [Experimente a demo ao vivo](https://demo.levelrail.com), uma demo hospedada somente leitura do dashboard com dados fictícios ([como ela roda](../../docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## Deixe um agente de código publicar por você

Funciona com qualquer cliente MCP. Escolha o seu:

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

259 [ferramentas MCP](../../docs/mcp.md), com escopo das permissões do token, com confirmação para escritas e auditadas. Adicione a skill com `npx skills add https://github.com/glincker/levelrail --skill levelrail`, depois peça ao seu agente para fazer o deploy do seu repositório. Para instalar com um agente, cole isto no Claude Code, Cursor ou qualquer agente que possa executar comandos de shell no seu servidor:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## Por que o Levelrail?

**Uma instalação em vez de várias ferramentas.** Para colocar um app online por conta própria, você normalmente configura ferramentas separadas para compilá-lo, obter um endereço web e HTTPS, rodar o banco de dados, fazer backups e vigiar problemas, e depois mantém cada uma atualizada. O Levelrail faz tudo isso para você. Faça push do seu código e ele estará no ar, no seu próprio servidor, sem cobrança por usuário nem por app.

<details>
<summary><b>Tudo integrado: implantações por git, bancos de dados, IA, domínios, controle de acesso, nuvens e mais</b></summary>

| Integrado | O que significa para você | Funciona com |
| --- | --- | --- |
| **[Implantações por git push](../../docs/deploying-apps.md)** | Builds com Dockerfile, Compose ou Railpack, releases com verificação de saúde, rollback, canaries e uma URL de pré-visualização por pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Bancos de dados e backups](../../docs/managing-databases.md)** | 13 motores, backups agendados, simulações de restauração e uma branch de banco de dados por pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[660+ apps de um clique](../../docs/template-catalog.md)** | Auto-hospede ferramentas de IA, analytics, CMS, monitoramento e desenvolvimento sem escrever arquivos Compose | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[Pronto para IA](../../docs/cli-reference.md)** | 259 ferramentas MCP, para que agentes de código implantem e depurem sob as suas regras de permissão | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkeys e controle de acesso](../../docs/identity-and-access.md)** | Passkeys, TOTP, OAuth e OIDC, equipes, políticas IAM, aprovações de implantação e um log de auditoria encadeado por hash | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Domínios e edge](../../docs/domains-and-ingress.md)** | Certificados automáticos incluindo wildcards, firewall, listas de bots, redirecionamentos e cabeçalhos por domínio | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Sem portas abertas](../../docs/cloudflare-tunnel.md)** | Publique pelo Cloudflare Tunnel colando um token | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Qualquer nuvem, vários servidores](../../docs/node-provisioning.md)** | Crie nós em 6 nuvens ou conecte qualquer host Linux. Os agentes iniciam a conexão via mTLS, mesmo atrás de NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Observabilidade](../../docs/observability.md)** | Métricas, busca de logs, monitores de uptime, alertas, ingestão OTLP e uma página de status sem uma stack separada | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Dormir quando ocioso](../../docs/sleep-when-idle.md)** | Apps ociosos não usam memória nem CPU e despertam na próxima requisição | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Plano de controle leve](../../docs/performance.md)** | Um único binário Go com SQLite, consumindo 223 MB em repouso, para que a memória fique com os seus apps | CLI, API HTTP, Terraform, OpenTofu |
| **[Mudança fácil](../../docs/migrate-to-levelrail.md)** | Importadores e guias para a plataforma que você usa hoje, [comparadas lado a lado](../../docs/comparison.md) | Coolify, Heroku, Vercel e mais |
| **Uma única edição** | Apache 2.0, sem plano pago e sem preço por usuário | |

</details>

A maturidade de cada área está no [Status dos recursos](../../docs/feature-status.md).

<details>
<summary>Todos os recursos de deploy</summary>

- Deploys por Git push ou webhook a partir de GitHub, GitLab, Bitbucket, Gitea e Forgejo. Veja [Integrações Git](../../docs/git-integrations.md) e [Deploy por Git push](../../docs/git-push-deploy.md).
- Builds com Dockerfile, Compose e Railpack com uma fila de builds. Veja [Build Center](../../docs/build-center.md).
- Rollouts com barreira de readiness e rollback em um passo. Veja [Deploys sem downtime](../../docs/zero-downtime-deploys.md) e [Rollback](../../docs/rollback.md).
- Canaries e testes divididos. Veja [Deploys canary](../../docs/canary-deploys.md) e [Testes divididos](../../docs/split-testing.md).
- Ambientes de pré-visualização por pull request no GitHub, GitLab e Bitbucket. Veja [Pré-visualizações de deploy](../../docs/deploy-previews.md).
- Aprovações de deploy e congelamentos de deploy. Veja [Segurança de deploy](../../docs/deploy-safety.md).
- Funções em Node, Python ou Go. Veja [Funções](../../docs/functions.md).
</details>
<details>
<summary>Todos os detalhes dos modelos</summary>

- 660+ entradas de catálogo em 22 categorias.
- 346 entradas têm uma execução registrada em um motor real.
- 228 entradas estão marcadas como prévia: instaláveis, ainda sem execução registrada.
</details>
<details>
<summary>Todos os recursos de edge</summary>

- Ingress embutido com TLS automático via HTTP-01 e wildcards com DNS-01.
- Cabeçalhos, encaminhadores, regras geográficas, cache e redirecionamentos por domínio. Veja [Controles de tráfego por domínio](../../docs/domain-traffic-controls.md).
- Regras de firewall, listas de IP, desafio de navegador, listas de bots e modo de ataque. Veja [Firewall](../../docs/firewall.md).
- Limites de taxa e listas de bloqueio por app. Veja [Defesa contra abuso](../../docs/abuse-defense.md).
- Balanceamento round-robin entre réplicas. Veja [Balanceamento de carga](../../docs/load-balancing.md).
- Redes privadas e uma malha WireGuard. Veja [Multi-nó](../../docs/multi-node.md).
</details>
<details>
<summary>Todos os recursos de nós e nuvens</summary>

- Provisione nós na Hetzner, DigitalOcean, AWS, Azure, GCP ou Oracle Cloud.
- Conecte qualquer host Linux com um token de uso único via mTLS. Veja [Adicione um nó em qualquer lugar](../../docs/add-node-anywhere.md).
- DNS na Cloudflare e no Route53, registries de imagens no ECR, Artifact Registry e ACR. Veja [Integrações de nuvem](../../docs/cloud-integrations.md) para o status por nuvem.
- Funciona com os clusters e as contas de nuvem que você já tem: conecte clusters Kubernetes existentes e faça deploy neles, desativado por padrão. Veja [Clusters Kubernetes](../../docs/kubernetes-clusters.md).
</details>
<details>
<summary>Todos os recursos de dados e backups</summary>

- 13 motores de banco de dados no código. 9 verificados ao vivo. 4 (Meilisearch, Qdrant, Typesense, Memcached) estão implementados, mas ainda não verificados ao vivo.
- Backups para destinos compatíveis com S3, R2 ou locais. Veja [Backups e armazenamento](../../docs/backups-and-storage.md).
- Simulações de restauração que provam que um backup funciona. Veja [Prove que seus backups funcionam](../../docs/prove-your-backups-work.md).
- Recuperação para um ponto no tempo no Postgres.
</details>
<details>
<summary>Todos os recursos de observabilidade</summary>

- Métricas integradas, busca de logs e arquivamento de logs. Veja [Explorador de logs](../../docs/log-explorer.md) e [Arquivo de logs](../../docs/log-archive.md).
- Ingestão OTLP. Veja [Ingestão OTLP](../../docs/otlp-ingest.md).
- Página de status pública. Veja [Página de status](../../docs/status-page.md).
- Traces de deploy e exportação de tráfego. Veja [Trace de deploy](../../docs/deploy-trace.md) e [Exportação de tráfego](../../docs/traffic-export.md).
- Alertas para 18 tipos de canal de notificação. Veja [Alertas](../../docs/alerts.md).
- Monitores de uptime HTTP, TCP, heartbeat e TLS. Veja [Monitores](../../docs/monitors.md).
</details>
<details>
<summary>Todos os recursos de segurança e acesso</summary>

- Senhas, passkeys e TOTP.
- Login com OAuth com 20 provedores mais OIDC genérico. Veja [OIDC](../../docs/sso-oidc.md).
- SAML e SCIM. Veja [SAML e SCIM](../../docs/sso-saml.md).
- Políticas IAM e equipes. Veja [Equipes e papéis](../../docs/teams-and-roles.md).
- Log de auditoria encadeado por hash. Veja [Log de auditoria](../../docs/audit-log.md).
- Segredos criptografados. Veja [Ambiente e segredos](../../docs/environment-and-secrets.md).
- Versões assinadas. Veja [Verifique uma versão](../../docs/verify-a-release.md).
</details>
<details>
<summary>Todos os recursos de automação</summary>

- `levelrail-cli` e uma API HTTP. Veja [Referência da API](../../docs/api-reference.md).
- Provedor Terraform e OpenTofu. Veja [Provedor Terraform](../../docs/terraform-provider.md), o [registry do Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) e o [registry do OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest).
- Plataforma como código em YAML. Veja [Plataforma como código](../../docs/platform-as-code.md).
- Pipelines de CI. Veja [Pipelines](../../docs/pipelines.md).
- 11 integrações por app: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag e New Relic. Veja [Alertas](../../docs/alerts.md).
- Plugins assinados para canais de notificação. Veja [Plugins](../../docs/plugins.md).
- 259 ferramentas MCP para agentes de código. Veja [MCP](../../docs/mcp.md) e [Superfície de ferramentas](../../docs/mcp-tool-surface.md).
- Um modelo de servidor de e-mail com caixas de correio e registros DNS. Veja [Modelo de e-mail](../../docs/mail-template.md).
</details>

Todos os recursos, com rótulos de maturidade: [docs/features.md](../../docs/features.md).

Feito para desenvolvedores, startups, agências, times de plataforma e homelabs: de um único VPS a muitos servidores em várias nuvens e data centers, com o mesmo binário, CLI e API.

<details>
<summary><b>Onde você pode usá-lo: painel, CLI, API, Terraform, MCP, mobile e Mac</b></summary>

| Superfície | Início | Docs |
| --- | --- | --- |
| Dashboard web | Abra o link de configuração que o instalador imprime | [Primeiros 15 minutos](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` ou `npm install --global levelrail-cli` | [Instalação](../../docs/installing.md) |
| API HTTP | Token Bearer, `/api/v1` | [Referência da API](../../docs/api-reference.md) |
| Terraform e OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Provedor Terraform](../../docs/terraform-provider.md) |
| MCP e agentes de código | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 ferramentas | [MCP](../../docs/mcp.md) |
| API mobile | Ative em Settings, Beta features | [API mobile](../../docs/mobile-api.md) |
| Runtime desktop no Mac | VM Linux privada no seu Mac | [Runtime desktop](../../docs/desktop-runtime.md) |

</details>

## Pronto para produção, com comprovações

Cada afirmação leva à página que a comprova.

| Afirmação | Evidência |
| --- | --- |
| As versões passam por verificação de saúde, têm rollback automático e são fixadas por imagem | [Segurança de deploy](../../docs/deploy-safety.md), [Resiliência](../../docs/resilience.md) |
| Os backups são verificados, com simulações de restauração em um recurso temporário | [Prove que seus backups funcionam](../../docs/prove-your-backups-work.md), [Backups e armazenamento](../../docs/backups-and-storage.md) |
| Toda alteração é registrada em um log de auditoria encadeado por hash que você pode verificar e exportar | [Log de auditoria](../../docs/audit-log.md) |
| Os agentes de nó iniciam a conexão via mTLS, então os nós gerenciados não precisam de portas de entrada | [Arquitetura](../../docs/architecture.md), [Multi-nó](../../docs/multi-node.md) |
| Agentes de código recebem ferramentas limitadas por habilidades e escritas que exigem confirmação | [MCP](../../docs/mcp.md), [Superfície de ferramentas](../../docs/mcp-tool-surface.md) |
| Memória e tempos de despertar são medidos, não prometidos | [Desempenho](../../docs/performance.md), [Benchmarks](../../docs/benchmarks.md) |
| Todo recurso declara sua maturidade | [Status dos recursos](../../docs/feature-status.md) |
| Testado com contêineres reais, com versões assinadas | [CI](../../.github/workflows/ci.yml), [`test/e2e`](../../test/e2e), [Verifique uma versão](../../docs/installing.md#verifying-release-binaries) |

Vindo de outra plataforma: [Migrar para o Levelrail](../../docs/migrate-to-levelrail.md). Notas de arquitetura: [Comparação](../../docs/comparison.md).

**Comece agora:** [instale em um servidor Linux com uma linha](#instalação), [experimente a demo ao vivo](https://demo.levelrail.com) antes, ou siga [Primeiros 15 minutos](../../docs/first-15-minutes.md). Vindo do Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel ou Cloud Run? As [páginas lado a lado](../../docs/comparison.md) cobrem cada um: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md), [CapRover](../../docs/caprover-alternative.md), [Kamal](../../docs/kamal-alternative.md), [Heroku](../../docs/heroku-alternative.md), [Railway](../../docs/railway-alternative.md), [Netlify](../../docs/netlify-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Cloud Run](../../docs/cloud-run-alternative.md).

v1.x, estável e pronto para produção. O Levelrail funciona com os clusters Kubernetes e as contas de nuvem que você já tem. Veja o [Status dos recursos](../../docs/feature-status.md) para conferir a evidência por trás de cada recurso.

<p align="center"><sub>O Levelrail é um produto mantido ativamente pela <a href="https://glinr.com">GLINR Studios</a>, com versões frequentes. Veja as <a href="https://github.com/glincker/levelrail/releases">versões</a> e o <a href="../../CHANGELOG.md">changelog</a>.</sub></p>

## Perguntas frequentes

### É uma alternativa ao Coolify, Dokku ou Dokploy?

Eles resolvem o mesmo problema: implantar apps nos seus próprios servidores. O Levelrail é um único binário Go cujo plano de controle consome 223 MB em repouso (VM Ampere A1 com 1 vCPU, medido em 2026-11-18), e vem com bancos de dados (backups e branches), ambientes de pré-visualização, um agente multi-nó e um servidor MCP. Lado a lado: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md).

### Ele pode substituir o Heroku, Vercel, Netlify ou Railway?

Para implantações por git push, pré-visualizações, HTTPS, rollbacks e bancos de dados nos seus próprios servidores, sim. Veja as páginas sobre [Heroku](../../docs/heroku-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Netlify](../../docs/netlify-alternative.md) e [Railway](../../docs/railway-alternative.md), além de [Migrar para o Levelrail](../../docs/migrate-to-levelrail.md).

### Em que ele roda?

Linux (amd64 ou arm64, systemd), usando Docker ou Podman para os contêineres. Roda em qualquer coisa, de um único VPS a muitos servidores em várias nuvens e data centers.

### Apps ociosos podem liberar memória?

Sim. Ative [Dormir quando ocioso](../../docs/sleep-when-idle.md) em um app e ele para após um período sem atividade, depois desperta na próxima requisição.

### Posso usá-lo sem abrir nenhuma porta?

Sim. Cole um token no [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) integrado e os visitantes chegam até você pela sua conta da Cloudflare.

### Funciona com Kubernetes e a nuvem?

Ele pode usar clusters Kubernetes existentes como destinos de implantação e criar nós em contas de nuvem que você já tem. O [Status dos recursos](../../docs/feature-status.md) mostra a situação de cada recurso.

## Comunidade

[Discussões](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Política de segurança](../../.github/SECURITY.md)

Se o Levelrail te poupar um fim de semana, uma [estrela](https://github.com/glincker/levelrail) ajuda outras pessoas que hospedam os próprios serviços a encontrá-lo.

## Histórico de estrelas

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Gráfico do histórico de estrelas de glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Contribuidores

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Contribuidores do Levelrail" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## Licença

Apache 2.0, veja [LICENSE](../../LICENSE). O Levelrail é criado e mantido pela [GLINR Studios](https://glinr.com) (Gagan Singh, aka GDS K S), que também faz o [theSVG](https://thesvg.org). Contribuições são bem-vindas, veja [CONTRIBUTING](../../.github/CONTRIBUTING.md). O nome e os logotipos do Levelrail são marcas registradas da GLINR Studios, e tudo o que for construído sobre o código deve manter o [NOTICE](../../NOTICE) e dar crédito ao Levelrail, veja [TRADEMARK.md](../../TRADEMARK.md).
