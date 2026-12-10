<!-- translated-from: README.md blob:2e1293aa52ce53181efd2be0ac22a46577681adf lang:es -->
<div align="center">
<p><a href="https://levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/levelrail-lockup-dark.svg"><img src="../../docs/assets/brand/levelrail-lockup.svg" alt="Levelrail de GLINR Studios" height="72"></picture></a></p>

> This translation was generated with AI and may contain mistakes. Corrections are welcome: see [docs/i18n/README.md](README.md).
>
> Esta traducción fue generada con IA y puede contener errores. Las correcciones son bienvenidas: consulta [docs/i18n/README.md](README.md).

<h3>Levelrail: PaaS autoalojado de código abierto, una alternativa a Vercel y Coolify</h3>
<p><strong>Tu propia nube, en tus propios servidores: publica apps, bases de datos y herramientas de IA con un solo git push.</strong><br>
PaaS de código abierto con despliegues por git push, HTTPS gratuito, bases de datos gestionadas, entornos de vista previa, rollbacks instantáneos y más de 660 apps de un clic, desde un binario ligero de Go que consume en reposo 223 MB de RAM.</p>
<p><code>brew install levelrail</code> &middot; <a href="#instalar"><b>Instalar</b></a> &middot; <a href="https://demo.levelrail.com"><b>Prueba la demo en vivo</b></a></p>
<p>
  <a href="https://github.com/glincker/levelrail/stargazers"><img src="https://img.shields.io/github/stars/glincker/levelrail?style=flat&logo=github" alt="Estrellas en GitHub"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fglincker%2Flevelrail%2Fstats%2Flatest.json&amp;query=%24.downloads_total&amp;label=downloads&amp;color=2f6feb" alt="Descargas totales"></a>
  <a href="https://hub.docker.com/r/levelrail/levelrail"><img src="https://img.shields.io/docker/pulls/levelrail/levelrail?logo=docker&amp;logoColor=white" alt="Descargas en Docker Hub"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/glincker/levelrail" alt="Licencia: Apache 2.0"></a>
  <a href="https://github.com/glincker/levelrail/releases"><img src="https://img.shields.io/github/v/release/glincker/levelrail?include_prereleases&label=release" alt="Última versión"></a>
  <a href="https://formulae.brew.sh/formula/levelrail"><img src="https://img.shields.io/homebrew/v/levelrail?logo=homebrew&amp;label=homebrew" alt="Fórmula de Homebrew"></a>
  <a href="https://github.com/glincker/levelrail/actions/workflows/ci.yml"><img src="https://github.com/glincker/levelrail/actions/workflows/ci.yml/badge.svg" alt="Estado de CI"></a>
  <a href="https://www.bestpractices.dev/projects/17503"><img src="https://img.shields.io/badge/OpenSSF-Best%20Practices-4c9a2a" alt="OpenSSF Best Practices" height="20"></a>
  <a href="https://deepwiki.com/glincker/levelrail"><img src="https://img.shields.io/badge/DeepWiki-ask%20about%20the%20code-2f6feb" alt="Pregunta a DeepWiki"></a>
  <a href="https://demo.levelrail.com"><img src="https://img.shields.io/badge/demo-demo.levelrail.com-2f6feb" alt="Demo en vivo"></a>
  <a href="https://www.reddit.com/r/Levelrail/"><img src="https://img.shields.io/badge/reddit-r%2FLevelrail-FF4500?logo=reddit&logoColor=white" alt="Levelrail en Reddit"></a>
  <a href="https://glama.ai/mcp/servers/glincker/levelrail"><img src="https://img.shields.io/badge/Glama-MCP%20server-6d28d9" alt="Servidor MCP de Levelrail en Glama" height="20"></a>
</p>
<p>
  <a href="https://levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Sitio web</a> &middot;
  <a href="https://docs.levelrail.com?utm_source=github&amp;utm_medium=readme&amp;utm_campaign=nav">Docs</a> &middot;
  <a href="#instalar">Instalar</a> &middot;
  <a href="#inicio-rápido">Inicio rápido</a> &middot;
  <a href="#por-qué-levelrail">Por qué Levelrail</a> &middot;
  <a href="../../docs/faq.md">FAQ</a> &middot;
  <a href="../../docs/roadmap.md">Hoja de ruta</a> &middot;
  <a href="https://github.com/glincker/levelrail/discussions">Discusiones</a>
</p>
<!-- i18n-nav:start -->
<p><a href="../../README.md">English</a> &middot; <a href="README.zh-Hans.md">简体中文</a> &middot; Español &middot; <a href="README.pt-BR.md">Português (BR)</a> &middot; <a href="README.de.md">Deutsch</a> &middot; <a href="README.fr.md">Français</a> &middot; <a href="README.ja.md">日本語</a> &middot; <a href="README.ru.md">Русский</a></p>
<!-- i18n-nav:end -->
<a href="https://demo.levelrail.com"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/brand/social/github-social-1280x640.jpg"><img src="../../docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: una plataforma de despliegue ligera y autoalojada. Prueba la demo en vivo." width="640"></picture></a>
</div>

