---
title: "All features"
description: Every Levelrail feature by area, with where to use it, a docs link and a stable, beta or experimental label.
"og:url": "https://docs.levelrail.com/features"
---

Everything you can do with Levelrail, grouped by area. Each row says where to find the feature and links to its page.

| Status | Meaning |
| --- | --- |
| stable | Core and on by default. |
| beta | Works and is tested, with less end to end or real host evidence so far. Some beta features are switched on in **Settings, Beta features**. |
| experimental | Off by default behind a switch. See [Experimental features](/experimental-features). |

For the evidence behind these labels, see [Feature status](/feature-status). CLI entries are subcommands of `levelrail-cli`. API entries are the path prefix to look up in the [API reference](/api-reference). Dashboard entries name the menu or app tab.

## Deploy and build

Guide: [Deploying apps](/deploying-apps).

<img src="/assets/screenshots/deploy-live-log-light.png" alt="Live build log of a deploy" className="block dark:hidden" />
<img src="/assets/screenshots/deploy-live-log.png" alt="Live build log of a deploy" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Apps from git, image, Dockerfile or Compose | Create an app from a repository URL, an image, a `docker run` command, a Compose file or a Dockerfile, with a plan shown first. | stable | Apps, New app | `apps create`, `up` | `/api/v1/apps` | [Docs](/importing-apps) |
| Webhook deploys from your git provider | A push to GitHub, GitLab, Bitbucket, Gitea or Forgejo deploys the app. | stable | App, Source | `apps git-source set` | `/api/v1/git-sources` | [Docs](/git-integrations) |
| Use an existing GitHub App | Connect an App you already own with its app id and a new private key, after a preview. | beta | none | `github-app use-existing` | `/api/v1/github-app` | [Docs](/git-integrations#connect-a-github-app-you-already-have) |
| Git push to your own server | Deploy with `git push` to a remote on the server, using a per-app token. | beta | App, Source | `git remote add` | `/api/v1/git` | [Docs](/git-push-deploy) |
| CI check gate | Hold a git deploy until the commit's CI checks finish. | stable | App, Deploy settings | `apps git-source settings` | `/api/v1/apps` | [Docs](/ci-gate) |
| Deploy from your folder | Deploy the current directory with no git remote. | stable | none | `up`, `deploy` | none | [Docs](/deploy-from-cli) |
| Drop deploy | Drag a folder or a zip onto a static site and it goes live. | stable | Pages | `pages deploy` | `/api/v1/pages` | [Docs](/drop-deploy) |
| Deploy button and links | A link or README button opens a prefilled deploy. | stable | Deploy | `deploy-link` | none | [Docs](/deploy-button) |
| Dockerfile builds | Build an image from your Dockerfile. | stable | App, Deploys | `apps builds trigger` | `/api/v1/builds` | [Docs](/deploying-apps) |
| Railpack builds | Build common languages and frameworks with no Dockerfile. | beta | New app | `build detect`, `build frameworks` | `/api/v1/build` | [Docs](/frameworks) |
| Build Center | See the build queue and cache, and cancel, retry or prune builds. | stable | Builds | `builds list`, `builds queue` | `/api/v1/builds` | [Docs](/build-center) |
| Build servers | Send builds to other machines and keep them off the app server. | beta | Nodes | `builders add`, `builder join` | `/api/v1/builders` | [Docs](/build-node-routing) |
| Pipelines | Run build and test jobs from a file in your repository, with approvals and artifacts. | stable | Pipelines | `pipelines run`, `pipelines logs` | `/api/v1/pipelines` | [Docs](/pipelines) |
| Pipeline import | Convert GitHub Actions, Gitea, Forgejo, Woodpecker, Drone, GitLab CI or Jenkins files into pipelines. | beta | none | `pipelines import github` | `/api/v1/pipelines` | [Docs](/pipelines-import) |
| OIDC deploys from CI | CI jobs deploy with a short lived identity instead of a stored token. | beta | App, Source | `apps ci trust` | `/api/v1/ci` | [Docs](/pipelines-oidc) |
| Rollouts and rollback | A new release takes traffic only after it is ready, and you can go back to an earlier one. | stable | App, Deploys | `rollback`, `rollout status` | `/api/v1/apps` | [Docs](/zero-downtime-deploys) |
| Canary and split tests | Send a share of traffic to a new version before promoting it. | beta | App, Split testing | `apps canary start`, `apps split start` | `/api/v1/apps` | [Docs](/canary-deploys) |
| Post-deploy watch | Roll back automatically when a new release returns errors or crash loops. | stable | App, Deploy settings | `apps watch set`, `apps auto-rollback enable` | `/api/v1/apps` | [Docs](/deploy-safety) |
| Deploy approvals and freezes | Require a second person for protected environments, or block deploys for a period. | stable | Approvals | `deploy-approvals list`, `apps freeze set` | `/api/v1/deploy-approvals` | [Docs](/deploy-safety) |
| Deploy policies | Warn on or block deploys that use `latest`, unpinned images or no resource limits. | beta | Settings, Deploy policies | `policy list` | `/api/v1/deploy-policies` | [Docs](/deploy-policies) |
| Scheduled deploys | Deploy or promote at a time you choose. | stable | App, Deploys | `apps deploy --at`, `apps promote --at` | `/api/v1/apps` | [Docs](/scheduled-deploys) |
| Preview environments | Each pull request gets its own URL (beta for GitLab and Bitbucket). | stable | App, Previews | `previews list`, `apps previews enable` | `/api/v1/previews` | [Docs](/preview-environments) |
| Deploy history, compare and trace | See what changed between releases and where a deploy spent time. | stable | Deployments | `deployments list`, `apps deploys timeline` | `/api/v1/deployments` | [Docs](/deployment-hub) |
| Functions | Run a Node, Python or Go handler that sleeps when idle. | beta | Functions | `functions init`, `functions deploy` | `/api/v1/functions` | [Docs](/functions) |
| Static sites | Serve static files from the built-in ingress with no container, with redirects and previews. | beta | Pages | `pages deploy`, `pages routes add` | `/api/v1/pages` | [Docs](/pages) |
| Next.js self-hosting helpers | Shared cache, image cache and version skew protection for Next.js apps. | beta | App, Cache | `apps next-advisor`, `apps skew` | `/api/v1/apps` | [Docs](/self-host-nextjs) |
| App lifecycle controls | One-off commands, file access, restarts, scaling and cloning from one place. | stable | App | `apps exec`, `apps files ls`, `apps scale` | `/api/v1/apps` | [Docs](/managing-apps-at-scale) |
| Scheduled tasks and jobs | Run commands once or on a cron schedule. | beta | App, Scheduled tasks | `jobs create`, `apps scheduled-tasks create` | `/api/v1/jobs` | [Docs](/jobs) |
| Compose apps | Run a Compose file as one app with status per service. | beta | New app | `compose deploy` | `/api/v1/compose` | [Docs](/compose-apps) |
| Feature flags | Turn app behaviour on or off at runtime without a redeploy. | stable | App, Feature flags | `flags create` | `/api/v1/flags` | [Docs](/feature-flags) |
| Forms | Collect submissions from HTML forms on a static site. | beta | App, Forms | `forms create` | `/api/v1/forms` | [Docs](/forms) |

## Templates

Guide: [Templates and registry](/templates-and-registry). The full list is in the [template catalog](/template-catalog).

<img src="/assets/screenshots/templates-catalog-light.png" alt="Template catalog in the dashboard" className="block dark:hidden" />
<img src="/assets/screenshots/templates-catalog.png" alt="Template catalog in the dashboard" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| One-click templates | Install a ready made app or stack from the catalog. | beta | Templates | `templates list`, `templates install` | `/api/v1/service-templates` | [Docs](/templates-and-registry) |
| Template with a managed database | At install, swap the bundled database of a supporting template for a managed one. | beta | Templates, install form | `templates install --managed-database` | `/api/v1/service-templates` | [Docs](/templates-and-registry#use-a-managed-database) |
| Template upgrades | See which installed templates have a newer version and upgrade low risk ones in bulk. | beta | Templates | `apps template-upgrade fleet` | `/api/v1/template-upgrades` | [Docs](/template-upgrades) |
| Your own templates | Save an app as a template or add your own template source. | beta | Templates | `apps save-as-template`, `templates sources add` | `/api/v1/templates` | [Docs](/templates-and-registry) |

## Databases and backups

Guide: [Managed databases](/managed-databases).

<img src="/assets/screenshots/database-sql-editor-light.png" alt="SQL console for a managed database" className="block dark:hidden" />
<img src="/assets/screenshots/database-sql-editor.png" alt="SQL console for a managed database" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Managed databases | Create PostgreSQL, MySQL, MariaDB, MongoDB, Redis and other engines next to your apps. | stable | Databases | `databases create` | `/api/v1/databases` | [Docs](/managing-databases) |
| Connect apps to databases | Pass connection details to an app, and see what is connected to what. | stable | Database, Overview | `databases link`, `connections bind` | `/api/v1/connections` | [Docs](/connecting-apps-to-databases) |
| External databases | Register a database that runs elsewhere and use it like a connection. | beta | Databases | `databases connect` | `/api/v1/external-databases` | [Docs](/external-databases) |
| SQL console and explorer | Browse tables and run queries from the dashboard or the terminal. | beta | Database, Explorer | `databases query`, `databases explorer capabilities` | `/api/v1/databases` | [Docs](/database-explorer) |
| Database users and access | Create database users and grant temporary access. | beta | Database, Access | `databases users create`, `databases access temp` | `/api/v1/databases` | [Docs](/database-access) |
| Database branches | Copy a database for testing or for a pull request, with masking rules. | beta | Database, Branches | `databases branch create` | `/api/v1/databases` | [Docs](/database-branch-per-pull-request) |
| Version upgrades | Upgrade engine versions with checks and rollback on failure. | stable | Database, Upgrades | `databases upgrades`, `databases major-upgrade` | `/api/v1/databases` | [Docs](/database-upgrades) |
| Connection pooler and TLS | Add a PostgreSQL pooler and require TLS. | beta | Database, Networking | `databases pooler enable`, `databases network tls` | `/api/v1/databases` | [Docs](/postgres-pooler) |
| Import an existing database | Move data in from a dump file or a hosted database. | beta | Databases | `databases import`, `databases import-hosted` | `/api/v1/databases` | [Docs](/database-backup-and-restore#export-import-and-clone) |
| Database advisor and sleep | Find slow queries, and stop idle databases until they are used. | beta | Database, Metrics | `databases advisor`, `databases sleep status` | `/api/v1/databases` | [Docs](/database-settings) |
| Scheduled backups | Back up databases and volumes on a schedule with retention. | stable | Backups | `backups schedule set`, `app-volume-backups schedule set` | `/api/v1/backups` | [Docs](/backups-and-storage) |
| Point-in-time recovery | Restore PostgreSQL to a chosen moment (beta for MySQL and MariaDB). | stable | Database, Overview | `pitr enable`, `pitr restore` | `/api/v1/databases` | [Docs](/database-backup-and-restore) |
| Restore drills and verification | Restore a backup into a scratch resource to prove it works. | stable | Backups | `backups drill run`, `backups verify` | `/api/v1/backups` | [Docs](/prove-your-backups-work) |
| Encrypted backups and copies | Seal dumps with your own key and keep a second copy elsewhere. | beta | Backups | `backups encryption set`, `backups destinations copy` | `/api/v1/backups` | [Docs](/backup-copies) |
| Recover after an outage | List the backups, jobs, function calls, webhooks and pipeline runs that failed in a window, then rerun them. | beta | Recover | `recover` | none | [Docs](/recovery) |
| Control plane backup | Back up the platform's own state and restore it on a new server. | beta | Settings, Control plane backup | `control-plane-backups create` | `/api/v1/system/control-plane-dr` | [Docs](/control-plane-backup) |

## Storage

Guide: [Object storage](/object-storage).

<img src="/assets/screenshots/storage-destinations-light.png" alt="Storage destinations settings" className="block dark:hidden" />
<img src="/assets/screenshots/storage-destinations.png" alt="Storage destinations settings" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Storage destinations | Connect S3-compatible buckets for backups, log archive and build cache. | beta | Settings, Storage destinations | `storage add`, `storage test` | `/api/v1/storage` | [Docs](/object-storage) |
| Buckets for apps | Create a named bucket and inject its S3 settings into an app. | beta | App, Integrations | `storage buckets create`, `storage buckets bind` | `/api/v1/storage` | [Docs](/object-storage) |
| Built-in object storage | Run an S3-compatible gateway on your own server. | beta | Settings, Storage destinations | `storage builtin enable` | `/api/v1/settings/object-storage` | [Docs](/builtin-object-storage) |
| Persistent volumes | Attach, copy, back up and restore app volumes. | stable | App, Volumes | `apps volumes attach`, `apps volumes cp` | `/api/v1/apps` | [Docs](/volume-files) |
| Network shares | Mount NFS or SMB shares into apps. | beta | Settings, Network shares | `network-shares create` | `/api/v1/network-shares` | [Docs](/network-shares) |
| Assets | Store and serve files from asset buckets. | beta | Assets | `assets upload`, `assets url` | `/api/v1/assets` | [Docs](/asset-buckets) |
| Registry and images | Keep built images in a built-in or external registry, with cleanup rules. | beta | Images, Settings, Registry | `registry enable`, `images prune` | `/api/v1/registry` | [Docs](/private-registries) |
| Disk cleanup | Reclaim unused images, containers and build cache safely. | beta | Settings, Cleanup | `cleanup preview`, `janitor run` | `/api/v1/cleanup` | [Docs](/janitor) |

## Networking and domains

Guide: [Domains and ingress](/domains-and-ingress).

<img src="/assets/screenshots/domains-list-light.png" alt="Domains list with certificate status" className="block dark:hidden" />
<img src="/assets/screenshots/domains-list.png" alt="Domains list with certificate status" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Domains with automatic HTTPS | Add a domain and get a certificate from the built-in ingress. | stable | Domains | `domains add`, `domains check` | `/api/v1/domains` | [Docs](/domains) |
| Wildcard and custom certificates | Issue wildcard certificates over DNS or upload your own. | beta | Domains, Certificates | `domains tls-cert set`, `domains certificates` | `/api/v1/certificates` | [Docs](/domain-certificates) |
| DNS providers and zones | Manage records at a provider or serve a zone from your server. | beta | DNS | `dns zones create`, `domains dns add` | `/api/v1/dns` | [Docs](/dns-zones) |
| Dynamic DNS | Keep a record pointed at a server whose address changes. | beta | Settings, Platform | `settings ddns enable` | `/api/v1/settings` | [Docs](/dynamic-dns) |
| Go-live and cutover checks | Check DNS, redirects and certificates before moving a domain. | beta | App, Go live | `domains cutover`, `domains doctor` | `/api/v1/go-live` | [Docs](/go-live) |
| Redirects, headers and forwarding | Set redirects, response headers, forwards and error pages per domain. | beta | Domain page | `domains redirect set`, `domains headers add` | `/api/v1/domains` | [Docs](/domain-traffic-controls) |
| Access control per domain | Basic auth, forward auth and country rules in front of a domain. | beta | Domain page | `domains basic-auth set`, `domains auth-gate set`, `domains geo set` | `/api/v1/domains` | [Docs](/domain-edge-controls) |
| Firewall and attack mode | IP lists, rules, bot lists, a browser challenge and port exposure. | beta | Firewall | `firewall ingress rules`, `firewall ingress attack-mode` | `/api/v1/firewall` | [Docs](/firewall) |
| Rate limits and abuse protection | Limit requests per app and deny abusive clients. | beta | App, Traffic | `apps abuse set`, `domains limits set` | `/api/v1/apps` | [Docs](/abuse-defense) |
| CDN and caching | Cache responses at the edge and purge them. | beta | CDN | `domains cache set`, `cache purge` | `/api/v1/cdn` | [Docs](/cdn-and-caching) |
| Cloudflare Tunnel | Publish apps through a tunnel with no open inbound port. | beta | Settings, Cloudflare Tunnel | `cloudflare-tunnel set` | `/api/v1/settings` | [Docs](/cloudflare-tunnel) |
| Load balancing | Spread traffic across replicas with health checks and sticky sessions. | experimental | Load balancers | `lb set`, `lb status` | `/api/v1/loadbalancers` | [Docs](/load-balancing) |
| Private networks | Group apps and allow named paths between them. | beta | Network, Private | `private-networks create` | `/api/v1/private-networks` | [Docs](/private-networks) |
| Mesh between servers | A WireGuard mesh so apps on different servers can talk. | beta | Network | `network mesh enable` | `/api/v1/mesh` | [Docs](/node-mesh) |
| Egress limits | Preview and report on outbound traffic per app. | beta | App, Network | `apps egress set`, `apps egress report` | `/api/v1/apps` | [Docs](/egress-dry-run) |
| Proxy as code | Export, plan, apply and check drift for the proxy Levelrail manages. | beta | Network | `proxy export`, `apply` | `/api/v1/export` | [Docs](/proxy-as-code) |
| Mail DNS | Plan and check SPF, DKIM, DMARC and MX records. | experimental | Mail | `mail dns plan` | `/api/v1/mail` | [Docs](/mail-dns) |

## Scale and nodes

Guide: [Multi-node](/multi-node).

<img src="/assets/screenshots/nodes-light.png" alt="Nodes list" className="block dark:hidden" />
<img src="/assets/screenshots/nodes.png" alt="Nodes list" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Add a server | Join a Linux machine over SSH or with a join token over mTLS. | beta | Nodes | `nodes add`, `nodes ssh-provision` | `/api/v1/nodes` | [Docs](/add-node-anywhere) |
| Provision cloud servers | Create servers at supported cloud providers from the dashboard or CLI. | beta | Nodes, Cloud providers | `nodes provision`, `nodes providers connect` | `/api/v1/node-providers` | [Docs](/node-provisioning) |
| Placement and scheduling | Choose where apps run with labels, taints, affinity and resource checks. | beta | Nodes | `nodes set-labels`, `apps placement` | `/api/v1/nodes` | [Docs](/node-scheduling) |
| Drain, move and failure handling | Empty a server, move apps with their volumes, and set what happens when a node is lost. | beta | Node page | `nodes drain`, `nodes failure-policy set` | `/api/v1/node-drains` | [Docs](/node-placement-and-moves) |
| Autoscaling | Change the replica count on CPU, memory or request load. | beta | App, Resources | `apps autoscale set` | `/api/v1/apps` | [Docs](/autoscaling) |
| Sleep when idle | Idle apps stop and wake on the next request. | stable | App, Sleep | `apps sleep enable`, `sleep wake` | `/api/v1/sleep` | [Docs](/sleep-when-idle) |
| Server patching and agent updates | Preview and apply OS patches and roll out agent updates in waves. | beta | Nodes | `nodes patch preview`, `nodes agent-update` | `/api/v1/agent-update` | [Docs](/server-patching) |
| Capacity and resource advice | Forecast node capacity and get limit and idle suggestions. | beta | Resource advisor | `nodes capacity-forecast`, `advisor findings` | `/api/v1/resource-advisor` | [Docs](/resource-advisor) |
| Kubernetes clusters | Connect existing clusters, deploy to them and import manifests. | experimental | Clusters | `clusters connect`, `import k8s` | `/api/v1/clusters` | [Docs](/kubernetes-clusters) |
| Cloud accounts | Connect cloud accounts and manage instances and services. | experimental | Integrations | `cloud accounts add`, `cloud instances list` | `/api/v1/cloud` | [Docs](/cloud-integrations) |
| AI models on GPU servers | Host open models on GPU nodes with keys and usage. | experimental | Models | `models deploy` | `/api/v1/models` | [Docs](/ai-models) |

## Observability and alerts

Guide: [Observability](/observability).

<img src="/assets/screenshots/app-metrics-light.png" alt="App metrics charts" className="block dark:hidden" />
<img src="/assets/screenshots/app-metrics.png" alt="App metrics charts" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Metrics | CPU, memory, disk, network and request charts with no separate stack to install. | stable | App, Metrics | `apps metrics`, `metrics query` | `/api/v1/apps` | [Docs](/observability) |
| Logs and search | Live logs, search, saved queries and error signatures. | stable | App, Logs | `logs search`, `logs signatures` | `/api/v1/logs` | [Docs](/log-explorer) |
| Log archive and drains | Ship logs to object storage or an outside service. | beta | App, Integrations | `logs archive set`, `apps log-drain set` | `/api/v1/log-archive` | [Docs](/log-archive) |
| Log budgets and pipelines | Cap how much each app logs and filter or rewrite lines. | beta | App, Log pipeline | `apps log-budget set`, `apps log-pipeline set` | `/api/v1/apps` | [Docs](/log-pipelines) |
| Traces and OTLP ingest | Receive OpenTelemetry traces and view them as a waterfall. | beta | App, Traces | `apps tracing enable`, `apps traces list` | `/api/v1/otlp` | [Docs](/tracing) |
| Error tracking | Collect application errors with source maps. | beta | App, Errors | `apps error-tracking enable`, `apps errors list` | `/api/v1/sentry` | [Docs](/error-tracking) |
| Requests and traffic | Inspect and replay requests, and see visitors and top pages. | beta | App, Requests and Traffic | `apps requests start`, `apps visitors` | `/api/v1/traffic` | [Docs](/request-inspector) |
| Alert rules and inbox | Alert on thresholds and app health, with silences and a shared inbox. | stable | Alerts, Inbox | `apps alerts create`, `alerts inbox list` | `/api/v1/alert-history` | [Docs](/alerts) |
| Notification channels | Send alerts by webhook and email (stable) or chat, paging and push services (beta). | stable | Settings, Notification channels | `channels create`, `channels test` | `/api/v1/notification-channels` | [Docs](/alert-rules-and-channels) |
| Event webhooks | Send platform events to your own endpoint. | beta | Settings, Event webhooks | `event-webhooks create` | `/api/v1/event-webhooks` | [Docs](/event-webhooks) |
| Status page | Publish a public page with components and incidents. | stable | Settings, Status page | `status-page set`, `status-page incidents create` | `/api/v1/status-page` | [Docs](/status-page) |
| Incidents and postmortems | Record incidents, add notes and write postmortems. | beta | Incidents | `incidents list`, `incidents postmortem draft` | `/api/v1/incidents` | [Docs](/incidents) |
| Uptime monitors | HTTP, TCP, heartbeat, TLS, DNS and ping checks. | experimental | Alerts | `monitors create` | `/api/v1/monitors` | [Docs](/monitors) |
| Dashboards | Build your own metric dashboards. | beta | Dashboards | `dashboards create` | `/api/v1/dashboards` | [Docs](/custom-dashboards) |
| Attention and diagnosis | One list of what needs a person, with a likely cause for failed deploys. | beta | Dashboard | `apps diagnose`, `diagnose` | `/api/v1/attention` | [Docs](/attention-center) |
| Cost, usage and spend caps | Estimate cost per app, set budgets and cap traffic spend. | beta | Costs | `costs explore`, `spend caps set` | `/api/v1/costs` | [Docs](/cost-explorer) |
| Data and traffic export | Send audit, telemetry and visitor events to outside destinations. | beta | Settings, Data export and Traffic export | `export destinations create`, `otel destinations add` | `/api/v1/export` | [Docs](/data-export) |

## Security and access

Guide: [Identity and access](/identity-and-access).

<img src="/assets/screenshots/security-center-light.png" alt="Security center" className="block dark:hidden" />
<img src="/assets/screenshots/security-center.png" alt="Security center" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Sign-in | Passwords, passkeys and TOTP two-factor codes. | stable | Settings, Account | `login`, `auth 2fa setup` | `/api/v1/auth` | [Docs](/account) |
| One-time login links | Print a single use URL that signs a person in without a password. | beta | Settings, Security | `auth login-link` | `/api/v1/auth/login-links` | [Docs](/login-links) |
| OAuth and OIDC sign-in | Sign in with an OAuth provider or any OpenID Connect issuer. | stable | Settings, OAuth and SSO | `sso oidc set` | `/api/v1/sso` | [Docs](/sso-oidc) |
| SAML and SCIM | SAML single sign-on and SCIM user provisioning, off by default. | beta | Settings, SSO | `sso saml create`, `sso scim tokens` | `/api/v1/scim` | [Docs](/sso-saml) |
| Teams, roles and organizations | Owner, admin, developer and viewer roles, invitations and team scoped resources. | stable | Settings, Teams | `teams create`, `invites create` | `/api/v1/teams` | [Docs](/teams-and-roles) |
| IAM policies | Allow or deny actions on apps, databases and environments. | stable | Settings, IAM policies | `iam policies create`, `iam simulate` | `/api/v1/iam` | [Docs](/access-control) |
| API tokens | Scoped tokens with expiry and allowed networks. | beta | Settings, Tokens | `tokens create`, `tokens networks set` | `/api/v1/tokens` | [Docs](/token-expiry-and-rotation) |
| Audit log | Every change is recorded in a hash chain you can verify and export. | stable | Settings, Audit log | `audit-log`, `audit-verify` | `/api/v1/audit-log` | [Docs](/audit-log) |
| Encrypted environment and secrets | Store secrets encrypted, share variables and rotate keys. | stable | App, Environment and Variables | `apps secrets set`, `secrets rotate-dek` | `/api/v1/secrets` | [Docs](/environment-and-secrets) |
| External secret stores | Read secrets from Vault, OpenBao, Doppler, Infisical or 1Password. | beta | Settings, Vault | `vault set`, `apps vault-env set` | `/api/v1/settings` | [Docs](/vault-secret-references) |
| Secret scanning and masking | Find leaked secrets and mask them in the dashboard. | beta | App, Environment | `apps secrets scan`, `secrets scan` | `/api/v1/apps` | [Docs](/secret-scanning) |
| Image scanning and SBOM | Produce an SBOM, scan images and block deploys on findings. | stable | Security, Image scanning | `apps sbom`, `apps scan enable` | `/api/v1/supply-chain` | [Docs](/supply-chain) |
| Security center and advisories | Posture checks, advisories for running images and session control. | beta | Security | `security posture`, `security advisories list` | `/api/v1/security` | [Docs](/security-center) |
| Emergency lock | Stop changes and end other sessions during an incident. | beta | Security | `security lock`, `security unlock` | `/api/v1/security` | [Docs](/emergency-access) |
| Compliance evidence | Run access reviews and collect evidence bundles. | beta | Settings | `compliance evidence create` | `/api/v1/compliance` | [Docs](/compliance-evidence) |

## AI and agents

Guide: [Agents](/agents).

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| MCP server | Let coding agents read and operate the platform through MCP tools. | beta | Settings, Agents | `mcp add`, `mcp verify` | `/api/v1/mcp` | [Docs](/mcp) |
| Agent identities | Give each agent its own token, with approval for production. | beta | Settings, Agents | `agents create`, `agents suspend` | `/api/v1/agents` | [Docs](/agents) |
| Agent skills | Install skill files that teach an agent to use the CLI. | beta | none | `agents skills install` | none | [Docs](/agents) |
| Plan before apply for agents | Agents show a plan for a person to approve before changing things. | beta | Approvals | `deploy-approvals approve` | `/api/v1/deploy-approvals` | [Docs](/agent-plan-before-apply) |
| AI assistant chat | Ask questions in the dashboard using your own model key. | beta | AI assistant | `ai chat`, `settings ai-assistant providers` | `/api/v1/ai` | [Docs](/ai-assistant-chat) |
| AI control | Admin settings for what agents and AI tools may do. | experimental | Settings, AI control | `ai-control status`, `ai-control set` | `/api/v1/settings` | [Docs](/ai-control) |

## CLI, API and infrastructure as code

Guide: [CLI reference](/cli-reference).

<img src="/assets/screenshots/pipeline-run-light.png" alt="A pipeline run" className="block dark:hidden" />
<img src="/assets/screenshots/pipeline-run.png" alt="A pipeline run" className="hidden dark:block" />

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| CLI | Every area has a command, with JSON output, profiles and shell completion. A bare call shows server status, and `lrail` is the short name. | stable | none | `commands search`, `completion bash` | none | [Docs](/cli-reference) |
| Terminal UI | Browse apps and logs full screen in the terminal. | beta | none | `tui` | none | [Docs](/cli-tui) |
| Web CLI console | Run CLI commands from the dashboard (never a host shell). | beta | Terminal | none | none | [Docs](/cli-console) |
| HTTP API | Bearer token API with an OpenAPI description. | stable | Settings, API explorer | `api`, `api-resources` | `/api/v1/openapi` | [Docs](/api-reference) |
| SDKs | Typed clients for Go, Python and TypeScript, generated from the API. | beta | none | none | none | [Docs](/sdks) |
| Terraform and OpenTofu provider | Manage resources from Terraform or OpenTofu. | beta | none | none | none | [Docs](/terraform-provider) |
| Platform as code | Plan, apply and export resources from YAML files. | experimental | none | `apply`, `diff` | `/api/v1/iac` | [Docs](/platform-as-code) |
| Stacks | Apply grouped resources with history and drift checks. | experimental | Settings, Stacks | `stack plan`, `stack drift` | `/api/v1/stacks` | [Docs](/stacks) |
| Canvas | Compose a project visually, review a plan, then apply it. | beta | Projects, Canvas | none | `/api/v1/projects` | [Docs](/canvas) |
| Projects and environments | Group apps and databases and promote between environments. | beta | Projects | `projects create`, `environments promote` | `/api/v1/projects` | [Docs](/projects-and-organizations) |
| Unified search | One search over apps, databases, domains, templates and settings. | beta | Command palette | `search` | `/api/v1/search` | [Docs](/search) |
| Plugins | Run signed, approved plugins, starting with notification channels. | experimental | Settings, Plugins | `plugins install` | `/api/v1/plugins` | [Docs](/plugins) |
| Migration importers | Plan a move from Compose, other platforms or hosting services. | beta | Migrate, Settings, Import | `import compose-ref`, `migrate coolify` | `/api/v1/import` | [Docs](/migrate-to-levelrail) |
| Install, upgrade and doctor | One command install, checked upgrades with restore points and a doctor command. | stable | Update center | `doctor`, `upgrade status` | `/api/v1/update-center` | [Docs](/upgrade-and-uninstall) |
| Guided first setup | A full screen flow checks the server, sets the dashboard address and gets a first app live. | beta | First sign-in | `setup` | `/api/v1/onboarding` | [Docs](/getting-started#setup-wizard) |
| Runtime settings | Change platform settings live from the CLI, API or dashboard. | beta | Settings | `settings runtime list` | `/api/v1/settings` | [Docs](/runtime-settings) |
| Mobile API | Pair a phone and read an overview with a device token. | beta | Settings, Mobile devices | `mobile pair` | `/api/v1/mobile` | [Docs](/mobile-api) |

## Desktop

Guide: [Desktop app](/desktop-app).

| Feature | What it does | Status | Dashboard | CLI | API | Docs |
| --- | --- | --- | --- | --- | --- | --- |
| Desktop app | A macOS (Apple silicon) menu bar app that watches your servers and opens each dashboard. | beta | none | none | none | [Docs](/desktop-app) |
| Desktop runtime on Mac | Run Levelrail in a private Linux VM on your Mac. | experimental | none | `vm init`, `vm start` | none | [Docs](/desktop-runtime) |