## Un vistazo rápido al panel

<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/carousel-dark.webp"><img src="../../docs/assets/readme/carousel-light.webp" alt="Recorrido por el panel de Levelrail: panel, registros de despliegue en vivo, bases de datos, ramas, consola SQL y mapa del esquema" width="680"></picture></p>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/apps-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-apps-list-dark.webp"><img src="../../docs/assets/readme/gallery-apps-list-light.webp" alt="Panel de Levelrail: todas tus apps en una sola pantalla" width="100%"></picture></a><br />
      <strong>Todas tus apps en una sola pantalla</strong><br />Salud, TLS, tráfico y errores de un vistazo.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/new-app-wizard.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-new-app-wizard-dark.webp"><img src="../../docs/assets/readme/gallery-new-app-wizard-light.webp" alt="Panel de Levelrail: despliega desde cualquier origen" width="100%"></picture></a><br />
      <strong>Despliega desde cualquier origen</strong><br />Un repositorio, una plantilla, una imagen o una carpeta.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-metrics-dark.webp"><img src="../../docs/assets/readme/gallery-app-metrics-light.webp" alt="Panel de Levelrail: métricas en vivo, integradas" width="100%"></picture></a><br />
      <strong>Métricas en vivo, integradas</strong><br />CPU, memoria, red y disco, con los despliegues marcados.
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/domains-list.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-domains-list-dark.webp"><img src="../../docs/assets/readme/gallery-domains-list-light.webp" alt="Panel de Levelrail: dominios con HTTPS" width="100%"></picture></a><br />
      <strong>Dominios con HTTPS</strong><br />Los certificados se emiten y renuevan por ti.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/app-request-capture.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-app-request-capture-dark.webp"><img src="../../docs/assets/readme/gallery-app-request-capture-light.webp" alt="Panel de Levelrail: ve cada petición" width="100%"></picture></a><br />
      <strong>Ve cada petición</strong><br />Inspecciona estado, ruta y tiempos en el momento.
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/assets/screenshots/database-sql-editor.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme/gallery-database-sql-editor-dark.webp"><img src="../../docs/assets/readme/gallery-database-sql-editor-light.webp" alt="Panel de Levelrail: consulta tu base de datos" width="100%"></picture></a><br />
      <strong>Consulta tu base de datos</strong><br />SQL con consultas guardadas, directamente en el navegador.
    </td>
  </tr>
</table>

## ¿Qué es Levelrail?

<p align="center"><strong>Levelrail es tu propia plataforma de autoalojamiento para apps, bases de datos, herramientas de IA y dominios.</strong><br />
Instálalo en tu servidor, haz <code>git push</code> o elige una app de un clic, y estará en línea con HTTPS. Un único binario de Go de código abierto (Apache 2.0), que se maneja desde el panel, la CLI, la API, Terraform o MCP.</p>

<picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/readme-stats-es-dark.svg"><img src="../../docs/assets/readme-stats-es-light.svg" alt="Más de 660 apps de un clic, 13 motores de base de datos, 259 herramientas MCP, 223 MB de RAM en reposo, 1.2 s para despertar de la suspensión, $0 por usuario" width="100%"></picture>

<table>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/deploying-apps.md"><strong>Despliega desde git</strong></a><br />
      Haz push a GitHub, GitLab, Bitbucket o Gitea. Vistas previas y rollback en un paso.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/light.svg" alt="GitHub" title="GitHub" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/managing-databases.md"><strong>Bases de datos</strong></a><br />
      Postgres, MySQL, Redis, MongoDB y más, con copias de seguridad y simulacros de restauración.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/clickhouse/default.svg" alt="ClickHouse" title="ClickHouse" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/mcp.md"><strong>IA</strong></a><br />
      Ollama y n8n en un clic. Claude Code, Cursor y otros despliegan mediante MCP.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/ollama/light.svg" alt="Ollama" title="Ollama" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/n8n/default.svg" alt="n8n" title="n8n" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude" title="Claude" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="22" height="22"></picture>
    </td>
  </tr>
  <tr>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/domains-and-ingress.md"><strong>Dominios y HTTPS</strong></a><br />
      Certificados wildcard y DNS en Cloudflare, Route 53 o Google Cloud.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="22" height="22">&nbsp;&nbsp;<picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="Route 53" title="Route 53" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud DNS" title="Google Cloud DNS" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/node-provisioning.md"><strong>Cualquier servidor, cualquier nube</strong></a><br />
      AWS, Azure, Google Cloud, Hetzner, tu propia máquina o Kubernetes.<br /><br />
      <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/amazon-web-services/light.svg" alt="AWS" title="AWS" width="22" height="22"></picture>&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/microsoft-azure/default.svg" alt="Azure" title="Azure" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-cloud/default.svg" alt="Google Cloud" title="Google Cloud" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/kubernetes/default.svg" alt="Kubernetes" title="Kubernetes" width="22" height="22">
    </td>
    <td width="33%" align="center" valign="top">
      <a href="../../docs/observability.md"><strong>Monitoriza y protege</strong></a><br />
      Métricas, registros y alertas. Passkeys, OIDC, IAM y un registro de auditoría.<br /><br />
      <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="22" height="22">&nbsp;&nbsp;<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="22" height="22">
    </td>
  </tr>
</table>

<p align="center"><strong>¿Vienes de otra plataforma?</strong><br /><a href="../../docs/migrate-from-coolify.md">Coolify</a> · <a href="../../docs/migrate-from-vercel.md">Vercel</a> · <a href="../../docs/migrate-from-heroku.md">Heroku</a> · <a href="../../docs/migrate-from-netlify.md">Netlify</a> · <a href="../../docs/migrate-from-railway.md">Railway</a> · <a href="../../docs/migrate-from-render.md">Render</a> · <a href="../../docs/migrate-from-dokploy.md">Dokploy</a> · <a href="../../docs/migrate-from-caprover.md">CapRover</a> · <a href="../../docs/migrate-from-dokku.md">Dokku</a> · <a href="../../docs/migrate-from-portainer.md">Portainer</a></p>

<p align="center"><strong><a href="#instalar">Instala con un solo comando</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Prueba la demo en vivo</a></p>

<details>
<summary><strong>Levelrail en resumen: cópialo y pégalo, o pásaselo a tu IA</strong></summary>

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

## Espera, ¿también hace eso?

<table>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-branches.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-branches.png"><img src="../../docs/assets/screenshots/database-branches-light.png" alt="Ramas de base de datos Postgres con reglas de enmascaramiento de datos" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Una copia de la base de datos para cada pull request</h3>
      <p>Crea una rama de tu Postgres, enmascara correos y nombres, prueba con datos de forma realista y luego deséchala.</p>
      <a href="../../docs/managing-databases.md">Ver las ramas de base de datos</a>
    </td>
  </tr>
  <tr>
    <td width="40%" align="center">
      <h3>Haz push, mira cómo se publica y haz rollback con un clic</h3>
      <p>Cada paso se cronometra, los secretos se escanean y la última imagen correcta queda fijada para el rollback.</p>
      <a href="../../docs/deploy-safety.md">Ver los despliegues seguros</a>
    </td>
    <td width="42%"><a href="../../docs/assets/screenshots/deploy-live-log.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/deploy-live-log.png"><img src="../../docs/assets/screenshots/deploy-live-log-light.png" alt="Registro de despliegue que muestra una app en línea en 39 segundos con un botón de rollback" width="100%"></picture></a></td>
  </tr>
  <tr>
    <td width="42%"><a href="../../docs/assets/screenshots/database-schema-map.png"><picture><source media="(prefers-color-scheme: dark)" srcset="../../docs/assets/screenshots/database-schema-map.png"><img src="../../docs/assets/screenshots/database-schema-map-light.png" alt="Mapa visual de las tablas de la base de datos y sus relaciones" width="100%"></picture></a></td>
    <td width="40%" align="center">
      <h3>Tu base de datos, mapeada y consultable</h3>
      <p>Un mapa del esquema y un editor SQL en el mismo panel, sin instalar ninguna herramienta extra.</p>
      <a href="../../docs/managing-databases.md">Ver las herramientas de base de datos</a>
    </td>
  </tr>
</table>

<p align="center"><strong><a href="#instalar">Ponlo en tu servidor</a></strong> &nbsp;|&nbsp; <a href="https://demo.levelrail.com">Explora primero la demo en vivo</a></p>

## Instalar

### <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> Servidor (Linux amd64 o arm64, systemd)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh && sudo sh install.sh
```

Ejecútalo con un usuario que pueda usar `sudo`. Primero se guarda en disco para que puedas leerlo, usa Docker o Podman si están presentes (e instala Docker solo cuando no hay ninguno de los dos) e imprime un enlace de configuración para la cuenta de administrador. Volver a ejecutarlo es seguro, y `sudo sh install.sh check` muestra lo que haría sin cambiar nada.

### CLI (tu portátil o CI)

| | Canal | Comando | Descargas |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/homebrew/default.svg" alt="Homebrew" width="18" height="18"> | <a id="install-homebrew"></a>Homebrew | `brew install levelrail` | [fórmula](https://formulae.brew.sh/formula/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/npm/default.svg" alt="npm" width="18" height="18"> | <a id="install-npm"></a>npm | `npm install -g levelrail-cli` | [paquete](https://www.npmjs.com/package/levelrail-cli) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-scoop"></a>Scoop | `scoop bucket add glincker https://github.com/glincker/scoop-bucket`<br>`scoop install levelrail-cli` | [bucket](https://github.com/glincker/scoop-bucket) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linux/default.svg" alt="Linux" width="18" height="18"> | <a id="install-cli-sh"></a>Script | `sh install-cli.sh` (cópialo abajo) | [install-cli.sh](https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh)<br>macOS [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-arm64), [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-darwin-amd64)<br>Linux [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-amd64), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-linux-arm64) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windows/default.svg" alt="Windows" width="18" height="18"> | <a id="install-cli-windows"></a>PowerShell | `install-cli.ps1` (cópialo abajo) | [install-cli.ps1](https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1)<br>[amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-amd64.exe), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-windows-arm64.exe) |

```bash
# macOS and Linux
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh && sh install-cli.sh
```

```powershell
# Windows
irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex
```

<details>
<summary><strong>Terraform, OpenTofu, Docker, paquetes y escritorio</strong></summary>

### Infraestructura como código

| | Herramienta | Origen | Registro |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" width="18" height="18"> | Terraform | `glincker/levelrail` | [registro de Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" width="18" height="18"> | OpenTofu | `glincker/levelrail` | [registro de OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest) |

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}
```

### Imágenes, paquetes y escritorio

| | Canal | Qué obtienes | Descargas |
| :-: | --- | --- | --- |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" width="18" height="18"> | <a id="install-docker"></a>Docker | Imágenes del servidor y del agente ([comando de ejecución](../../docs/docker.md)) | [GHCR](https://github.com/glincker/levelrail/pkgs/container/levelrail), [Docker Hub](https://hub.docker.com/r/levelrail/levelrail) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/debian/default.svg" alt="Debian" width="18" height="18"> | <a id="install-debian"></a>Debian, Ubuntu | `.deb` del agente de nodo | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.deb), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.deb) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/fedora/default.svg" alt="Fedora" width="18" height="18"> | <a id="install-fedora"></a>Fedora, RHEL | `.rpm` del agente de nodo | [amd64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-amd64.rpm), [arm64](https://github.com/glincker/levelrail/releases/latest/download/levelrail-agent-linux-arm64.rpm) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/archlinux/default.svg" alt="Arch Linux" width="18" height="18"> | <a id="install-arch"></a>Arch Linux | PKGBUILD de la CLI | [PKGBUILD](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli-bin.PKGBUILD) |
| <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/nixos/default.svg" alt="Nix" width="18" height="18"> | <a id="install-nix"></a>Nix | flake de la CLI | [flake.nix](https://github.com/glincker/levelrail/releases/latest/download/levelrail-cli.flake.nix) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="macOS" width="18" height="18"></picture> | <a id="install-desktop"></a>Escritorio | App para Macs con Apple silicon | [DMG](https://github.com/glincker/levelrail/releases/download/desktop/v0.1.0/Levelrail_0.1.0_arm64.dmg) |

<details>
<summary>Comandos para copiar y pegar de imágenes, paquetes y escritorio</summary>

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

Cada binario, cada script y `checksums.txt` están en la [última versión](https://github.com/glincker/levelrail/releases/latest). Para comprobar antes una descarga, mira abajo.

<details>
<summary>Avanzado: verifica primero el instalador con checksums.txt</summary>

Descarga, verifica y ejecuta en tres pasos separados, sin redirigir a un shell.

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

En macOS usa `shasum -a 256 -c -` en lugar de `sha256sum -c -`. `checksums.txt` está firmado con cosign sin claves (`checksums.txt.sigstore.json` está junto a él). Consulta [Instalación](../../docs/installing.md#verifying-release-binaries) para saber cómo comprobar la firma.

</details>

## Inicio rápido

Necesitas un servidor Linux (amd64 o arm64) con systemd y root. Levelrail ejecuta las apps en contenedores: el instalador usa el Docker o Podman que ya haya en el host e instala Docker solo si no encuentra ninguno. Abre los puertos 80 y 443. Primero instala con una de las opciones de [Instalar](#instalar).

1. Abre el enlace de configuración que imprime el instalador y elige una contraseña. Eso crea la cuenta de administrador.
2. En el panel, copia la línea de inicio de sesión de la tarjeta **Connect your CLI** y ejecútala (se ve así: `levelrail-cli login --api-url http://127.0.0.1:8080 --code ABCD-EF23`).
3. Despliega tu primera app:

```bash
levelrail-cli import https://github.com/your-org/your-app --deploy
```

Si algo falla, ejecuta `levelrail-cli doctor` y consulta [Instalación](../../docs/installing.md#troubleshooting). Siguiente: [Primeros 15 minutos](../../docs/first-15-minutes.md). Solo la CLI: `brew install levelrail` o `npx levelrail-cli --help`.

¿Quieres verlo primero? [Prueba la demo en vivo](https://demo.levelrail.com), una demo alojada de solo lectura del panel con datos ficticios ([cómo funciona](../../docs/run-a-read-only-demo.md)).

```mermaid
flowchart LR
  push["git push"] --> build["Build"] --> deploy["Deploy"] --> live["Live on HTTPS"]
  deploy -. "fails its health check" .-> back["Rolled back"]
```

## Deja que un agente de código publique por ti

Funciona con cualquier cliente MCP. Elige el tuyo:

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

259 [herramientas MCP](../../docs/mcp.md), con alcance limitado a las capacidades del token, con confirmación para las escrituras y auditadas. Añade la skill con `npx skills add https://github.com/glincker/levelrail --skill levelrail` y luego pide a tu agente que despliegue tu repositorio. Para instalar con un agente, pega esto en Claude Code, Cursor o cualquier agente que pueda ejecutar comandos de shell en tu servidor:

```text
Install Levelrail on this server: run `sudo sh install.sh` (download and verify it first, see [GitHub release](https://github.com/glincker/levelrail/releases/latest)).
Open the setup link it prints and tell me, because I choose the password myself.
Then run `levelrail-cli doctor` and `levelrail-cli status` and report anything that fails.
Do not write any token or password to a file or into this chat.
```

## ¿Por qué Levelrail?

**Una sola instalación en lugar de muchas herramientas.** Para poner una app en línea por tu cuenta, normalmente configuras herramientas separadas para compilarla, obtener una dirección web y HTTPS, ejecutar la base de datos, hacer copias de seguridad y vigilar que no haya problemas, y después mantienes cada una actualizada. Levelrail hace todo eso por ti. Haz push de tu código y estará en línea, en tu propio servidor, sin cobros por usuario ni por app.

<details>
<summary><b>Todo integrado: despliegues desde git, bases de datos, IA, dominios, control de acceso, nubes y más</b></summary>

| Integrado | Qué significa para ti | Funciona con |
| --- | --- | --- |
| **[Despliegues por git push](../../docs/deploying-apps.md)** | Compilaciones con Dockerfile, Compose o Railpack, versiones con comprobación de salud, rollback, canarios y una URL de vista previa por pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/bitbucket/default.svg" alt="Bitbucket" title="Bitbucket" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitea/default.svg" alt="Gitea" title="Gitea" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Bases de datos y copias de seguridad](../../docs/managing-databases.md)** | 13 motores, copias de seguridad programadas, simulacros de restauración y una rama de base de datos por pull request | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mysql/light.svg" alt="MySQL" title="MySQL" width="20" height="20"></picture> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mariadb/default.svg" alt="MariaDB" title="MariaDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/mongodb/default.svg" alt="MongoDB" title="MongoDB" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="20" height="20"> |
| **[Más de 660 apps de un clic](../../docs/template-catalog.md)** | Autoaloja herramientas de IA, analítica, CMS, monitorización y desarrollo sin escribir archivos Compose | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/postgresql/default.svg" alt="PostgreSQL" title="PostgreSQL" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/redis/default.svg" alt="Redis" title="Redis" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> |
| **[Preparado para IA](../../docs/cli-reference.md)** | 259 herramientas MCP, para que los agentes de código desplieguen y depuren según tus reglas de permisos | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> |
| **[Passkeys y control de acceso](../../docs/identity-and-access.md)** | Passkeys, TOTP, OAuth y OIDC, equipos, políticas IAM, aprobaciones de despliegue y un registro de auditoría encadenado por hash | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github/default.svg" alt="GitHub" title="GitHub" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/gitlab/default.svg" alt="GitLab" title="GitLab" width="20" height="20"> |
| **[Dominios y edge](../../docs/domains-and-ingress.md)** | Certificados automáticos, incluidos wildcards, firewall, listas de bots, redirecciones y encabezados por dominio | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Sin puertos abiertos](../../docs/cloudflare-tunnel.md)** | Publica a través de Cloudflare Tunnel pegando un token | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="20" height="20"> |
| **[Cualquier nube, muchos servidores](../../docs/node-provisioning.md)** | Crea nodos en 6 nubes o une cualquier host Linux. Los agentes se conectan hacia fuera con mTLS, incluso detrás de NAT | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws/default.svg" alt="AWS" title="AWS" width="20" height="20"> |
| **[Observabilidad](../../docs/observability.md)** | Métricas, búsqueda de registros, monitores de uptime, alertas, ingesta OTLP y una página de estado sin una pila aparte | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="20" height="20"> |
| **[Suspensión en inactividad](../../docs/sleep-when-idle.md)** | Las apps inactivas no usan memoria ni CPU y despiertan con la siguiente petición | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/docker/default.svg" alt="Docker" title="Docker" width="20" height="20"> |
| **[Plano de control ligero](../../docs/performance.md)** | Un binario de Go con SQLite, que consume en reposo 223 MB, para que tu memoria sea para tus apps | CLI, API HTTP, Terraform, OpenTofu |
| **[Fácil de adoptar](../../docs/migrate-to-levelrail.md)** | Importadores y guías para la plataforma que usas hoy, [comparadas lado a lado](../../docs/comparison.md) | Coolify, Heroku, Vercel y más |
| **Una sola edición** | Apache 2.0, sin plan de pago ni precio por usuario | |

</details>

La madurez de cada área está en [Estado de las funciones](../../docs/feature-status.md).

<details>
<summary>Todas las funciones de despliegue</summary>

- Despliegues por Git push o webhook desde GitHub, GitLab, Bitbucket, Gitea y Forgejo. Consulta [Integraciones de Git](../../docs/git-integrations.md) y [Despliegue con Git push](../../docs/git-push-deploy.md).
- Compilaciones con Dockerfile, Compose y Railpack con una cola de compilación. Consulta [Build Center](../../docs/build-center.md).
- Rollouts con compuerta de readiness y rollback en un paso. Consulta [Despliegues sin downtime](../../docs/zero-downtime-deploys.md) y [Rollback](../../docs/rollback.md).
- Canarios y pruebas divididas. Consulta [Despliegues canary](../../docs/canary-deploys.md) y [Pruebas divididas](../../docs/split-testing.md).
- Entornos de vista previa por pull request en GitHub, GitLab y Bitbucket. Consulta [Vistas previas de despliegue](../../docs/deploy-previews.md).
- Aprobaciones y congelamientos de despliegue. Consulta [Seguridad de los despliegues](../../docs/deploy-safety.md).
- Funciones en Node, Python o Go. Consulta [Funciones](../../docs/functions.md).
</details>
<details>
<summary>Todos los detalles de las plantillas</summary>

- Más de 660 entradas de catálogo en 22 categorías.
- 346 entradas tienen una ejecución registrada en un motor real.
- 228 entradas están marcadas como vista previa: instalables, sin ejecución registrada todavía.
</details>
<details>
<summary>Todas las funciones de edge</summary>

- Ingress embebido con TLS automático mediante HTTP-01 y wildcards con DNS-01.
- Encabezados, reenvíos, reglas geográficas, caché y redirecciones por dominio. Consulta [Controles de tráfico por dominio](../../docs/domain-traffic-controls.md).
- Reglas de firewall, listas de IP, desafío del navegador, listas de bots y modo ataque. Consulta [Firewall](../../docs/firewall.md).
- Límites de tasa y listas de denegación por app. Consulta [Defensa contra abuso](../../docs/abuse-defense.md).
- Balanceo round-robin entre réplicas. Consulta [Balanceo de carga](../../docs/load-balancing.md).
- Redes privadas y una malla WireGuard. Consulta [Multinodo](../../docs/multi-node.md).
</details>
<details>
<summary>Todas las funciones de nodos y nubes</summary>

- Aprovisiona nodos en Hetzner, DigitalOcean, AWS, Azure, GCP u Oracle Cloud.
- Une cualquier host Linux con un token de un solo uso mediante mTLS. Consulta [Añade un nodo en cualquier lugar](../../docs/add-node-anywhere.md).
- DNS en Cloudflare y Route53, registros de imágenes en ECR, Artifact Registry y ACR. Consulta [Integraciones de nube](../../docs/cloud-integrations.md) para el estado de cada nube.
- Funciona con los clústeres y las cuentas de nube que ya tienes: conecta clústeres de Kubernetes existentes y despliega en ellos, desactivado por defecto. Consulta [Clústeres de Kubernetes](../../docs/kubernetes-clusters.md).
</details>
<details>
<summary>Todas las funciones de datos y copias de seguridad</summary>

- 13 motores de base de datos en el código. 9 verificados en vivo. 4 (Meilisearch, Qdrant, Typesense, Memcached) están construidos pero aún no verificados en vivo.
- Copias de seguridad a destinos compatibles con S3, R2 o locales. Consulta [Copias de seguridad y almacenamiento](../../docs/backups-and-storage.md).
- Simulacros de restauración que demuestran que una copia de seguridad funciona. Consulta [Demuestra que tus copias de seguridad funcionan](../../docs/prove-your-backups-work.md).
- Recuperación a un punto en el tiempo para Postgres.
</details>
<details>
<summary>Todas las funciones de observabilidad</summary>

- Métricas integradas, búsqueda de registros y archivo de registros. Consulta [Explorador de registros](../../docs/log-explorer.md) y [Archivo de registros](../../docs/log-archive.md).
- Ingesta OTLP. Consulta [Ingesta OTLP](../../docs/otlp-ingest.md).
- Página de estado pública. Consulta [Página de estado](../../docs/status-page.md).
- Trazas de despliegue y exportación de tráfico. Consulta [Traza de despliegue](../../docs/deploy-trace.md) y [Exportación de tráfico](../../docs/traffic-export.md).
- Alertas a 18 tipos de canal de notificación. Consulta [Alertas](../../docs/alerts.md).
- Monitores de uptime HTTP, TCP, heartbeat y TLS. Consulta [Monitores](../../docs/monitors.md).
</details>
<details>
<summary>Todas las funciones de seguridad y acceso</summary>

- Contraseñas, passkeys y TOTP.
- Inicio de sesión con OAuth con 20 proveedores más OIDC genérico. Consulta [OIDC](../../docs/sso-oidc.md).
- SAML y SCIM. Consulta [SAML y SCIM](../../docs/sso-saml.md).
- Políticas IAM y equipos. Consulta [Equipos y roles](../../docs/teams-and-roles.md).
- Registro de auditoría encadenado por hash. Consulta [Registro de auditoría](../../docs/audit-log.md).
- Secretos cifrados. Consulta [Entorno y secretos](../../docs/environment-and-secrets.md).
- Versiones firmadas. Consulta [Verifica una versión](../../docs/verify-a-release.md).
</details>
<details>
<summary>Todas las funciones de automatización</summary>

- `levelrail-cli` y una API HTTP. Consulta [Referencia de la API](../../docs/api-reference.md).
- Proveedor de Terraform y OpenTofu. Consulta [Proveedor de Terraform](../../docs/terraform-provider.md), el [registro de Terraform](https://registry.terraform.io/providers/glincker/levelrail/latest) y el [registro de OpenTofu](https://search.opentofu.org/provider/glincker/levelrail/latest).
- Plataforma como código en YAML. Consulta [Plataforma como código](../../docs/platform-as-code.md).
- Pipelines de CI. Consulta [Pipelines](../../docs/pipelines.md).
- 11 integraciones por app: Sentry, PostHog, GlitchTip, OneUptime, Plausible, Datadog, Axiom, Better Stack, LogSnag, Bugsnag y New Relic. Consulta [Alertas](../../docs/alerts.md).
- Plugins firmados para canales de notificación. Consulta [Plugins](../../docs/plugins.md).
- 259 herramientas MCP para agentes de código. Consulta [MCP](../../docs/mcp.md) y [Superficie de herramientas](../../docs/mcp-tool-surface.md).
- Una plantilla de servidor de correo con buzones y registros DNS. Consulta [Plantilla de correo](../../docs/mail-template.md).
</details>

Todas las funciones, con etiquetas de madurez: [docs/features.md](../../docs/features.md).

Pensado para desarrolladores, startups, agencias, equipos de plataforma y homelabs: desde un VPS hasta muchos servidores repartidos entre nubes y centros de datos, con el mismo binario, la misma CLI y la misma API.

<details>
<summary><b>Dónde puedes usarlo: panel, CLI, API, Terraform, MCP, móvil y Mac</b></summary>

| Superficie | Inicio | Docs |
| --- | --- | --- |
| Panel web | Abre el enlace de configuración que imprime el instalador | [Primeros 15 minutos](../../docs/first-15-minutes.md) |
| CLI | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/apple/light.svg" alt="Apple" title="Apple" width="20" height="20"></picture> `brew install levelrail`, `npx levelrail-cli --help` o `npm install --global levelrail-cli` | [Instalación](../../docs/installing.md) |
| API HTTP | Token Bearer, `/api/v1` | [Referencia de la API](../../docs/api-reference.md) |
| Terraform y OpenTofu | <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/terraform/default.svg" alt="Terraform" title="Terraform" width="20" height="20"> <img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/opentofu/default.svg" alt="OpenTofu" title="OpenTofu" width="20" height="20"> `source = "glincker/levelrail"` | [Proveedor de Terraform](../../docs/terraform-provider.md) |
| MCP y agentes de código | <picture><source media="(prefers-color-scheme: dark)" srcset="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/dark.svg"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/model-context-protocol/light.svg" alt="MCP" title="MCP" width="20" height="20"></picture> 259 herramientas | [MCP](../../docs/mcp.md) |
| API móvil | Actívala en Settings, Beta features | [API móvil](../../docs/mobile-api.md) |
| Runtime de escritorio en Mac | Máquina virtual Linux privada en tu Mac | [Runtime de escritorio](../../docs/desktop-runtime.md) |

</details>

## Listo para producción, con pruebas

Cada afirmación enlaza a la página que la respalda.

| Afirmación | Evidencia |
| --- | --- |
| Las versiones pasan comprobaciones de salud, se revierten automáticamente y quedan fijadas por imagen | [Seguridad de los despliegues](../../docs/deploy-safety.md), [Resiliencia](../../docs/resilience.md) |
| Las copias de seguridad se verifican, con simulacros de restauración en un recurso temporal | [Demuestra que tus copias funcionan](../../docs/prove-your-backups-work.md), [Copias y almacenamiento](../../docs/backups-and-storage.md) |
| Cada cambio queda en un registro de auditoría encadenado por hash que puedes verificar y exportar | [Registro de auditoría](../../docs/audit-log.md) |
| Los agentes de nodo se conectan hacia fuera con mTLS, de modo que los nodos gestionados no necesitan puertos de entrada | [Arquitectura](../../docs/architecture.md), [Multinodo](../../docs/multi-node.md) |
| Los agentes de código reciben herramientas limitadas por habilidades y escrituras que requieren confirmación | [MCP](../../docs/mcp.md), [Superficie de herramientas](../../docs/mcp-tool-surface.md) |
| Los tiempos de activación y el uso de memoria se miden, no se prometen | [Rendimiento](../../docs/performance.md), [Benchmarks](../../docs/benchmarks.md) |
| Cada función indica su madurez | [Estado de las funciones](../../docs/feature-status.md) |
| Probado con contenedores reales, con versiones firmadas | [CI](../../.github/workflows/ci.yml), [`test/e2e`](../../test/e2e), [Verifica una versión](../../docs/installing.md#verifying-release-binaries) |

Si vienes de otra plataforma: [Migrar a Levelrail](../../docs/migrate-to-levelrail.md). Notas de arquitectura: [Comparación](../../docs/comparison.md).

**Primeros pasos:** [instálalo en un servidor Linux con una línea](#instalar), [prueba la demo en vivo](https://demo.levelrail.com) primero o sigue [Primeros 15 minutos](../../docs/first-15-minutes.md). ¿Vienes de Coolify, Dokku, Dokploy, CapRover, Kamal, Heroku, Railway, Netlify, Vercel o Cloud Run? Las [páginas comparativas](../../docs/comparison.md) cubren cada una: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md), [CapRover](../../docs/caprover-alternative.md), [Kamal](../../docs/kamal-alternative.md), [Heroku](../../docs/heroku-alternative.md), [Railway](../../docs/railway-alternative.md), [Netlify](../../docs/netlify-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Cloud Run](../../docs/cloud-run-alternative.md).

v1.x, estable y listo para producción. Levelrail funciona con los clústeres de Kubernetes y las cuentas de nube que ya tienes. Consulta [Estado de las funciones](../../docs/feature-status.md) para ver la evidencia detrás de cada función.

<p align="center"><sub>Levelrail es un producto de <a href="https://glinr.com">GLINR Studios</a> con mantenimiento activo y versiones frecuentes. Consulta las <a href="https://github.com/glincker/levelrail/releases">versiones</a> y el <a href="../../CHANGELOG.md">registro de cambios</a>.</sub></p>

## Preguntas frecuentes

### ¿Es una alternativa a Coolify, Dokku o Dokploy?

Resuelven el mismo problema: desplegar apps en tus propios servidores. Levelrail es un único binario de Go cuyo plano de control consume en reposo 223 MB (VM Ampere A1 de 1 vCPU, medido el 2026-11-18), e incluye bases de datos (copias de seguridad y ramas), entornos de vista previa, un agente multinodo y un servidor MCP. Lado a lado: [Coolify](../../docs/coolify-alternative.md), [Dokku](../../docs/dokku-alternative.md), [Dokploy](../../docs/dokploy-alternative.md).

### ¿Puede sustituir a Heroku, Vercel, Netlify o Railway?

Para despliegues por git push, vistas previas, HTTPS, rollbacks y bases de datos en tus propios servidores, sí. Consulta las páginas de [Heroku](../../docs/heroku-alternative.md), [Vercel](../../docs/vercel-alternative.md), [Netlify](../../docs/netlify-alternative.md) y [Railway](../../docs/railway-alternative.md), y [Migrar a Levelrail](../../docs/migrate-to-levelrail.md).

### ¿En qué se ejecuta?

En Linux (amd64 o arm64, systemd), usando Docker o Podman para los contenedores. Funciona desde en un solo VPS hasta en muchos servidores repartidos entre nubes y centros de datos.

### ¿Pueden las apps inactivas liberar memoria?

Sí. Activa [Suspensión en inactividad](../../docs/sleep-when-idle.md) en una app y se detendrá tras un periodo sin actividad, para despertar con la siguiente petición.

### ¿Puedo usarlo sin abrir ningún puerto?

Sí. Pega un token en el [Cloudflare Tunnel](../../docs/cloudflare-tunnel.md) integrado y los visitantes llegarán a ti a través de tu cuenta de Cloudflare.

### ¿Funciona con Kubernetes y la nube?

Puede usar clústeres de Kubernetes existentes como destinos de despliegue y crear nodos en las cuentas de nube que ya tienes. [Estado de las funciones](../../docs/feature-status.md) muestra en qué punto está cada función.

## Comunidad

[Discussions](https://github.com/glincker/levelrail/discussions) &middot; [Issues](https://github.com/glincker/levelrail/issues) &middot; [Discord](https://discord.gg/Ar5pcaZB99) &middot; [support@levelrail.com](mailto:support@levelrail.com) &middot; [Política de seguridad](../../.github/SECURITY.md)

Si Levelrail te ahorra un fin de semana, una [estrella](https://github.com/glincker/levelrail) ayuda a que otras personas que alojan sus propios servicios lo encuentren.

## Historial de estrellas

<a href="https://star-history.com/#glincker/levelrail&Date"><picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date&theme=dark"><img alt="Gráfico del historial de estrellas de glincker/levelrail" src="https://api.star-history.com/svg?repos=glincker/levelrail&type=Date" width="640"></picture></a>

## Colaboradores

<a href="https://github.com/glincker/levelrail/graphs/contributors"><img alt="Colaboradores de Levelrail" src="https://contrib.rocks/image?repo=glincker/levelrail"></a>

## Licencia

Apache 2.0, consulta [LICENSE](../../LICENSE). Levelrail está creado y mantenido por [GLINR Studios](https://glinr.com) (Gagan Singh, también conocido como GDS K S), que también crea [theSVG](https://thesvg.org). Las contribuciones son bienvenidas, consulta [CONTRIBUTING](../../.github/CONTRIBUTING.md). El nombre y los logotipos de Levelrail son marcas comerciales de GLINR Studios, y todo lo que se construya sobre el código debe conservar el archivo [NOTICE](../../NOTICE) y dar crédito a Levelrail, consulta [TRADEMARK.md](../../TRADEMARK.md).
