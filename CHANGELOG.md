# Changelog

## [1.7.3](https://github.com/glincker/levelrail/compare/v1.7.2...v1.7.3) (2026-12-12)


### Features

* alerts that name the cause and offer the fix ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* **apps:** safe updates with automatic rollback ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* **backup:** incremental encrypted backups, protected by default, NAS targets ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* **backup:** protect new volumes and verify incremental repositories ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* **backup:** rebuild a lost server from its backup target ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* choose how you use Levelrail ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* find NAS and Docker hosts on your network ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* incremental encrypted volume backups ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* mode-ranked sidebar, dashboard, settings and templates ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* per-account layout sync with API and CLI support ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* put a sign-in in front of any app ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* release 1.7.3, incremental backups, app sign-in and safe updates ([#2013](https://github.com/glincker/levelrail/issues/2013)) ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* release 1.7.3, restore points, deploy gates, imports and log search ([#2016](https://github.com/glincker/levelrail/issues/2016)) ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* show the Levelrail logo in the installer and CLI ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* usage modes and mode-aware setup ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))
* use a NAS share as a backup destination ([22c8d94](https://github.com/glincker/levelrail/commit/22c8d94c758a56a5d88857dfb465a4d42a3ef313))


### Bug Fixes

* **backup:** local incremental copies and schedule cleanup on delete ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* keep the web bundle within its budgets ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* safer point in time restore for Postgres ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))
* scope approval decisions to the owning team and project ([06019a0](https://github.com/glincker/levelrail/commit/06019a09fed2321ca33caaf0a1ee059b9c763562))


### Also in this release

#### Features

* back up to a second Levelrail server and keep a control plane standby copy
* restore one file from a backup, or download a folder from a volume backup as a tar.gz
* short-interval SQLite volume copies, MongoDB oplog capture and point in time restore into a new database
* managed NATS JetStream database engine with password, TLS and backup
* project restore points with one-step restore, scheduled with retention, plus MCP tools for restore points, the update center and UPS status
* deploy policy rule that requires a recent backup
* bind mounts can require a mounted disk
* start an app after another app or database
* guest links that open one signed-in app until they expire
* guided private access for the dashboard and apps
* edit text files in an app volume from the dashboard, with upload and listing caps as runtime settings
* one log search across every readable app, with API, CLI, MCP tool and dashboard page
* agent activity timeline over API, CLI and MCP
* daily deploy and delete caps for AI agents
* give an app a USB, video or GPU device (instance admins)
* wake a sleeping server on the LAN from the dashboard or CLI
* check host readiness for heavy apps before deploying
* report unused apps and secrets
* move compose folders on this server into apps, with their data
* move apps in from a CasaOS or Umbrel folder with a dry run report
* import Podman Quadlet units and Swarm stack files
* `levelrail apps from-run` previews and creates an app from a docker run line
* Grafana dashboard pack
* LAN names with trusted HTTPS over DNS-01
* UPS status with ordered shutdown on low battery
* schedule timeline and calendar feed for maintenance and certificate expiry
* container restart history with exit code and out of memory cause
* open Approve or Reject from a deploy approval push notification
* actor and action icons, client chips and scroll loading in the audit log
* app launcher page and health on project cards
* inbox rows show a logo and one inline action

#### Bug Fixes

* deploy policy gate now covers compose apply, cloned apps and imported apps
* restore points undo after a failed restore and capture the current env
* unused report skips internal secrets and counts suspended apps
* scoped tokens search only their own app logs
* creating an app mounts volumes on first container, and the Quadlet health probe is valid
* backup connection test no longer passes on a missing bucket or a non-S3 endpoint
* fix ownership of a managed volume for an explicit service user
* short-interval SQLite copies run with the hardened capability set and clear with their app
* UPS, standby copy and short SQLite copy loops start only when configured
* flags are accepted before folder adopt arguments, and the server boots without a mesh config
* the reaper reports pending orphans instead of Converged, and create with a real image no longer claims it stays stopped
* clearer upgrade and rollback messages
* Quadlet and Swarm imports and agent activity flags show in the CLI help

#### Templates

* media server and smart home bundles with one shared media folder
* template and bundle ports are container only, and bundle catalog entries match
* smart home bundle Mosquitto credentials expand inside the container

#### Docs

* README leads with the home page animation and a widescreen carousel
* API reference refreshed

## [1.7.2](https://github.com/glincker/levelrail/compare/v1.7.1...v1.7.2) (2026-12-11)


### Features

* attach a deployed model to an app with its own key ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* built-in object storage (beta) ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* built-in storage in the dashboard ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* **canvas:** drag to add and connect, change bar and mobile list ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* choose how the server is reached and apply detected domain defaults ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* clearer one-time sign-in screen ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* connect GitHub accounts and organizations safely ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* find the release that broke an app with a guided bisect ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* group PR previews across a monorepo, filtered by watch paths ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* **mail:** optional mail module and email providers for apps ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* one-time dashboard login links ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* release 1.7.2, built-in storage, app canvas and easier GitHub sign-in ([#2002](https://github.com/glincker/levelrail/issues/2002)) ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* sign in with GitHub without registering an App ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* skip monorepo deploys by watch paths declared in app.yaml ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* template installs can use a managed database ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))


### Bug Fixes

* bucket readiness, mesh-off placement and asleep app status ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* change the address agents connect to without a restart ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* clone and poll private repos with the connected git account ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826)), closes [#1991](https://github.com/glincker/levelrail/issues/1991)
* copy the coreapi module into server image builds ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* keep app command, entrypoint and settings across redeploys ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* keep requests alive while ingress config is applied ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* move apps off a lost node onto the control plane server when no other node survives ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* place and drain apps onto the control plane server when no worker has room ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* raise the Markdown chunk budget ([#2010](https://github.com/glincker/levelrail/issues/2010)) ([f3f7235](https://github.com/glincker/levelrail/commit/f3f7235990bb909afe3be21e872f12c1816f5a3b))
* report bucket deletion as pending until it finishes ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* run volume backups and restores on the app's node ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* safer volume restore and move, working usage alerts, mounted network shares ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* show small CPU readings instead of 0.0% ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* steady the CLI start-up budget and check image Dockerfiles on PRs ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826)), closes [#1876](https://github.com/glincker/levelrail/issues/1876)
* stop the deploy action reporting approval-held deploys as successful ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* tell home server users when the installer detects NAT ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* tighten model attachment cleanup and env handling ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* use the shared request decoder in GitHub handlers ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* use the shared request helper for the GitHub sign-in status ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))


### Documentation

* feature catalogue ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* load README images from absolute URLs so embeds render ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))
* SDK, assets and incident pages ([72dfcf4](https://github.com/glincker/levelrail/commit/72dfcf42135a7466e0d50824ec2ee635a14f1826))

## [1.7.1](https://github.com/glincker/levelrail/compare/v1.7.0...v1.7.1) (2026-12-10)


### Bug Fixes

* release 1.7.1, working server builds ([#1988](https://github.com/glincker/levelrail/issues/1988)) ([a8930cd](https://github.com/glincker/levelrail/commit/a8930cd9b734aac45c3e0ba7d1c8bd153a28ce4a))

## [1.7.0](https://github.com/glincker/levelrail/compare/v1.6.3...v1.7.0) (2026-12-10)


### Features

* 1.7.0 pluggable decision engine, dashboard and CLI additions, platform fixes ([#1985](https://github.com/glincker/levelrail/issues/1985)) ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* add an install section for every release channel and daily download stats ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* **backup:** restore tests replay Redis, Mongo and ClickHouse backups ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* bundle the optional decision engine in official builds ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* CLI verbs for alert history, buckets and badges, plus 16 templates ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* database TLS, read copies, growth history, rebuild offers and spread fixes ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* decision contract 1.2 sends failure domain spread weights to the decision engine ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* deliver the decision engine on every host install and upgrade ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* engine backed simulations, local dev setup link, engine pin check and fixes ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* import start suggestions, canvas volume trays and actions, engine hardening ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* more templates, decision contract 1.1, engine usage in status and app guards ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* pluggable decision engine with signed external engine support ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* recovery card, XWiki, template security fixes and faster checks ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* report disk SMART health in the hardware health check ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* setup token rotation, more CLI verbs, plain deploy failures and canvas status ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* **web:** show which settings need the decision engine ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))


### Bug Fixes

* build the CLI deb, rpm and apk packages when the output directory is relative ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* guard tests for read copy secrets and mesh binding, and the core proto manifest entry ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* keep engine decision counts during outages, warn on partial engines, safer host validation ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* keep the decision engine from inheriting the ingress sockets ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* no engine restart warning when a stop signal also takes down the engine ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* no false engine crash warning or Docker guard errors while shutting down ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* remove the Uptime Kuma templates while their image has a known-exploited CVE ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* repair catalog templates that failed a real install ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* share the Vikunja files volume and expect the one-shot services in the fleet test ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* take Dockerfile ports only from the image being built ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* use the Dockerfile and image ports to get a new app's port right, and fill it in the dashboard ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))
* Windows CLI crash at start and bare time format in the engine chip ([a5c9256](https://github.com/glincker/levelrail/commit/a5c925645f36695919b4135d1c4f3353c3e26587))

## [1.6.3](https://github.com/glincker/levelrail/compare/v1.6.2...v1.6.3) (2026-12-09)


### Features

* 1.6.3, nap mode, request inspector and readable browser errors ([#1950](https://github.com/glincker/levelrail/issues/1950)) ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* add openGym template ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* browse ClickHouse data read only from the dashboard ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **cli:** add env revision, preview, notes and single-item verbs ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **database:** TLS for more managed engines ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **doctor:** report failing disks, memory and overheating ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **errors:** readable browser stack traces from source maps ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **ingress:** keep connections open when apps sleep and wake ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* inspect app requests and find the release that broke an app ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* publish one version tag per release ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* record sleep setting changes ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* review changed container files in the dashboard ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* see init steps and sidecars and read their logs ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* see preview exclusions, migration findings and incident templates ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* see running, queued and recent deployments in one place ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* show files changed inside a running app container ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **sleep:** choose nap mode and the wake screen from MCP ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **sleep:** faster wakes, nap mode and a wake screen you can turn off ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* smoother sign-in, invites and password reset ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* watch a saved query and alert on it ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **web:** fold deploy logs by step and link to any line ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **web:** manage processes, variables and masking in the dashboard ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **web:** preview blocked egress and list uploaded source maps ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **web:** themed dropdowns and tabs with a visible active state ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))


### Bug Fixes

* apply stable sleep routes on save and add real host proof scripts ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **backup:** prove database backups restore ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* duplicate and clone compose apps that share a volume ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* harden query watches, table browsing and restore green checks ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* keep app routes when the container engine briefly fails to answer ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* keep one slow server from stalling the others ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* keep settings and protections when updating or restarting apps ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* make catalog templates pass the deploy engine ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* remember rejected ingress settings between passes ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* safer request replay ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))
* **web:** show Chinese and Portuguese when selected ([47a80d4](https://github.com/glincker/levelrail/commit/47a80d4fb43bb0bd7c0f94d6d5581544da1167d6))

## [1.6.2](https://github.com/glincker/levelrail/compare/v1.6.1...v1.6.2) (2026-12-08)


### Features

* 1.6.2, faster sleep and wake, Cloudflare tunnel and migration ([#1947](https://github.com/glincker/levelrail/issues/1947)) ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **nodes:** connect a Hostinger account, list its machines and add them as nodes over SSH with the host key confirmed ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **security:** short lived single use pairing codes with a revoke list, unused token cleanup after a dry run ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **sleep:** asleep badge, filter and home card with measured savings ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **sleep:** measured memory and CPU savings with a suggestion on the app overview ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **status:** own subdomain with DNS, certificate checks and renewal, rebuilt settings and public page ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **trust:** trusted image signer list with a test check, offline audit export verification, masked preview seeds ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **ui:** one health verdict on every badge, in place fixes, charts with deploy markers ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **ui:** sign-in only offers what will work, with clearer recovery and approval ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))
* **ux:** shortcut sheet on ?, copy a list view as a link or CLI command, CSV export, column chooser, slow load hint ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))


### Bug Fixes

* **ui:** restart totals, uptime load errors, failed deploys behind a serving release, restart button ([4e7d16d](https://github.com/glincker/levelrail/commit/4e7d16d8094ca77782f712de0ba761ef5138aec1))


### Documentation

* fix the getting started page so the docs site deploys ([#1945](https://github.com/glincker/levelrail/issues/1945)) ([cab66f5](https://github.com/glincker/levelrail/commit/cab66f5de6b4182a6bd71305aa066bd9df5cff17))
* make the main guides easy to scan and add what is new ([#1944](https://github.com/glincker/levelrail/issues/1944)) ([cd5b2d9](https://github.com/glincker/levelrail/commit/cd5b2d986b716037b12e3727ad3cae24cfacc90f))
* rebuild migration guides around what users do, add AI agent path ([#1940](https://github.com/glincker/levelrail/issues/1940)) ([8e462da](https://github.com/glincker/levelrail/commit/8e462dad9be7b0dbc9c6d5cb71137235cd6479e7))

## [1.6.1](https://github.com/glincker/levelrail/compare/v1.6.0...v1.6.1) (2026-12-07)


### Features

* add a read only restore preflight for rebuilding a lost server ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* alert when an app prints one of its secrets into its logs ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* canary step plan with per-step holds and manual advance ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* carry the certificate store and ACME account in control plane backups ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* control plane game day report and second backup destination ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* default resources per environment inherited by new apps ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* enforce the disruption budget on autoscale and restart managed databases on reboot ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* environment scoped quota, bulk environment promote and app drift check ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* find every running app that ships a package or advisory ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* give metrics, logs and traces one disk budget ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* keep rollback images through an outside image cleanup ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* let an AI agent request sign-in and poll for its own identity ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* Levelrail v1.6.1, a faster dashboard and safer deploys ([#1888](https://github.com/glincker/levelrail/issues/1888)) ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* lists update live from the change stream and idle tabs go quiet ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* per-node workloads scheduled on every eligible node and init containers run before each start ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* purge recently deleted apps and fix healthcheck, dry-run and downgrade message ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* retry deploys that fail on a network blip and show what changed ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* run uptime monitors from other nodes with a location quorum ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* show RPO and RTO, restore estimates, unprotected backup alerts and a generated DR runbook ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* sidecar containers started before and stopped after the app, and a rollout drain delay ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* startup and TCP probes, resource requests and rollout deadlines ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* warn about database migrations that lock tables or destroy data ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* wire theauth-go 2.14.1 and agent sign-in approval ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))


### Bug Fixes

* bound agent sends so a wedged node cannot stall others ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* bound budget deletes by full keys, search the served release, nudge approval writes ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* check only server release tags on Docker Hub, steady two nightly budget tests and repair the release header link ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* clear capacity and name-reuse messages, local image cleanup on delete, local volume browsing, symlink owners on import ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* clear wave 2 CI failures in lint, route classification, change topics, CLI help and backups tests ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* game day report no longer pulls the store into the fan-in budget, new locale keys baselined, bulk promote batch approval test ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* keep GitLab hooks and previews steady, cap chat messages ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* larger dashboard sidebar logo and docs logo shown in the matching color mode ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* prune automatic control plane safety snapshots to a configurable newest count ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* rebuild an app whose built image was removed from the server ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* regenerate IaC docs and schema, scope batch approval to the caller's teams, trim CLI init work, raise the app spec docs chunk budget ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))


### Performance

* bound control plane bursts in list, feed and webhook paths ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* load each dashboard page with fewer and smaller requests ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* load home and overview from one bundled request and warm the posture summary ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* move the fleet package search strings into their own namespace ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))
* share the settings registry copy, schedule idle loops from timers and idle the DNS watch scan when empty ([4bc629e](https://github.com/glincker/levelrail/commit/4bc629e0cf2a9769db377c6d8c94b931df2c31e7))

## [1.6.0](https://github.com/glincker/levelrail/compare/v1.5.20...v1.6.0) (2026-12-05)


### Features

* database sleep and schedules, recovery readiness, protect plan, restore to a new database and database health ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* deployment hub, delivery metrics, service map, update center, tracing switch, repair sessions and health headers ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* let a desktop app run and manage Levelrail in a local VM ([#1882](https://github.com/glincker/levelrail/issues/1882)) ([10c4f45](https://github.com/glincker/levelrail/commit/10c4f45cd65ef753a1b253f4803c4cb0b276420a))
* Levelrail v1.6.0, pipelines, recovery, alerts, visibility and hardening ([#1884](https://github.com/glincker/levelrail/issues/1884)) ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* phone alert links, alert routing, incident room and incident timeline ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* pipeline services, test intelligence, sharding, local runs, pull request reruns and monorepo filtering ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* server hardening checks, Docker host adoption, migration recording and encryption groundwork ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* wiring, settings, translations, generated references and docs for 1.6.0 ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))


### Bug Fixes

* align project stop and start access with single resources, publish the provenance bundle, update the studio mark and badges ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* harden registry settings and function dialing, repair issues found by the wider test run and lower idle work ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))
* keep non version release tags out of release checks and the agent installer ([#1878](https://github.com/glincker/levelrail/issues/1878)) ([66cae51](https://github.com/glincker/levelrail/commit/66cae510054c22812a1a2a077adb5cb63411084a))


### Performance

* stop the dashboard stalling on backup checksums and paint it from a saved list cache ([5123445](https://github.com/glincker/levelrail/commit/5123445e84d1631306d52ecc86c68f7f0f7ac6fc))


### Documentation

* add the Glama MCP server badge to the README ([#1877](https://github.com/glincker/levelrail/issues/1877)) ([812450f](https://github.com/glincker/levelrail/commit/812450f72df83c31d5d56b3ca1cdca4c7ce304d6))

## [1.5.20](https://github.com/glincker/levelrail/compare/v1.5.19...v1.5.20) (2026-12-04)


### Features

* account recovery, quiet notices and opening an app on your network ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* API and CLI to show and scale app processes and retry a failed release ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* app egress in config files ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* app overview shows recent actions, triggers, actors and restart effects ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* branded app QR code and correct CLI commands everywhere ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* build node pools and runs_on labels for pipeline jobs ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* build only repositories without a hosted app ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* build server screen for repositories without hosting ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* clearer database connect dialog with brand icons ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* connect an AI agent in three steps and a one click sample project ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* convert GitHub Actions and Jenkins pipelines ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* cost change and capacity warning beside config plans ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* dashboard for job chains, plan estimates, unmanaged resources and topology export ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* domain rules in config files, create from anywhere and faster CI ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* drift and cost in the weekly digest, template health contract and richer feedback ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* expiring role grants, durable egress report and dashboard gaps ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* give the sign-in page terminal, desktop and server host ways in ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* help with failed deploys and a clearer path to AI and onboarding ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* host, steal, container and platform CPU metrics with built in CPU alerts ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* import nginx configuration into config files ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* job chains, readable one off run history and safer interrupts ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* JUnit test reports for pipeline jobs and AI agent identities ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* Levelrail v1.5.20, small server performance, build server, AI agent identities and easier sign in ([#1871](https://github.com/glincker/levelrail/issues/1871)) ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* manage AI agent identities from the agents settings page ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* masked database branches and preview databases for postgres with fail closed column rules ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* node CPU and steal view with top apps, CPU alert controls and alert line on app CPU charts ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* open a demo version bump pull request after each stable release ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* opt in matching of saved registry credentials by image host ([7b11f63](https://github.com/glincker/levelrail/commit/7b11f632eda3015dd1161d1d4d97ee8bd2a568a3))
* pipeline run trust, pull request reporting and share links in the dashboard ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* private network service names and job cancel ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* replicas and resources in deploy contexts ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* report build capacity per node with safe, custom and danger levels ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* report host log rotation conflicts and stuck docker log readers in doctor and alerts ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* report pipeline progress on pull requests ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* resource advice and capacity checks account for host CPU and steal ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* sign in to the dashboard from the terminal with a one-time link ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* support DocumentDB as a native managed database ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* template upgrades, shared variable safety, pipeline steps, advisor and SDK helpers ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* unmanaged resource report, topology export and nested pipeline templates ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* verify and set up AI agent connections from the CLI ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* web, worker and release processes from one build with a fail closed release gate ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))


### Bug Fixes

* accept OCI layout image tars and opt in registry credential matching by host ([#1872](https://github.com/glincker/levelrail/issues/1872)) ([7b11f63](https://github.com/glincker/levelrail/commit/7b11f632eda3015dd1161d1d4d97ee8bd2a568a3))
* accept OCI layout image tars from the containerd image store ([7b11f63](https://github.com/glincker/levelrail/commit/7b11f632eda3015dd1161d1d4d97ee8bd2a568a3))
* add agent identity commands to the command tree ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* add build guardrails to the command tree ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* ask before a sign-in link signs anyone in or replaces a session ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* bound every docker log read so a hung stream is closed ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* bound the wait before a build starts, show it as waiting and supersede stale waiting deploys ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* change only edited fields in log drain and git source saves ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* change only the supplied flags in apps git-source set ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* clear branch check failures in CLI tree, API client, docs, schema and suspended listing ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* close agent production gate bypasses, admin suspension override and report masking gap ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* close running deploys that nothing owns or that outrun their time bound ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* cut new package edges so fan-in stays within budget ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* cut sustained disk reads and CPU on small servers ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* guard worker scaling with previews, quota and compare and swap ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* isolate pull request pipeline runs ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* keep paused queue time out of the build wait limit and give slot waits a longer bound ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* keep pull request trust on reruns and in comments ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* keep stored values in oauth, email, channel and registry credential sets ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* keep the release gate and worker rollout safe across crashes, rollbacks and stale deploys ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* list every flag in the import commands help ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* list proxy import sources in the command tree ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* look up the MCP binary without os/exec and assert both onboarding calls ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* match waiting deploys by attempt, report static, pull and compose lock waits, and supersede only what can be stopped ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* move masked copies into a fresh cluster so original values cannot be recovered ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* never send a saved login to a server named by a project config ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* persist CPU alert cooldown so a restart does not re-send ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* record and alert on local host CPU with mesh off, guard masked copy password rotation ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* redact private keys and more secret shapes before copying diagnostics ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* refuse unfinished masked copies everywhere and harden masking, reset and boot sweep ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* replace markup the documentation site cannot parse ([#1874](https://github.com/glincker/levelrail/issues/1874)) ([c28785b](https://github.com/glincker/levelrail/commit/c28785b1d9f59a4b23253041387d5f6874a43616))
* resolve sign in before the first paint and keep approvals human ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* scope topology and unmanaged routes by organization and guard build only repos ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* store fixed masking rules in the released schema instead of rebuilding the table ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* type the plan estimate verdict ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))


### Performance

* apps list no longer waits on Docker or reads preview settings per app ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* bake the demo seed into the image and run v1.5.19 ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* cache demo reads, poll slower and idle the demo without visitors ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* cut idle Docker calls from stats, volume sizing and event streams ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* sample database stats less often and expose node and platform CPU history ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))
* show the apps list before counts and static sites load ([f5d9290](https://github.com/glincker/levelrail/commit/f5d929017211b78320aa7521dfd57fee71199867))

## [1.5.19](https://github.com/glincker/levelrail/compare/v1.5.18...v1.5.19) (2026-12-03)


### Features

* Levelrail v1.5.19, small server backups, Kafka and Spark, staged agent updates and safer redeploys ([#1834](https://github.com/glincker/levelrail/issues/1834)) ([7784fc6](https://github.com/glincker/levelrail/commit/7784fc61bbad42bfea48aa834d2ee3c3406fd9c0))


### Bug Fixes

* forwarded websockets honor the domain stream close delay ([eef9346](https://github.com/glincker/levelrail/commit/eef9346da3d538ec2c807f3eb60f5ae228135963))
* keep forwarded websockets open across ingress reloads ([06cabab](https://github.com/glincker/levelrail/commit/06cabab8f7b2f020c7e0a82ccd9404d586e38a38))
* keep websockets open across ingress reloads ([a4950dd](https://github.com/glincker/levelrail/commit/a4950dd934023295b5c0d14e28f57888f716ae0f))
* keep websockets open across ingress reloads ([#1832](https://github.com/glincker/levelrail/issues/1832)) ([373d2d1](https://github.com/glincker/levelrail/commit/373d2d15a51c2fd72163984908785978881e23aa))

## [1.5.18](https://github.com/glincker/levelrail/compare/v1.5.17...v1.5.18) (2026-11-30)


### Features

* account and CLI token list show the allowed networks badge and an edit networks action ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **agent:** run the agent as a Windows service with a private state folder ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **agent:** self-update moves the running binary aside on Windows ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **agent:** the docker guard runs on Windows nodes ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **agent:** Windows nodes accepted, docker guard dials Docker's named pipe ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **agent:** windows nodes report engine capacity and refuse volume files ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* apply and diff take --overlay directories that patch documents by kind and name per environment ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* apply saves a reviewed plan with --dry-run --out and applies exactly it with --plan ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* CLI themes shared with the dashboard (default, light, dark, oled, system, high-contrast) ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* compact three row Levelrail mark and a startup banner with version, server and folder beside it ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard amazon eks connect form ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard cluster deploy readiness and resource fields ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard cluster health and local cluster gate message ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard emergency lock card, banner and typed lock and unlock dialogs with step-up, 423 and token network error messages ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard first-run checklist from the real setup guide ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard google gke connect form ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard kubernetes apps category and rollout history ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard kubernetes connect guide ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard marks local kubernetes clusters ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* dashboard panel for per app CVE exceptions and a scan failure policy control beside the scan gate ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* deploy policy editor knows the require_image_signature rule with a link to the trusted signer settings ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* deploy policy editor lists forbid_latest_tag, require_image_digest and require_resource_limits ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* deploy policy findings in the IaC plan, and app create or image change over the API now run the policy gate ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* deploy policy rule require_image_signature with trusted key and keyless signers ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* deploy policy rules forbid_latest_tag, require_image_digest and require_resource_limits, off by default ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **docker:** Windows runtime detection reports the npipe the SDK dials ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* emergency lock freezes deploys and ends other sessions and tokens ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* experimental typed TypeScript IaC package (@levelrail/iac) that synthesizes version 1 documents, with Go parity test and docs ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes aks clusters with native token login ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes cluster health and local cluster gate ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes cluster relay allowlist and request filters ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes clusters as app deploy targets and local plan ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes clusters behind a firewall through an outbound agent, control plane side ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes deploys write env as a Secret and support probes and resources ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes eks clusters with native token login ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes gke clusters with native token login ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes local cluster kind and per-cluster loopback ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* kubernetes rollout history and undo ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* list a cluster's other workloads, read-only ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail apps scan exceptions and supply-chain gate manage CVE exceptions and the scan-failure gate from the CLI ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail apps template-upgrade fleet and bulk show the upgrade fleet and run a dry run first with a confirm token ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail context switches profiles and protects production contexts behind a typed confirmation ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail deploy --watch follows a deploy live with folded logs and a clear final verdict ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail env run runs a local command with the app's plain variables, secrets withheld unless enabled twice ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail explain describes a stable error code offline and failing commands point to it ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail prompt shows the profile and cached server health in a shell prompt without a network call on the hot path ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail security lock, unlock and lock-status drive the emergency lock with typed confirmations, a reason and step-up ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail short command, clearer errors, client doctor, guided setup, rollback, feedback and signed installers ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail status is a one screen summary of server, apps, last deploys and alerts with json and watch ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* lrail tokens networks shows, sets and clears the allowed networks of a token with client side CIDR validation ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **nodes:** preflight and doctor checks understand Windows nodes ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **nodes:** Windows nodes wait longer before their apps move ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* one deploy diff view for image, config and env on the compare page ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* opt in SBOM and scan for prebuilt image deploys ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* opt-in ClusterRole for listing a cluster's other workloads ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* optional fail closed scan gate, runtime setting supply_chain.gate_on_scan_failure with a typed block reason ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* per app CVE exceptions with owner, reason and mandatory capped expiry on the scan gate, with API routes and timeline events ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* per token allowed networks field on create, edit dialog, network badge on token rows ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* per-token allowed networks ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* pin scanner images by digest and check them in doctor ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* register emergency_locked and token_ip_not_allowed as stable error codes so explain and the 423 hint work ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* replica spread keeps cleanup state across restarts and gates cutover across nodes ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* rollback with data dialog shows what changes ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* scheduled rescan of running releases with an alert on new criticals ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* show database explorer read warnings in the dashboard and CLI ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* show OS, runtime and Windows limits on the node page and nodes get ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* show secret backend warnings in the CLI ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* show secret backend warnings in the dashboard ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* standing backup policy protects new databases and volumes on create (off by default, existing target, bounded retention, audited) ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* supply chain card shows the image SBOM switch and rescan settings next to the scan gate ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* tab completion answers live app, node, domain and environment names from a per profile cache and refreshes it in the background ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* template upgrades fleet view and guarded bulk upgrade of low risk apps (dry run first, confirm token, freeze, lock and policy gates, per-app audit) ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* the IaC Database kind declares a backup schedule, target and retention, planned, applied and exported ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* tui switches contexts and keeps each panel usable offline with per panel state and backoff ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **web:** connect a cluster behind a firewall through the cluster agent ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **web:** connect Azure AKS clusters from the dashboard ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **web:** Domain Connect button in the add domains results ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **web:** translate the Kubernetes cluster screens ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* wildcard preview domains and the Domain Connect DNS flow ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* Windows host memory and disk telemetry, and ADR 093 for Windows nodes (proposed) ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))


### Bug Fixes

* allow plain http to private secret backends only with a warning ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* apply protected-environment approval at the shared deploy write path ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* apply protected-environment approval to every deploy-capable route ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* bind SAML sign-in to the single verified assertion ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* cluster agent nodes stay out of the mesh and placement and are revoked on disconnect ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* eks logs, cli flags, host and masking checks ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* emergency lock covers every deploy path and token networks fail closed ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* enforce domain rules at the shared claim path and record domain owners ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* enforce wildcard and platform host rules inside the shared claim path ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* give platform hostnames routing priority and re-check standalone dial targets ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* gke token masking, mint coalescing and key limits ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* Go apps build through ko, builds prune covers Buildah, build network policy applies to every driver ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* guard member email changes made through directory sync ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* hold node failure actions after an outage and run liveness probes on their own interval ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* keep agent callers out of safety-critical runtime settings ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* keep backup keys in escrow and make key file writes durable ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* keep SAML flow cookies per connection and make the cleanup atomic ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* make second factor attempt counting atomic ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* mirror port restrictions to ip6tables and report v4-only restrictions honestly ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* record domain owners and hold released names briefly ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* record reconcile timeouts and rebuild controllers on requeue ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* refuse reserved hostnames and ports when claiming domains and streams ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* report a missing master key as a doctor warning ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* require root for wildcard domains and clean up DNS records on domain removal ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* run database explorer reads with reduced privileges ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* scope log archive access to the owning app ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* scope storage bucket access to the owning team ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* take upgrade snapshots when quiet and detect schema changes by migration set ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* tighten address and redirect guards for secret backends ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* tighten invite creation and token rotation checks ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* track email verification and stop adopting unverified accounts ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* validate build archives and carry volume owner to remote nodes ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* **web:** reset the cluster target when the new-app dialog reopens ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))


### Performance

* catalog templates load on first use so the CLI starts without decoding 900 YAML documents at init ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))
* CI runs the generator drift check and the cross-compiles in parallel and skips the duplicate go vet on pull requests ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))


### Security

* **agent:** harden the Windows service install and state folder ([05062ed](https://github.com/glincker/levelrail/commit/05062ed7fc94c6e587d840dca040434b94699652))

## [1.5.17](https://github.com/glincker/levelrail/compare/v1.5.16...v1.5.17) (2026-11-29)


### Features

* domain detail page with one readiness strip and balanced settings cards ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* **security:** nudge accounts without 2FA to set up an authenticator app ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* sign and verify add-on pack files from a key file ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))


### Bug Fixes

* apply writes a vault ref before unsetting the plain env key ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* buildah builds report their driver and cache hits, quieter failures, clearer control plane build host ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* check the env contract when env is written, applied, restored or rolled back ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* classify add-on, hub and env contract routes in the authz guards and clear lint findings ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* dashboard Start tab paints its sections independently instead of one grey block ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* git push builds, queued builds and held git replays now honor the env contract in block mode ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* image and build deploys now run the env contract gate and the CLI prints its warning ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* keep the screego description and slogan in step with its manifest and silence a false credential lint ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* promote, bulk, scheduled, approved, compose and multi-service deploys now run the env contract gate ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))
* screego health probe on /health, neutral logo for four templates ([b5424a1](https://github.com/glincker/levelrail/commit/b5424a139245079b9113292c45e7aa274a3f997b))

## [1.5.16](https://github.com/glincker/levelrail/compare/v1.5.15...v1.5.16) (2026-11-29)


### Features

* a build waits a bounded time for a runner of its platform ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* a deploy blocked by the env contract lists the key names and reasons with a fix link ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* a deploy with a missing, empty or malformed key warns or stops before any container changes ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* add regen -explain-budget for fan-in and perf budget failures ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* add regen -resolve for conflicts in generated outputs ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* add-on settings and read-only add-on API ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** deterministic language pack builder for every locale ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** fetch the signed index over https, cache it, install packs ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** hash verified install store with atomic swap and rollback ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** install a signed pack file offline ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** signed add-on downloader with install, remove and rollback API ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** update installed data packs automatically ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** validate add-on manifests for data pack kinds ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **addons:** verify a signed add-on index and revocations ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* agent build requests carry an optional driver and platform, and agents advertise build_driver_v1 plus the drivers they run ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **api:** add-on refresh, install, remove, rollback and index routes ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **api:** list installed add-ons and serve language packs ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* apps declare required env keys once, with format and secret rules ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* apps env contract show, set and check, and contract violations in get_app_env ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build engines and elastic runners are visible and controllable ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build placement skips nodes that do not offer the requested driver, with older agents counted as buildkit only ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build runner worker with dry run events, idle destroy and orphan sweep ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build unsigned language add-on packs on release ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* builds drivers and builds drivers set in the CLI ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* CI runs the regen drift check on draft PRs ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* classify monitors and count visitors from human page views only ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **cli:** addons list, index, refresh, install, remove, rollback and offline validate ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* content-addressed pipeline step cache ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* contract rules can be added, edited and removed with format and secret toggles ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* dashboard shows env contract violations with a fix action ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* deploys why names who changed each env key since the last good deploy and which env contract rule the app breaks ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **doctor:** add-on index, trust root, pack integrity, revocation and version rows ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **domains:** one certificate cell with badge and a single expiry line ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **domains:** short one-line DNS warnings with a Fix DNS action ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **domains:** status filters, sort, labeled search column, sticky bulk bar ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* each contract violation has a fix that focuses the key, adds it or converts it to a secret ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic and lease_gen columns with one pending create per architecture ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic preview reads real runner rows, prices and worker events ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic runners are destroyed when the module is off, and builds wait for a platform ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* Engines panel on the Runners page ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* env check CLI and actions/env-check for CI ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* env check for CI, stable contract failure code, contract seeding from compose ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* env contract card on the app env editor lists mode, rules and live violations ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* env contract strings in en, de, fr, es, pt-BR, ja, ru and zh-CN ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* env lint checks dotenv files offline for bad keys, duplicate keys and credential-looking values ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* generate the CLI dispatched verb list from the dispatch switches ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* get_hub, get_env_contract (rules, or violations with check) and get_deploy_why read tools wrapping the existing read routes with the same ability, keys only and no values, slim output schemas to stay in the token budget ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* hourly rollups gain monitor, human view and session columns (migration 3364) ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* hub API and CLI that list deploys, pipeline runs and build nodes together ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* hub page and pipeline run view in the dashboard ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **i18n:** load add-on language packs from the API ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* ko build driver for Go apps and router sets the build platform ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* ko build driver for Go modules without a Dockerfile ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* map 15 more templates to thesvg marks through the generated logo mapping ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* node agents offer buildkit and, when a buildah 1.24 or newer is on PATH, buildah, and refuse a build for a driver they lack ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* notification centre lists recent env edits per app, key names and actors only for callers with read:sensitive ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* one run, stage and step view for deploys and pipelines ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* operator-supplied extra bot patterns setting, no network fetches ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* People sparkline shows human page loads with an all-requests toggle, visits estimated with a session timeout setting ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* per-job pipeline retry and cancel, rerun of failed jobs, and a live CLI stage view ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* pipeline jobs are placed through the build placement order ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* pre-commit regenerates and stages generated files ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* provision and destroy cores shared by the handlers and the build worker ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* regen builds generators lazily, trims its cache and times each run ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* regen manifest and runner list every generator with its fix command ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* regen stages its own outputs and runs check guards ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* router sets the dispatched build platform from the node arch ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* runner and placement lists mark elastic nodes ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* runners API reports the effective build driver and per node driver capabilities ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* seed env contract from compose required references ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **settings:** add-on platform runtime settings ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* stable env_contract_blocked failure code ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* stored visitor rollups split monitors, humans-only People series and visit estimate ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* strict stage graph for version 2 pipeline definitions ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* the build runners list shows each node's advertised drivers ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* the Buildah driver hands a node build back as a docker-save tar through the existing transfer path ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* twelve starter pipeline templates ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* Visitors card shows People first, other traffic counts and an ingress footer ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** add-on language packs in the dashboard ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** hub per-job retry and cancel, status chips with counts ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** installed add-on languages in the language picker ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** read-only Add-ons settings page ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))


### Bug Fixes

* a built image tar must name exactly the requested tag before it is loaded ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* a cancelled or failed buildah build no longer leaves a working container behind ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* a Mac build node is picked from the build placement order ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* apps visitors CLI and client now carry sessions, other_traffic and monitor class, printed as People, visits (estimate), Other traffic and the ingress footer ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **apps:** a failed digest resolve on create shows as a warning with its reason ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* arm64 compatibility data and gallery index match the mediamtx image change ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build requests refuse tags that start with a dash or are not image references ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* darwin build nodes build linux images, so the placement order and arch filter no longer skip them ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* dedupe visitors per salt period across rollups and restarts, fold IPv6 to /64, count 101 as 2xx, read the window start hour whole ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* deploys why client and CLI now carry changes.env_by and env_hints (key, action, actor, source, time; rule key, kind, reason), never values ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* Domains setup steps show a completed body, the server address and the Start tab share one source for the public IP, and the help button is labelled on small screens ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* drop the advisory upgrade item from the feed source ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* dry run withholds creates only, teardown with the module off is always real ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic runners always return images as a tar and never get registry credentials ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic runners and node build drivers are safer to run unattended ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* elastic runners are destroyed in the account they were created in ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* emit the JSON pack container from the language pack script ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* emit the JSON pack container from the language pack script ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* failed rollouts show as failed on deployments, hub and overview ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* harden env contract checks, deploy gate and contract edits ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* hub status label matches deploy rows, and the Visitors section scroll offset ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* ko builds use a private empty config dir and ignore build flags from the environment ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* leftover elastic runners are destroyed when the module is switched off ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* limit what env contract checks reveal to callers without read:sensitive ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* make the deploy gate count only stored secrets and handle lookup errors ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* mediamtx healthcheck probes the control API on the ffmpeg (alpine) image instead of the version flag ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* node labels are added one at a time and never replaced after a failed read ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* preflight codegen trigger comes from the manifest and is never skipped ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **reconcile:** persist a failed attempt after reconcile.inspect_fail_threshold consecutive inspect failures ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **reconcile:** restore the attempt when a later reconcile finds the release serving, never overwrite a serving one ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* require write:sensitive and audit env contract edits, lock merges ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* reviewed execgate entries for scripts/regen and test/mcp-e2e, dev-only tools with fixed argv ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* runner limits hold until a destroy is confirmed, destroys run before creates ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* set GH_REPO on the nightly summary job so gh issue and label commands work without a git checkout ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **sleep:** a stack held by a blocked or unreadable member now says so in status ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* the app shell stays on a hard load and the deploy heading shows the full image name ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* the monthly runner budget counts what live runners will still cost ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* the orphan sweep and teardown skip when nodes or labels could not be read ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** pull step reads resolve_digest and image_pull trace rows ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** restore a saved add-on language once the add-ons list loads ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** table rows no longer rely on a tr as containing block ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))


### Performance

* **api:** cache app status buckets per visible app set ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* apps list live summary keeps pointers to the page rows, not copies, and reads the viewer ability only when a database is listed ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* cap go -p per heavy slot and share the Go cache with -trimpath ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* light pre-push for archive, work and agent branches ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* overlap tsc with Go checks and skip vite for test-only web diffs ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* route host sanitizing reuses the input slice when every host is valid ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* ship only referenced doc images in the embedded dashboard ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* skip pre-push for an already verified tree ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** fleet tiles, next steps and recent activity show their own skeleton while the rest of Start renders ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** last dashboard counts are kept for 30 minutes and not refetched on every focus ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** skip unreferenced doc rasters in the embed ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* **web:** the dashboard route no longer awaits apps-summary and the app sample before rendering ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))


### Documentation

* add feature status rows for build drivers, elastic runners, env contract, hub, step cache, per-job controls and visitors ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* build drivers on nodes in the build node routing page ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* document step cache keys and trust rules, per-job retry and cancel, and job placement in pipelines ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* record the 2026-11-29 local MCP run in feature-status ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))
* state that the env contract is checked before deploy only, add env lint and check visibility ([561efe8](https://github.com/glincker/levelrail/commit/561efe8bf685ef8e789861902ba9bc7f99cb28e1))

## [1.5.15](https://github.com/glincker/levelrail/compare/v1.5.14...v1.5.15) (2026-11-28)


### Features

* Levelrail v1.5.15 ([#1778](https://github.com/glincker/levelrail/issues/1778)) ([f27e9bd](https://github.com/glincker/levelrail/commit/f27e9bdc70b966b1a86ac8165f17963977e0ff68))

## [1.5.14](https://github.com/glincker/levelrail/compare/v1.5.13...v1.5.14) (2026-11-28)


### Features

* add dragonfly, postgrest, sshwifty, gokapi, cobalt, quickwit, manticore, tududi, donetick and dgraph templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add gancio and parseable templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add kubo, mumble, cinny, mediamtx, screego, rqlite, pinry and plik templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add memgraph, piwigo, hammond, graphite, casdoor, perplexica, nzbhydra2, medusa, znc and airsonic-advanced templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add portkey-gateway, gotosocial, microbin, chhoto-url, yopass, profilarr, kafka-ui and unmanic templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add sickgear, lazylibrarian, tvheadend, openvscode-server, ngircd, projectsend, redis-stack, jdownloader and cronicle templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* add template icons ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* announcement banner and page ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* announcement tooling and schema ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* announcements in the CLI ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* bind udp and direct ports with conflict checks ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* branded qr code and honest app urls ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* build parallelism default for small hosts ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* classify template install failures as compat gaps ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* compose fidelity for platform, network mode and capabilities ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* conflict aware env editor ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* dashboard for grant review, platform blocks, compat badges and advisor savings ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* deploy failure explanation ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* doctor lists apps on the legacy vault path ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* dozzle template and docker api grant flag ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* env apply in the CLI and MCP tools ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* fence tokens on destructive agent actions ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* gpu inventory and placement for gpu templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* host network and device grants for templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* image and build cache gc with dry run ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* import fidelity report for compose and docker run ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* install templates from sources ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* installer swap prompt for small hosts ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* instance id in the CLI, bundle and backup manifests ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* Levelrail v1.5.14 ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* low memory and swap helper ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* node picker, per-server cost shares and import report in the dashboard ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* node prices feed right-sizing savings ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* node targeting for compose and template install ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* one validator for env keys and values ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* per-app share of the server bill ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* platform preflight and delete race on template install ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* private template sources ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* replica scale stepper ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* replica spread placement and setting ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* right-sizing shows reclaimable memory and weekly digest ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* scoped docker api grants for templates ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* selfh.st candidate pipeline and template lint fix ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* signed announcement feed core ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* sleep idle apps from advisor findings ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* spend caps really pause apps ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* token list filters and bulk revoke ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* tokens hygiene doctor check ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* tokens in the cli ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* tokens page filters, grouping and bulk revoke ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* translate the new app page and instance id strings ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* versioned atomic env apply ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* wire docker api grants at boot ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* wire fence tokens into placement and node failure ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* wireguard preflight and wg-easy template ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))


### Bug Fixes

* a kept database volume is never reused by another team ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* api and e2e tests match the reserved-name, stack-name and token status rules ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* app scoped secret access refuses reserved namespaces ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* app volume backups are owned by the app instance that made them ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* apps, databases and stacks share one name check ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* attention items respect app visibility ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* backup routes check ownership and the history is filtered ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* build and registry cache are owned by the app instance ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* cli command tree and apiclient guards for this release ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* cli secrets set replaces plain env atomically and env set retries on unrelated conflicts ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* compose deploy cannot write secrets into reserved or foreign namespaces ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* compose deploy locks every derived name ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* control plane secret namespaces are reserved on every service name writer ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* database page opens at the top ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* database references are bound to the database instance ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* deleted database credentials never reach the next owner of the name ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* device login notices are a root only channel flag ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* docker api logs profile for log viewers ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* doctor explain entry for kernel_modules ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* emergency token fails closed when the audit write fails ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* env apply and restore use the shared validator ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* env revision restore honors the protected app gate ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* exec health probes in shell-less images ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* expired tokens are not active and emergency tokens are capped ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* fence cleanup tokens and post-hoc rejection ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* full env rules on clone, import, iac and provider writers ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* full env rules on every remaining writer ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* harden template source sync ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* hostswap runs host commands through the approved exec path ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* instance identity getter uses the generated helper ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* integration and database attach namespaces are authorized ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* keep licence, source and attribution fields when exporting the registry ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* legacy vault paths are vetted before the platform credential reads them ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* locale plural parity for the advisor sleep button ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* logs profile allowlists and dozzle auth ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* lower package fan-in for the secret guard ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* make fence tokens safe by default ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* migration hub target cannot be steered onto another resource ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* multi service previews cannot take another team's app name ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* names are admitted before any secret is written ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* netguard refuses a blocked dial cleanly when no opt-in env names are given ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* no dual copies between plain env and secrets ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* node targeting filters nodes before choosing ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* one validator and one source of truth on every env writer ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* platform preflight uses the docker daemon platform ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* postgrest compose escape and registry export ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* preview and branch env use the shared validator ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* probe fallback without a port ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* project scoped tokens cannot reach organization env ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* purge always drops parked secrets ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* register template source wire cap setting ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* report a corrupt fence book and fsync saves ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* reserve traffic export, dns providers and database names ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* reserved name apps are refused by every secret handler ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* source template install test follows the approval flow ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* swap helper memory detection ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* template source review and cap hardening ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* the announcement fetch uses the guarded dialer ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* the legacy vault refusal is recorded as a security event ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* the logs grant is refused on multi team instances ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* tighten docker api grant scoping ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* tighten host network and device grants ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* token bulk routes are classified for tenants ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* undo of a deleted app restores its secret values ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* undo rollback never erases the live secrets ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* undo tells you what it could not bring back ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* unnamed production builds keep the repo derived railpack cache id ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* validate app names on clone and in the store ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* wg-easy manifest description ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))
* wg-easy ports, exposure rebase and compat classification ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))


### Performance

* lazy-load overview side cards and trim docs search excerpts to fit the bundle budgets ([77631b2](https://github.com/glincker/levelrail/commit/77631b2b65588b50cbcbe7bf1a1e4f7d3da352f6))

## [1.5.13](https://github.com/glincker/levelrail/compare/v1.5.12...v1.5.13) (2026-11-27)


### Features

* demo shows sample AI chat, terminal and SQL output and drops failure toasts after a read-only refusal ([d569c10](https://github.com/glincker/levelrail/commit/d569c10a5d2ec8560851d9952eff58365b764812))
* demo shows sample results for new app, database, env save, scale, domain DNS check and empty logs ([036bda0](https://github.com/glincker/levelrail/commit/036bda00a2e064257bd56f934f10e43a3dda25a2))
* demo shows sample results instead of read-only dead ends ([53c14fa](https://github.com/glincker/levelrail/commit/53c14fa4276fe130e4a35532b85472583ca454fc))


### Bug Fixes

* add the import sample strings and Russian plural forms to every locale ([1ce34a0](https://github.com/glincker/levelrail/commit/1ce34a09623b5af504106b955c5c9ed0458a1bc4))
* connect the git source and register its webhook when a build carries a repo and ref ([ab1c520](https://github.com/glincker/levelrail/commit/ab1c5208840f97eb85da5f770b2df7ed9925abd5))
* demo template deploy shows one notice and repo import returns a sample plan ([2999149](https://github.com/glincker/levelrail/commit/2999149c73746621bc707fb1aa5b02506f92635c))
* merge env in one column-scoped transaction so env set cannot lose variables ([6cefefd](https://github.com/glincker/levelrail/commit/6cefefd45af5355acbed0b2d20844dbe54356c0e))
* rebase or revision-check every read-modify-write desired service save so env updates are not lost ([4f14dcc](https://github.com/glincker/levelrail/commit/4f14dcc477ed569b947aa2753e9075143d3696a5))
* replace the stored local-issuer fallback certificate and retry public issuance once DNS resolves ([abbcf00](https://github.com/glincker/levelrail/commit/abbcf00079706e1934f1f29cbc8784b6226138f3))
* restore experimental flags after DocumentDB gate test and pin them in environment tests ([63f3f23](https://github.com/glincker/levelrail/commit/63f3f23961f15f822fc0b0b68682025441968e44))
* revision-checked desired service saves so a deploy cannot overwrite env ([46037c6](https://github.com/glincker/levelrail/commit/46037c66605f39a638264ac5ea94daf7667dc143))


### Documentation

* add the AI install page to the nav and list the intro pages in llms.txt ([277757a](https://github.com/glincker/levelrail/commit/277757a7427b7626fbfd2a5dfd34d3fa9135bc5c))
* add what is Levelrail, lower infrastructure cost and category comparison pages, rework introduction ([d2ab188](https://github.com/glincker/levelrail/commit/d2ab1883b3a1ce5bc46f5ec1c7e89c0b2b6ca67d))
* importer pages, migration overview cleanup, indexability fixes ([ae7d377](https://github.com/glincker/levelrail/commit/ae7d3776bb708728c9157432f2b726d6b9e0e743))
* install decision hub, outcome and verify steps, install with an AI agent page ([7c134d8](https://github.com/glincker/levelrail/commit/7c134d8ee14251f06700743183d0f0a70284bc27))
* migration hub cards, Vercel page structure, front matter, llms.txt migration pages ([de67ec9](https://github.com/glincker/levelrail/commit/de67ec9b3a98bb2649a71d759957cbd9e89240bd))
* name products in the comparison page and cost table with links to their own docs ([ca63000](https://github.com/glincker/levelrail/commit/ca630006cabbed57af812ede545a9d6a4f90149c))
* regenerate all-pages ([67dd062](https://github.com/glincker/levelrail/commit/67dd062232a775ba63f0b3f3aa95237bd6f4343d))
* regenerate all-pages ([7d7abbc](https://github.com/glincker/levelrail/commit/7d7abbc2b24bbe7fa402e50a144a00fcf147eee9))
* regenerate all-pages for new overview pages ([ddc7f36](https://github.com/glincker/levelrail/commit/ddc7f3640eced8a8aba7d546a5feca8ceb5c7b27))
* regenerate the all-pages index ([6d5fae9](https://github.com/glincker/levelrail/commit/6d5fae9993dad888f5fb966c1736ab14aac94b14))
* restructure 12 concept pages with at-a-glance cards, tabs, tables and accordions ([33b91aa](https://github.com/glincker/levelrail/commit/33b91aa1c4090699124fbff6b1970fdf42a508ef))
* restructure migration and import pages with outcomes, tabs, accordions and question headings ([1d72719](https://github.com/glincker/levelrail/commit/1d727198c3d2abf982588a49c146d47fe6e23a38))

## [1.5.12](https://github.com/glincker/levelrail/compare/v1.5.11...v1.5.12) (2026-11-26)


### Features

* new Levelrail wordmark and by GLINR Studios lockup ([#1760](https://github.com/glincker/levelrail/issues/1760)) ([a7b27db](https://github.com/glincker/levelrail/commit/a7b27dbab69df87a68867685f35c94f5f2ba67c8))


### Documentation

* add the app metrics screenshot ([#1750](https://github.com/glincker/levelrail/issues/1750)) ([b8c0fa0](https://github.com/glincker/levelrail/commit/b8c0fa0218ba50e2cf80faa1d8150b6a46d8c5c2))
* add the Reddit community badge to the README ([#1757](https://github.com/glincker/levelrail/issues/1757)) ([75d8dc1](https://github.com/glincker/levelrail/commit/75d8dc14e6849d30c86ebe1c55f61e896d851332))
* fresh dashboard screenshots, README carousel and thumbnails ([#1744](https://github.com/glincker/levelrail/issues/1744)) ([75f1e22](https://github.com/glincker/levelrail/commit/75f1e22d0eea6cdc7ec9414d5ba712a884b4b8ac))
* match the subreddit name casing in the README badge ([#1758](https://github.com/glincker/levelrail/issues/1758)) ([a686a43](https://github.com/glincker/levelrail/commit/a686a434aa626dad1843e1f4d0dbad83cf32722b))
* new Levelrail wordmark and by GLINR Studios lockups in the READ… ([#1759](https://github.com/glincker/levelrail/issues/1759)) ([4fd72ea](https://github.com/glincker/levelrail/commit/4fd72ea6811018f67c3526168aee90e14a0318a4))
* new Levelrail wordmark and by GLINR Studios lockups in the READMEs and docs nav ([#1756](https://github.com/glincker/levelrail/issues/1756)) ([346a499](https://github.com/glincker/levelrail/commit/346a49987119262f9d8b54a534920168991692cd))
* README header lockup, language row under the nav and no outdated screenshots ([#1742](https://github.com/glincker/levelrail/issues/1742)) ([3c86e88](https://github.com/glincker/levelrail/commit/3c86e8856de3b1ea9c02c64f674618f298964820))
* refresh all dashboard screenshots, remove outdated ones and keep one source ([#1748](https://github.com/glincker/levelrail/issues/1748)) ([1c3e199](https://github.com/glincker/levelrail/commit/1c3e199a7800c364378c7ce3b736d331ba2ed2b3))
* regenerate the product tour after the screenshot refresh ([#1755](https://github.com/glincker/levelrail/issues/1755)) ([a1e3c36](https://github.com/glincker/levelrail/commit/a1e3c3638c7c942a7957db8e313f7b0a0d5f3586))
* restore the screenshots the website needs, freshly captured ([#1749](https://github.com/glincker/levelrail/issues/1749)) ([cb338b6](https://github.com/glincker/levelrail/commit/cb338b66862baba5fc75d53079beec9bc9fd518e))

## [1.5.11](https://github.com/glincker/levelrail/compare/v1.5.10...v1.5.11) (2026-11-26)


### Features

* add DocumentDB managed database engine behind a beta flag ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* alerts card on the database monitoring page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* allowed sources and linked apps on the networking page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* backup setup call to action when upgrades lack a backup target ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* backup storage setup flow with provider presets ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* branch clone worker, live branch dumper and expiry job ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* connect dialog stack and location picker ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* connect dialog with framework snippets and config downloads for databases ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* connect hosted database modal ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* connect snippets for more stacks ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* data export page and add flow redesign ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database access resolver with explicit deny precedence ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database alert kinds in the alerts UI ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database branch API routes with clone and expiry wiring ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database branch store, lifecycle core and delete guards ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database branches page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database crash loop thresholds are live runtime settings ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database dashboard redesign with logos, list, home navigation, overview, monitoring and explorers ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database exposure levels on the networking page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database health alert rules ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database integrations catalog with API and CLI ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database integrations page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database Networking, Access and Credentials pages and explorer status strip ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database statement audit table, batched writer and retention settings ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* databases connect accepts a connection URL ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* destructive statement confirm in the SQL console ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* doctor check for crash looping databases ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* doctor row for database alerts ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB explorer limits are runtime settings ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB explorer routes ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB explorer UI ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB local engine ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* en-GB overlay locale with US and UK English switcher ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* explorer capability model and GET /databases/{name}/explorer/capabilities ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* hosted database presets, URL parser and probe before save ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* hosted provider logos and verify TLS modes in the form ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* leftover volume list reports the detected engine and version ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* levelrail databases branch commands ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* locale strings for the hosted database flow ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* MongoDB CLI verbs and viewer hardening ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* MongoDB collections and find routes for the database viewer ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* MongoDB viewer target with read-only operation guard ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* pick the latest stable database version automatically when none is given ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* Postgres database metrics collector ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* record explorer statements in the audit and add the audit API and CLI ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* Redis family explorer with typed values, info, slowlog and clients ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diagram view on the tables page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diff API and CLI for database branches ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diff drawer on the branches page ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diff engine and live caps for database branches ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* SQL editor v2 with tabs, autocomplete, export and explain tree ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* start the database statement audit at boot ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* statement activity drawer ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* status tooltip shows the database crash hint ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* write unlock dialog and countdown ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))


### Bug Fixes

* a data volume owned by another instance is not reported as missing ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* add the database id column to the audit table as a migration ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* apply provider TLS presets and keep TLS on for pasted URLs ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* audit fingerprints identify the normalized statement ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* backfill missing dns_token_providers rows and treat a missing row as not configured ([#1720](https://github.com/glincker/levelrail/issues/1720)) ([4c42737](https://github.com/glincker/levelrail/commit/4c427376ee9d9ce14d382f0d67a04e7b3d9b4348))
* bound database audit rows and refuse writes when the audit queue is full ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* bound, mask and cap database audit rows ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* branch authz and lifecycle hardening ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* branch clone data safety ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* branches page issues found in a real run ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* connect dialog uses the reconciler's real users, databases and passwordless redis ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* database status shows crash loops with the last log line and a hint ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DocumentDB review fixes: mongodb URLs, flag gating, telemetry off, TLS, backups, version pattern ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB connect snippet uses static local credentials ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* DynamoDB explorer listing is bounded and tolerant of vanished tables ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* external database update and adopt reject a connection url for another engine ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* harden MongoDB viewer with operator allow list, system namespace block and read limits ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* integration fixes ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* integration fixes round 2 ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* integrations docs links use the card docs field ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* keep declared latest stable in IaC and Terraform, harden the latest resolver and tag lister ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* match environment-kind resources in policy lookups ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* refuse a database over an incompatible leftover volume, stop crash loop redeploys and show explorer error states ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* register the DynamoDB commands in the CLI command tree ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diagram issues found in a real run ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* schema diff issues found against a real postgres ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* SQL editor completion popup placement and run shortcut ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* treat double quoted text as strings in mysql statement fingerprints ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* use the shared getter in the branches client ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* use the shared getter in the integrations client ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* validate external database identifiers and pass the database as an option ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))


### Performance

* explorer viewer cache with bounded queue and cached deployments summary ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* lazy load shell banners and whats new off first load ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))
* load sidebar nav icons in a deferred chunk ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))


### Documentation

* README introduction, alternative keywords and one-line install ([#1740](https://github.com/glincker/levelrail/issues/1740)) ([f16d35d](https://github.com/glincker/levelrail/commit/f16d35d5dc801256701d9b12754028a41be069d6))
* README visuals, plain wording, star history and GLINR Studios credit ([#1741](https://github.com/glincker/levelrail/issues/1741)) ([89c6bb7](https://github.com/glincker/levelrail/commit/89c6bb73ad98e0842adb3de920e8da58d66cfb90))

## [1.5.10](https://github.com/glincker/levelrail/compare/v1.5.9...v1.5.10) (2026-11-25)


### release

* v1.5.10, safer deletes, reconciler lag, metric rollups and clearer updates ([#1716](https://github.com/glincker/levelrail/issues/1716)) ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))


### Features

* add pure log normalizer for failure clustering ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* automatic upgrades wait one day after a release by default ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* cached update notices in the CLI and one-line update status in the agent ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* create a preview from a CI-built image via API and CLI ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* deny test for per-app auto rollback override write ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* doctor check for docker live-restore ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* doctor shows CLI update state and base image warming ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* explain why a deploy failed from stored facts ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* github action preview and pr-number inputs with PR comment ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* Go SDK package generated from the OpenAPI document ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* goal-first entry and prefilled forms in the create modal ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* keep encrypted env revisions with a names-only diff ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* levelrail-cli schema prints a JSON schema per command ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* live remote MCP toggle and per-caller deploy and alert stream events ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* log template miner with per-deploy template store ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* metric tier retention and query ranges are live settings ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* next-step hint on empty connections, bindings and ai sessions lists ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* one status line for automatic updates with local time, hold reason and action ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* one-click compact sidebar preset and a live setting for how many API routes the health page tracks ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* optional outbound dead man's switch ping ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* Pages deploy notifications card in site settings ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* Pages failed deploys show a plain-language fix hint ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* pages first-deploy success view with live URL, deploy time and next-step chips ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* phone status home with confirmed actions and bottom tab bar ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* preview env changes and restore earlier env revisions ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* Python SDK generated from the OpenAPI document ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* read-time collapse of repeated log lines ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* reconciler lag gauge, live resync and lag settings, doctor check ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* send confirm name when restoring a recently deleted app from the dashboard ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* ship alerting.db in the encrypted control plane backup and restore it ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* soft delete keeps app history, name reserved, guarded restore ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* translate 1.5.10 locale gaps for de, es, fr, ja, pt-BR, ru, zh-CN ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* translate settings for de, fr and ja ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* wire reconciler lag into metrics, health and alerts ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))


### Bug Fixes

* anchor service container match and combine replicas into one telemetry sample ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* apply metrics rollup and prune intervals live ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* apps delete prints the restore command and undo deadline ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* apps scale notes that create-time limits recreate the container ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* average replica gauges, skip counters on failed stats, filter log targets by owner ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* buildkitd container restarts with the docker daemon ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* **build:** start the base image warm loop ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* changing an app's disk IO caps now recreates its container so they apply ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* clearer CLI and API error text, flags and help ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* CLI and API polish from the v1.5.9 QA ledger ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* close legacy webhook and failed purge gaps ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* close personal builder scope gaps ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* close remaining function data gaps ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* cumulative byte metrics read the running total from rollup max ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* cumulative lookback follows sample interval and prune keeps it ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* cumulative metrics roll up as reset aware increase ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* database restore needs the typed name and runs under a name lock ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* database restore rechecks under lock, rolls back on failure and clears only its own row ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* goal labels wrap instead of truncating and the sidebar dialog no longer scrolls sideways ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* guard image update and OIDC discovery requests ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* guard OIDC token exchange and tighten probe and redirect checks ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* harden app soft delete and restore ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* harden dead man's switch redirects, arming and url check ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* harden deploy failure samples ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* harden env revisions ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* harden lag alert, Go SDK client and log collapse ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* image preview handler decodes its body through decodeJSON ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* list deploys why in the command tree ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* list status-page uptime-report in the command tree ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* move overview details and traffic strings to i18n ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* node placed-service metrics keep rollup counts and min and max so long ranges stop averaging averages. ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* option drift recreate stops gracefully, skips legacy labels and covers recreate strategy ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* purge function webhook and key-value data with the app ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* require root for upgrade attempt actions and pin the self-upgrade signer to release tags ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* restore routes decode the confirm body with the shared helper ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* rollback target list matches what rollback accepts ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* rollup metrics weigh by sample count and keep min and max ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* scope personal builders to their owner and bind build results to assignments ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* show why an automatic upgrade is held when the plan lookup fails ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* stage both restore files before swapping, harden bundle unpack, keep backing up when alerting.db is unreadable ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* tests and dashboard follow-up for the CLI polish batch ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* translate remaining ru and ja strings ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* wire cumulative lookback and cap target to live runtime settings ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* zone drain back button, responsive pool form and aligned what-if table ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))


### Performance

* buffer docker events and bound the drain so bursts coalesce ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* coalesce a burst of docker events and nudges into one reconcile pass ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* safer log budget, platform restarts, batched retention and live log cap ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* size cap counts metric tables only and prunes to headroom ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))
* telemetry read pool and post-prune checkpoint so retention sweeps never stall readers ([9825a7f](https://github.com/glincker/levelrail/commit/9825a7f9b5912c33fd10fcead0bc7e963bcf50d7))

## [1.5.9](https://github.com/glincker/levelrail/compare/v1.5.8...v1.5.9) (2026-11-22)


### release

* v1.5.9, nodes, rollouts, DNS and CLI polish ([#1671](https://github.com/glincker/levelrail/issues/1671)) ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))


### Features

* add dotnet, bun, deno and java framework presets ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* advisor card on the app overview with preview and apply ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* alert links to logs and deploys, per channel message template ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* alert on backups far smaller than usual and serve the doctor report from cache with refresh=1 ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* alert when a DNS provider credential is revoked or lacks zone rights, list idle apps with sleep savings on the cost page ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* Angular, Vue CLI, SolidStart, Qwik, VitePress, MkDocs, Zola, Gatsby and Phoenix presets ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* apps bulk --project selector with server-side project filter ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* attach a runbook link or note to an alert rule, shown in notifications and the Inbox ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* backup run window and upload speed cap as live settings ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* build cache age prune, warm base images, node pools in the dashboard ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* build farm summary card with builds per hour, queue wait and slot use ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* bulk scale and rollback for apps, bulk limits as live runtime settings ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* bulk set-memory, set-cpu and set-env with quota check and before/after dry run ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* canary health and alert rollback signals, editor extension ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* clean up disk on remote nodes through their agent ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* cli default output, ndjson, template, prompt and empty-list hints ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* CLI error and hint polish from the real-run QA pass ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* cli error next-step footers and stranded memory report ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* cli link, shared --dry-run, completion install, command search, app.yaml default app, --json fields ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* CLI profile management and all-profiles read verbs ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* CLI short and user aliases, watch on status and list verbs ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* dashboard DNS provider coverage, docs links and update toggle clarity ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* databases and incidents topics on the shared change stream ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* deploy duration regression alert with the stage that grew and live percent settings ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* deploy history and node event retention with a per-app row limit ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* DigitalOcean, Hetzner and Azure DNS providers for zones, records and DNS-01 ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* disk IO caps and bandwidth setting for app containers ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* DNS provider follow-ups ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* docs --json lists flags and examples per command, docs --format man emits man pages ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* domain registration expiry alert and major upgrade go/no-go check ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* edit log alert rules in place from the dashboard ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* error explanations with raw text, dashboard site drop, fix_command in CLI JSON errors ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* escalate an unread alert to a second channel after a per-rule delay ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* event driven reconcile as a live runtime setting, default on ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* fair build queue across projects with a live build.fair_share setting ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* fast warm-up cadence for the first readiness probe retries ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* global --api-timeout and --api-retries, --no-input and a shared confirm helper ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* GoDaddy DNS provider and shared-layer aware image reclaim estimate ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* guided control plane move, render.yaml Blueprint importer, bulk node actions ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* help glossary page, copy support details and apps list grouping ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* hide secret-looking env values in bulk set-env results ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* hot API routes and costliest statements on control plane health ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* hover glossary Term for jargon in app overview, domains and nodes ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* image auto-update follows the newest tag inside a semver range ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* image update review line and crash loop backoff view ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* interactive app picker when the app name is omitted, flag value completion for output, status, kind and context ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* keyset cursor paging for deploy attempts, builds and node events ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* keyset cursor paging for the apps list ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* live metrics sample interval and slow request threshold, slow request list on health page ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* live stream cap setting and app gauge autoscale form ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* login --with-token from stdin, doctor --bundle support zip, tab completion of app, project, env and profile names ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* measured cutover gap on the deploy timeline with live window settings ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* monthly app uptime report and notes for skipped releases ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* name the first cache miss and likely cause per build stage, add search all time to log search ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* node dependency cache cap and image bloat warning with grown layer ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* node pools and per-app image warm targets ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* noisy neighbor attribution and guided init with launch card ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* off-server backup nudge, plain impact list in confirm dialogs, restore check-your-app step ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* offline fly.toml and netlify.toml importers ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* offline import of app platform specs and service YAML ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* one click build memory suggestion after an OOM build ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* one confirm rule for apps delete, bulk, doctor, fixes, apply and revoke ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* one-address email alerts in quick setup and built-in Matrix and Zulip channels ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* optional node id on uptime monitors with validation ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* origin certificate expiry guidance and slow upstream hint ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* per-app IO and network caps reach containers and are live settings ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* per-app IO and network limit fields, per-app metrics presence ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* per-command flag completion and PowerShell completion ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* pin a backup to keep it forever, skipped by retention, pruning and delete ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* Porkbun and deSEC DNS providers, copyable record fields in the registrar guide ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* post-deploy watch ignores deliberate sleep and wake ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* post-upgrade smoke tour and full audit CSV export from the dashboard ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* pre-pull images on remote nodes and batch remote container lookups ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* pre-pull the image on the target node before a move or drain stops the source ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* prefill required env vars from repo on git create form and add per-app next-step banner ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* quota defaults as live runtime settings and live usage in the quota card ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* record matched route patterns for slow and hot API routes ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* registry retention, pull-through cache mode and garbage collection report ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* remembered More options folds on create forms and form recipes (contact, newsletter, feedback) ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* renew certificate with reason and surface the CA error ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* repeat unread alerts on a live interval setting ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* restore an app to a chosen node from its latest backups ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* restore preview and backup schedules that pause during import and restore ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* restore to a new server wizard on the Backups page ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* reuse the built image for an unchanged commit and skip low-disk build nodes ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* rolling zone drain, canary agent updates, stranded capacity report ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* rollout abort and template deploy snippets, repo import ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* rollout and canary defaults as runtime settings, pause and resume for rolling deploys ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* scheduled autoscale minimums with time zone windows ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* show RAM fit on template cards and per-template after-install steps ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* skip quiet apps in reconcile passes until an event or change, end readiness early on a wrong app port ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* sleep wake timing warning, pre-wake on open, optimistic stop and start ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* staggered bulk actions with batch size, pause and halt on fail ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* sticky canary visitors by cookie with a live canary.sticky setting ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* storage use by part with one click prune in control plane health, add to home screen card with push step on mobile ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* team build minutes in usage export and terminal pager for long output ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* terraform DNS and catalog coverage, CLI undo hints ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* tui fuzzy jump palette and confirmed scale and env edit ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* turn uptime monitors on from Settings without a restart, add dns and ping monitor kinds ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* undo window for deleted apps and databases, OOM card with one-click memory raise ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* vacation freeze switch that pauses deploys and jobs for N days and lifts itself ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* web image update version range and warm image targets ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* zone drain dialog option and per node memory report in the what-if view ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))


### Bug Fixes

* authorize resource refs in bulk rollback and monitor create ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* document init prompt flags in usage ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* org isolation class for the recently deleted routes ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* pass the preflight guards after the batch landed ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* register config context commands in the command tree ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* renumber the image update range migration ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* renumber the registry proxy migration ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* resolve Route 53 zones from the listed zones for DNS automation ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* scope --template rewrite to read verbs and exempt plain config verbs from json ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* scope the DNS provider settings routes ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* skip cli next-step footer when the error already carries guidance ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* type the app gauge autoscale metric ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* type the DNS provider credential field labels ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))


### Performance

* lazy brand logo mount and width-aware chart point budget ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))
* lazy-load route error fallback to bring first load under budget ([6f93a66](https://github.com/glincker/levelrail/commit/6f93a662751f69ddc8dfc8b9906d41274fab3c41))

## [1.5.8](https://github.com/glincker/levelrail/compare/v1.5.7...v1.5.8) (2026-11-22)


### Features

* add an SFTP backup target ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* add log drain presets for Axiom, Datadog and Grafana Loki ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* agent offline buffer ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* agent update and rollback decision ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* app config history with revert ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* app health explainer ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* app overview, rollback fix, agent log level, demo screens and release workflow fixes for 1.5.8 ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* apps list preview state and kind in JSON ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Aurora cluster stop, start and snapshots under the RDS guard ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS account link engine with capability registry and role templates ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS CloudFront and Systems Manager modules, API and CLI, behind off-by-default flags ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS create guard, shared signed client, ECR, ACM, secrets and audit modules ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS EBS snapshots, CloudWatch metrics and logs, and idle detection behind the cloud guard ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS ElastiCache read, snapshot, reboot and guarded delete ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS Lightsail simple servers with guarded create, managed-only changes, CLI and dashboard card ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS RDS and Aurora support behind the cloud guard ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* AWS service modules in API and CLI with runtime guard settings ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* backup dialog built from descriptors ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* backup setup form renders from the field registry ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* backup target and log drain forms, flags and validation come from one field registry ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* build the node agent for macOS and guard it in CI ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* classify apps by kind in the apps API ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud account instance scope, allowed regions, resize quota, events and spend forecast ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud account instances, spend card and access aware gating ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud accounts API, grants and node-providers compatibility ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud accounts list, AWS link wizard and account detail ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud accounts store, grants and pure cloud authorization ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud doctor --deep runs one read only call per enabled service ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud doctor readiness check for AWS and Oracle accounts, with guard policy setting ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud doctor reads the role's attached policies live for the guard policy step ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud instance, spend and access routes with CLI ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud spend readers for AWS, Oracle, DigitalOcean and Hetzner with a cached, rate limited refresh ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* CloudFront and SSM cards and instance events in the cloud accounts view ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Connect DigitalOcean with OAuth in the API, CLI and cloud account wizard ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* database wiring panel ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* default crash loop and 5xx alerts with a master switch ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* deploy detail page with logs first, compact findings, one waterfall and a compact rollout ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* deploy target hints, last-used prefill and build node picker ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* deploy target picker with grouped cloud accounts and nodes ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* DNS provider forms and channel edit sheet from the field registry ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* doctor reports update availability and agent version skew ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* domain DNS check by domain name ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* domain rules push audience ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* domains add --wait ends with the live URL or the exact blocker ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* drain progress and stalled state ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* draw the site and app wiring panels as connected diagrams ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* event webhooks and status page webhooks use the shared field registry ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* failed first deploys explain themselves ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* generic field registry route ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* health preset catalog ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* import plan lists resources, secrets, unsupported features and conflicts ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* instance manager and capability matrix for DigitalOcean and Hetzner ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* keys-only environment diff ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* levelrail fields command ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* log drain auth header ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* login with AWS SSO (IAM Identity Center device flow) for short-lived AWS account links ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* macOS doctor and launchd units ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* macOS node agent, install-the-agent banner, Pages overview and runtime fixes for 1.5.8 ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* node doctor ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* node health timeline ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* node providers list shows linked cloud accounts and an account-aware connected flag ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* notification channel and DNS provider descriptors ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* opt-in agent self-update with signed releases and rollback ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* optional InstanceManager with Oracle and AWS drivers ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Oracle as a first-class cloud account with capability probe, policy kit and multi-account isolation ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Oracle browser session (oci_session) auth with expiry handling, import API, CLI and relogin ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Oracle browser session spend, budgets and instances, live relogin window setting, wizard and relogin UI ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* package-managed agents refuse self-update ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Pages promote and rollback wait for serving ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* paste-your-OCI-config flow for the Oracle credential form ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* pending chip on Pages promote ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* publish the macOS node agent with Homebrew and launchd support ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* real app screenshot previews ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* refusals print the exact next step ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* restart count and database size in the apps list ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* restore test for a database's newest backup ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* right-sizing thresholds and history window are live settings ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* rollback shows the going-live chip ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* route mesh-less nodes through agent tunnels and tighten web push delivery for 1.5.8 ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Russian dashboard translation, README.ru and language nav links ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* self-update requires the staged binary to match the target release ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* setup link prefers HTTPS and explains why when it cannot ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* show cached thumbnails on app cards instead of live iframes ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* show purposeful cards for api, worker, cron and database apps ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* suggest stopped database clusters AWS will restart soon, add guarded EC2 run helper with tests ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* translate the 1.5.8 deploy page and login notice strings ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* up uploads the folder when there is no git remote ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* update anyway override with a short disclaimer ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* update window, channel and per-node hold for agent updates ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* v1.5.8 app previews, node agent self-update, field registry, AWS and Oracle cloud accounts ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* vault_aws accounts sign in through the Vault connection or AWS auth, end to end provisioning and live doctor ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* vault_aws auth method and vault kit for AWS accounts ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* version skew upgrade plan ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* VM logs ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* weekly digest mail ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))


### Bug Fixes

* accept --yes when deleting a Pages site from the CLI ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* agent update rollback only after a fresh install fails ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* app cards always show a labelled preview state ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* app cards show the automatic URL ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* ask for confirmation on runtime settings only when it is needed ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Axiom log drain endpoint ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* backup provider list uses glyph tiles ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* build the control plane for Windows with a shared disk usage helper ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* channel URLs are masked in forms ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* classify bracketed notice and emerg log levels and keep the app hero actions inside the card on phones ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud accounts probe prints its capability rows instead of an empty table ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud provider connection status derives from one account-aware helper across pages ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* cloud services tab, completion tree and guard allowlist ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* database size only shown to users who can see sensitive data ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* development builds are never update targets ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* dismiss CLI login notices and collapse them into one summary row ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* do not offer an update to a build that already carries the latest release ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* doctor explains the update and version skew checks ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* domain alert pushes reach the right team ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* grant IAM actions for RDS, ElastiCache, CloudFront, SSM, ECR, ACM, Secrets Manager and snapshot calls ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* harden AWS SSO login (portal error names, live cloud.aws.sso settings, forget on disable and delete, region at select) ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* harden cloud account auth flows ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* launchd units are written private and reject secret arguments ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* let the dashboard update banner and app chips wrap on narrow screens ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* let the Docker guard accept the SETPCAP cap that database containers declare ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* list Aurora cluster commands in the CLI tree ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* list cloudfront and ssm in the CLI command tree ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* log drain config changes apply while the drain is enabled ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* log drain tokens are cleared when a drain target changes or an app is deleted ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* make the API isolation tests independent of global experimental flag state ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* notification channels list in a stable order ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* open the container image form on the first click ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* oracle instance IPs via VNICs, budget currency, fuller spend table, keep last good forecast ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* preview renders only load the app's own host ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* provider page resources, spend and capabilities read the connected cloud account ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* register cloud CLI subcommands in the command tree ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* rename AWS parameter service setting so it is not read as a credential ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* resetting a runtime setting no longer keeps a stale edit ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* restore the AWS SSO account link changes dropped by the previous commit ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* roll Pages back to the previous production deploy after a promote ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* route EC2 creates through the shared create guard and tag volumes and interfaces ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* Russian language shows its flag in the language picker ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* scope AWS S3 and Route 53 by ARN, S3 tag actions, quick-create URL, Cost Explorer hints and Oracle audit events ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* scope cloud secrets and parameters to a name prefix ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* show friendly labels on promote and rollback rows ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* show the certificate state as a badge on the domain card ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* split proxy route file handling by platform so every target builds ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* stop a Pages site from conflicting with its own domain ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* the local node reports its preflight checks ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* tighten cloud access checks ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* tighten cloud role policy scope ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* version skew report includes the local node ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* web typecheck and Oracle add from cloud accounts without a subnet ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))


### Performance

* cheaper apps list and summary, new read indexes ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* load balancers, jobs and compose stacks refresh from the change stream ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* new telemetry files use incremental vacuum ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* static budget guard and smaller embedded dashboard assets ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))
* telemetry and alert databases sync with NORMAL under WAL ([95a7586](https://github.com/glincker/levelrail/commit/95a75862b0fd65e07b951e50773bfbeec7ee4128))

## [1.5.7](https://github.com/glincker/levelrail/compare/v1.5.6...v1.5.7) (2026-11-21)


### Features

* add a Pages section to the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add a static site option to the New app screen ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add builder dialog, builders view, tier badge and run-builds-on setting ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add domain and DNS setup to Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add levelrail pages CLI for static sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* advertise registry build push, scope the push token and reject shared image repos ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* alert when an app fails its health check and when a running image matches an advisory ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apply the alerts.notify_on_sleep setting live to alert routing ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apps card view with lazy previews, failure reasons and fix links ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apps list TLS column, status chip skeletons, tunnel command on welcome ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apps logs --until and --file, backup target drill core ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* attach a custom domain to a Pages site with easy DNS ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* backup targets get a write and restore drill (API and CLI) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* branch previews list, CLI and retention for Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* brand logo CI picker, file header actions and static site pipeline files ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* bring the app preview back at the top of the overview ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* build a preview only for pull requests carrying a chosen label ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* build fallback is a runtime setting ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* build images on engines without embedded BuildKit ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* build trust in node responses and CLI for node tiers and environment builders ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builder command group for laptop build-only nodes ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builder detail, live status and test button in the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builder join tokens carry a build trust tier and enrol build-only personal builders ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builder trust tier selector on nodes and allowed builders card on environments ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builder trust tiers and per environment builder allow lists ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* builders command group and builder read model ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* choose the project when installing a template and one computed template count ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* ci deploy card for pages ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* ci deploy tokens and action for pages ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* collapse repeated identical inbox alerts into one row with a count ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* collapsible runtime setting categories with weakened counts ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* compact static site overview with one stat strip and single deploy line ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* control plane only option and build counts in the builders UI ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* crash diagnosis quotes the last log lines and links the resource advisor ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* create a Pages site from a git repository in one call ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* create and read Pages static sites over the API ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* deploy a static site from an archive URL ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* deploy URLs and promote in the Pages recent deploys ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* download a database's logs as a text file ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* explicit control plane choice for build placement ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* export form submissions as CSV, show spam reasons and preview the 404 page ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* fall back to public release pages when the release API is blocked, persist update check state, show list age and unpinned signature ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* get-started order puts first app and domain first, show Cmd K hint at medium width ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* get-started progress ring, domain step first, finished steps collapse ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* git card on the Pages deployments tab ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* git mode in the Pages new site dialog ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* give Pages its own sidebar row ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* import a Railway railway.json or railway.toml into reviewable app documents ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* inbox repeat count in dashboard and CLI, zero-fill metrics for sleeping apps ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* info hovers on the domains status row ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* label manual backups and skip a repeat branch deploy of the same commit ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* learn the newest release tag from a mirror listing for every channel when the release API and github.com are blocked ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* limit a notification channel to one project's apps ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* list a project's apps and databases from the API and CLI ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* live scaled frame in the overview preview for static sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* MCP tools for Levelrail Pages (pages read, pages_manage write) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* observability export presets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* observability export presets in the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* one automatic updates control with a plain check description, window preview and a check-now flag ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* one-call Pages git create, named deploy steps and trigger control ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* optional shared password for a static site, covering its deploy hosts ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages build command and output dir overrides are used by static deploys ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* Pages build log cap, retention and per-site dependency cache rules ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages ci token and github action polish ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages deploy build log endpoint and stream ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* Pages deploy hook row in site settings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages deploy log dialog and failed build tail ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages deploy notifications with per-site event filter ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages deploys and promote commands ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages domain checklist with failure hints in the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages domain status diagnosis checklist with failure reasons ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages hook CLI commands and docs ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages import converts hosting rules to _redirects and _headers ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages init and deploy from a URL in the CLI ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages logs command with follow ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* Pages overview checks and traffic, starter gallery, one domains card ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages overview dashboard, tab badges, domain stepper and routes rows ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* Pages password gate in the CLI and docs ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages proxy rules parser, validation and rules API ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages proxy rules served by the ingress to an app upstream ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages redirect tester mirrors server matching ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages routes CLI and docs for app proxy rules ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages routes editor v2 ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages routes rules editor and site settings form ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages settings and routes list/add/rm in the CLI ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* Pages settings before first publish and static build step names ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages site card grid with live thumbnails, hero card, steadier route test button, preview overflow fix ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages site checks and traffic endpoints ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages site form submissions card ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages site hero, live preview and quieter traffic card ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages site settings and routing rules write API ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages traffic card sparklines with 24h, 7d and 30d toggle ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages traffic time series with page, asset and error buckets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* password protection row and lock badge for Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* per-deploy preview URLs for Pages with promote ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* performance presets for Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pin a deployment so retention keeps it ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* privacy-friendly Pages analytics (top pages, referrer hosts, status codes) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* project export and import archive ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* quiet alerts for sleeping apps and a likely cause in deploy failed notices ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* redesign app resources, health and overview entry points ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* registry push by digest as an opt-in remote build result path ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* reliable automatic updates with visible status, check backoff, alert and signed fallback download ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* repeatable pages smoke script ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* reuse package manager caches across static site builds ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* routes editor v2 with kind chips, proxy rows, live tester and presets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* same-origin form endpoint and submissions inbox for Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* save reusable status page incident templates ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* scheduled cleanup removes unused data by default ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* secret deploy hook for git-connected Pages sites ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* seed Pages sites, forms, previews, drill and new alert rules in the demo ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* serve resized images on Pages sites when enabled ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* set the preview label gate and left-out services from the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* show automatic update status in settings with state, reason, checks and manual fallback ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* show the matched zone and suggest listed zones when setting the apps base domain ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* signed build records for remote builders ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* skip previews for draft pull requests and leave chosen services out of a preview ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* sort and pin projects in the projects list ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* split static site traffic into pages, assets, broken links and probes ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* split testing on static sites, image resize limits, link source pages ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* static site overview with thumbnail preview fallback, compact stat bar and recent deploys ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* streamline the Pages publish flow ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* structured DNS zone names and Route 53 permission preflight with minimal IAM policy ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* templates needs-domain filter, last updated date and LibreDB Studio template ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten registry transfer checks and add the registry token exchange seam ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* token sign-in route for local dev and test browsers ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* two column overview hero with the preview top right ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* typescript sdk generated from the api reference ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* webdav and sftp backup targets and restore drill ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* wildcard record for the apps base domain with preview, replace opt-in, CLI and dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* writable git source trigger mode with a manual option ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))


### Bug Fixes

* add missing locale strings for tonight's web features ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add pagesSites strings for de and fr ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add pagesSites strings for ja and es ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add pagesSites strings for pt-BR ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add zh-CN settings strings (batch 1 and 2) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add zh-CN settings strings (batch 3 and 4) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* add zh-CN settings strings (batch 5 and 6) ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* advertise dev app links with the real bound ingress port and a localhost name ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* align api and template form checks with current behavior ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* align checks with the current release tip ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* align environment builder routes with the environment grant gate ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* align git trigger mode types and locales with the manual mode so tsc -b passes ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* align tests with the acting janitor default ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apply builder provenance checks wherever an image is deployed ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apply image repository checks to every app creation path ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* apply the dashboard trusted proxy setting to the api and doctor ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* cache and single-flight the pages domain diagnosis, make www hint optional ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* cap pages token lifetime with a runtime setting ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* cap password length with a clear error ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* classify new pages and observability routes in guard lists ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* clearer S3 backup target test errors for permissions and region ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* clearing a pages setting override takes effect on the live site ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* correct observability preset endpoints ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* do not replay a stored provider key to a changed base URL ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* drop constant parameters flagged by unparam lint ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* fill missing pt-BR locale strings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* finish zh-CN locale strings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* forward protocol-switching requests through the docker guard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden archive URL deploy handling ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden pages deploy tokens ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden pages deploy tokens further ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden pages proxy responses and limits ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden project archive import and export ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden restore drills ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden webdav backup targets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* harden yaml parsing and pattern checks in the dashboard ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* install the demo write guard before the lazy chrome loads ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep cloning built apps working with image repository checks ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep crewjam/saml at v0.5.1, v0.6.3 fails the SAML sign-in tests ([#1636](https://github.com/glincker/levelrail/issues/1636)) ([b6c9a48](https://github.com/glincker/levelrail/commit/b6c9a482821e3fd0686d941f13db548e68ad3158))
* keep dev ingress ephemeral port stable across config reloads ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep pages proxy scopes and target restrictions current ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep registry consumers working when the registry uses token mode ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep static phase state apart from steps, batch phase reads and normalise static git inputs ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* keep theauth-go sqlite storage at v0.2.0 until its core release ships ([#1635](https://github.com/glincker/levelrail/issues/1635)) ([acae439](https://github.com/glincker/levelrail/commit/acae439045066486cbbb2e6ea18893c91619ff53))
* libredb-studio template binds all interfaces and probes with node or bun fallback ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* list Route 53 records past ones libdns cannot parse, and report DNS failures plainly ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* make project archive limits runtime settings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* mark the pages hook route as audited in-handler ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* match DNS zones more reliably and name the zones the provider lists ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* match Route 53 zones from the provider's zone list first ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* move remaining control plane secrets out of the app namespace ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* move the dynamic dns secrets out of the app namespace ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* normalize and validate app domains ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* normalize and validate user-facing identifiers ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages delete removes the backing app, and the smoke script exercises the real forms path and cleans up apps ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages deploy row link button typing and bolder empty state ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages import backs up existing rules and matches engine wildcards ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages password flag handling ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages password preview inheritance and settings validation order ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages password row confirm and rollback ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages smoke script builds the cli and passes the cli env ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages smoke script refreshes the live URL after each deploy ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pages smoke script reports a missing ability instead of miscounting submissions ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* pick the https listener deterministically for dev links and roll back to an explicit deploy in the smoke script ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* raise the icons chunk budget for the Pages icons ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* recompute node status when the heartbeat recovers after enrollment ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* register builder host commands and refresh overview locale keys ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* register builds runner and record in the command tree ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* remove retained deploy copies and stored push repos when an app is deleted ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* remove the app a failed one-call git static create made ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* renumber build records migration and refresh builds skill reference ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* renumber runner pin migration ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* report blocked automatic updates when no control plane backup is configured ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* report real static build steps for finished attempts ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* require access to the target app for pages proxy rules ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* resolve Route 53 zones from the listed zones for DNS automation ([#1631](https://github.com/glincker/levelrail/issues/1631)) ([d72328e](https://github.com/glincker/levelrail/commit/d72328e2aaca403dd8c8dd26280ecc20e2d17b76))
* restore cli command tree, help and skills checks ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* route a published static site at its automatic hostname ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* run Route 53 record automation through the provider API so an unparseable record cannot block writes ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* scope backup drill and project env routes to their owner ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* separate control plane key storage from app secrets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* serve static sites with clean URLs by default ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* share one trusted proxy list between api and ingress ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* show a root-required state for observability exports ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* show a static site's live address instead of container ports ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* stack the drop zone in the New site dialog ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* stop horizontal scroll in the Pages list and DNS records ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* stop retained deploy copies from coming back after the app is deleted ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* support token auth registry pulls for deploys ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tie pages deploy hooks to the app and git source lifecycle ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten access rules for observability exports and webdav targets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten builder enrolment ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten builder placement matching ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten dev sign-in checks ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten image repository ownership checks ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten oauth account linking ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten pages form proxy matching and submission handling ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten pages proxy rule access checks ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten registry transfer ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* tighten server limits and cached route headers ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* translate common appsList TLS and onboarding tunnel keys in all locales ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* translate inbox repeatsTitle in all locales ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* translate previews scope strings in all locales ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* translate templates facts and projects page keys in all locales ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* treat static sites as static in deploy pages and refuse restart and stop ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* type the Pages git test fixtures ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* use the shared trusted proxy list in ingress abuse, geo and redirect policies ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* use token auth for control plane app image pulls ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* validate and escape static rule targets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* validate archive header parameters and reserve scheduled drill capacity ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* validate domains on static site and go-live paths ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* webdav backup tunables as runtime settings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* **web:** show readable API errors on firewall and build settings ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* **web:** show readable API errors on the databases pages ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* **web:** show readable API errors on the domains pages ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* **web:** show readable API errors on the new app forms ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))


### Performance

* bring bundle report back within budgets ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* lazy-load api-reference data and restore bundle budget to 194000 ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* lazy-load demo chrome and device login dialog, split page tab constants out of first load ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))
* trim mcp tool descriptions ([575ff30](https://github.com/glincker/levelrail/commit/575ff30e807f2866ab9f9889937933a925c742e3))

## [1.5.6](https://github.com/glincker/levelrail/compare/v1.5.5...v1.5.6) (2026-11-18)


### Bug Fixes

* render the demo GTM loader in the HTML head and run the demo on v1.5.5 ([#1616](https://github.com/glincker/levelrail/issues/1616)) ([a77fe0e](https://github.com/glincker/levelrail/commit/a77fe0eaea330438f78b9eb2987512c9553b4003))

## [1.5.5](https://github.com/glincker/levelrail/compare/v1.5.4...v1.5.5) (2026-11-18)


### Features

* classify traffic requests so top pages exclude API and asset calls ([#1612](https://github.com/glincker/levelrail/issues/1612)) ([f239537](https://github.com/glincker/levelrail/commit/f239537c8b8361ed2a3dba9b9b427ce45a0bef9c))


### Bug Fixes

* autofill attributes and IME-safe Enter on sign-in and sign-up forms ([#1615](https://github.com/glincker/levelrail/issues/1615)) ([b0b531d](https://github.com/glincker/levelrail/commit/b0b531d1a77f134dbf8d082373f87e5a981b84d2))
* start demo analytics on the login page, not only after Explore the demo ([#1611](https://github.com/glincker/levelrail/issues/1611)) ([f6adcba](https://github.com/glincker/levelrail/commit/f6adcbaad7d27f8e459c8eaa5f2db8e2ca2d84fd))
* trust the embedded ingress hop by an in-process marker, not by peer address ([#1609](https://github.com/glincker/levelrail/issues/1609)) ([66f3e73](https://github.com/glincker/levelrail/commit/66f3e73bfbd0c6aba05f153916f87431596382a3))

## [1.5.4](https://github.com/glincker/levelrail/compare/v1.5.3...v1.5.4) (2026-11-18)


### Bug Fixes

* send the widened demo CSP on the dashboard HTML and static files ([#1607](https://github.com/glincker/levelrail/issues/1607)) ([72a1019](https://github.com/glincker/levelrail/commit/72a1019ca32c45547c1558ec1a463b4af5992489))


### Documentation

* sanitized v1.5.3 evidence run on a 1 vCPU ARM VM ([#1606](https://github.com/glincker/levelrail/issues/1606)) ([499e3f5](https://github.com/glincker/levelrail/commit/499e3f5d0d1257e9958fa31cb8f4d04562a1c252))
* v1.x positioning, honest comparison table and stale-wording cleanup ([#1605](https://github.com/glincker/levelrail/issues/1605)) ([812c00f](https://github.com/glincker/levelrail/commit/812c00f14cc5cc104f4403aacac2a1e7abb94438))

## [1.5.3](https://github.com/glincker/levelrail/compare/v1.5.2...v1.5.3) (2026-11-18)


### Bug Fixes

* let link preview bots read the live demo page ([#1602](https://github.com/glincker/levelrail/issues/1602)) ([fe992bb](https://github.com/glincker/levelrail/commit/fe992bb4f7f006160b6e7868ebb66f7d28afa69f))


### Documentation

* retranslate the README and fix the translation sync script ([#1601](https://github.com/glincker/levelrail/issues/1601)) ([9945c59](https://github.com/glincker/levelrail/commit/9945c5983da3c0bd102948ece5a009d1c838f80d))
* shorten the README to the essentials ([#1600](https://github.com/glincker/levelrail/issues/1600)) ([9e2e9e0](https://github.com/glincker/levelrail/commit/9e2e9e0922676ada79d408aba459b1f0d48b3a88))
* spell GLINR Studios consistently ([9bdd052](https://github.com/glincker/levelrail/commit/9bdd0523ef3131253c809624d14fb1b38e584ee3))
* spell GLINR Studios consistently ([61ea157](https://github.com/glincker/levelrail/commit/61ea15720657846a0b197cbae7680248cb0db1b9))

## [1.5.2](https://github.com/glincker/levelrail/compare/v1.5.1...v1.5.2) (2026-11-18)


### Features

* container image build for the hosted demo ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* container image build for the hosted demo ([b65473f](https://github.com/glincker/levelrail/commit/b65473f49349cac66b82fde1725adffad301bcf2))
* demo share tags, install and star calls, tour and page fixes, release check fixes and patch-only versioning ([#1592](https://github.com/glincker/levelrail/issues/1592)) ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* demo top bar star and install calls, single read-only notice, guided tour ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* demo top bar star and install calls, single read-only notice, guided tour ([821a370](https://github.com/glincker/levelrail/commit/821a370acf73c013a2625106f3d575d80aa569f7))
* share tags and a light default for the hosted demo ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))


### Bug Fixes

* add the missing locale keys and raise the ui-kit chunk budget ([9159f36](https://github.com/glincker/levelrail/commit/9159f3696b19f7717b3ae86536868379d7215526))
* demo install state for unconfigured subsystems, install event listener, no upgrade toast ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* demo install state for unconfigured subsystems, install event listener, no upgrade toast ([8c1a348](https://github.com/glincker/levelrail/commit/8c1a34813ba408fa1b8be9c0657856e2749b6b67))
* demo pages stop retrying refused calls, show an install prompt, and see seeded projects ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* demo pages stop retrying refused calls, show an install prompt, and see seeded projects ([199e066](https://github.com/glincker/levelrail/commit/199e066b9954d7a1f05b33445a2bb4a730b7e45a))
* type the demo retry guard in self-upgrade queries ([c41f512](https://github.com/glincker/levelrail/commit/c41f5129eb7fbb8270f7c24b20927d39d71bfee9))
* wait out npm lag in release checks, scan once for vulnerabilities and bump patch only ([90735f3](https://github.com/glincker/levelrail/commit/90735f3bff75e0e2390f1fb4df19bda044c0b724))
* wait out npm lag in release checks, scan once for vulnerabilities and bump patch only ([21b7a8d](https://github.com/glincker/levelrail/commit/21b7a8dd585bc4e700135ef9253c5f0158cb8790))


### Documentation

* new share card for the README, npm pages and the demo ([2afe023](https://github.com/glincker/levelrail/commit/2afe0232c89b2b815a23f4794272c006271407a2))

## [1.5.1](https://github.com/glincker/levelrail/compare/v1.5.0...v1.5.1) (2026-11-18)


### Bug Fixes

* repair the demo test and type errors that failed the release build ([3715a94](https://github.com/glincker/levelrail/commit/3715a94c934dcdca1227cf96cfabee4859f078de))
* repair the demo test and type errors that failed the release build ([006b629](https://github.com/glincker/levelrail/commit/006b6296e0b1d72ce93d58dbe80de8dbb7fddb4d))

## [1.5.0](https://github.com/glincker/levelrail/compare/v1.4.1...v1.5.0) (2026-11-17)


### Features

* databases connection-string command ([45bf682](https://github.com/glincker/levelrail/commit/45bf682fd3455f8609e0ee9a440503f03aec9276))
* device groups and label-based fleet rollout ([f15eb1f](https://github.com/glincker/levelrail/commit/f15eb1f422d5ed1413bf347a1e11903fad169bb8))
* list and import existing AWS instances as nodes ([50eee46](https://github.com/glincker/levelrail/commit/50eee46f677d754e1a51b2d656f318d0fb54a326))
* nginx proxy routes and test commands ([b0d0a0a](https://github.com/glincker/levelrail/commit/b0d0a0a8b1f6340b1b8533fba2f20bff980263c7))
* opt-in container bind for the read-only demo ([bc1a186](https://github.com/glincker/levelrail/commit/bc1a1863deff4fc2aafe846917b8b858c56b8505))
* opt-in Google Tag Manager for the hosted demo ([04858e7](https://github.com/glincker/levelrail/commit/04858e797e56df88a4ca4ca464064fab13c2ba8f))
* opt-in privacy-first analytics for the hosted demo ([8d04a3c](https://github.com/glincker/levelrail/commit/8d04a3c69fca086e1613e739bb1b0e23a7dbb327))
* query a chosen AWS region when listing and importing instances ([15c6c04](https://github.com/glincker/levelrail/commit/15c6c0492256ac9097bcff384bcb0cb85526696d))
* redesign Settings Updates with automatic patch updates in a night window ([9e2054a](https://github.com/glincker/levelrail/commit/9e2054a0c550c9b6da224382cfef0cc4aac76128))
* seed the v1.4 fleet, devices and rollout into the demo ([dccd862](https://github.com/glincker/levelrail/commit/dccd8620b5fe3d1605b1dac00f0eacf270feea84))
* v1.4.2 database connection strings, AWS import, device groups and fleet rollout ([d0e0e18](https://github.com/glincker/levelrail/commit/d0e0e18d50e5d522d2e934c136ff9d754e658ff3))
* v1.4.3 demo container mode, v1.4 demo fleet and opt-in demo analytics ([ad99ee3](https://github.com/glincker/levelrail/commit/ad99ee3b49c79a2297979716af26fe4915497b6c))


### Bug Fixes

* add nodes providers servers to the command tree ([613d2d6](https://github.com/glincker/levelrail/commit/613d2d6340bff954de3a990bd84c997d47b9b1b6))
* give the release push check web build the same heap as CI ([2ae629a](https://github.com/glincker/levelrail/commit/2ae629a7febd2646f46e1a83c464b53b05281989))
* harden the demo container opt-in after review ([9dc5934](https://github.com/glincker/levelrail/commit/9dc59343d25951b7f94ec775354f4108c193e076))

## [1.4.1](https://github.com/glincker/levelrail/compare/v1.4.0...v1.4.1) (2026-11-17)


### Bug Fixes

* raise fan-in budgets for compose, dockerguard and the template registry ([fbd893f](https://github.com/glincker/levelrail/commit/fbd893ff34d60705675224459d98bb321bfae698))
* raise fan-in budgets for compose, dockerguard and the template registry ([e8aa1f1](https://github.com/glincker/levelrail/commit/e8aa1f1063202fc03042efad30b2620401652bb7))


### Documentation

* refresh the social and OG images with the current positioning ([#1582](https://github.com/glincker/levelrail/issues/1582)) ([3062f28](https://github.com/glincker/levelrail/commit/3062f2840a324de41f23f222547fc9a1b8797ee1))

## [1.4.0](https://github.com/glincker/levelrail/compare/v1.3.2...v1.4.0) (2026-11-17)


### Features

* accept the global --insecure-http flag on every CLI command ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* add a Vultr node provider ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* add an Oracle Cloud node provider with a spend and allowance guard, off by default behind provision.oracle.enabled, allowance limits default to 0 ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* add DigitalOcean permission checks, droplet discovery and spend reporting ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* add dns who-answers and GET /api/v1/dns/authority to show who answers for a domain and the failover risks, with the dns.authority_warn_ttl_seconds setting ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* build deb and rpm packages and run package manager workflows including Scoop and winget manifests after each release ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* clusters CLI with connect, rbac, deploy, deployments, status, logs, remove and pull secret commands, and a namespaced RBAC role you can extend with --cluster-read ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* connect Kubernetes clusters with encrypted credentials, list their nodes and namespaces, from the API, CLI and dashboard ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* dashboard clusters page with connect, test, nodes, namespaces, deploy form, logs drawer and pull secrets ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* deploy apps to connected clusters with server side apply and read their status ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* deploy to a connected cluster from a private registry with a pull secret ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* destroy a cloud provisioned server from the API, CLI and node page ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* guided Oracle API key setup with an in browser keypair, a Flex size picker and guard messages ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* image build resource limits as live settings build.memory_percent (60), build.cpu_percent (75) and build.buildkitd_pids_limit (4096) ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* Integrations hub in the main menu with cloud, cluster, git, DNS, tunnel and notification groups ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* provider capabilities panel with scope missing errors and background rechecks, in the API, CLI and dashboard ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* provider landing pages with connection, servers, managed and discovered machines and spend summary ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* provision server cap, monthly price cap and enroll timeout as runtime settings, checked before any create ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* publish the MCP server to npm and the official MCP Registry on release ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* refuse cluster admin Kubernetes credentials by default, with an explicit override setting and a warning in the connect form ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* state aware dashboard pages with calm empty states and hidden empty panels across Deployments, Alerts, Functions, app tabs, status page, tokens, registry and notification settings ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* tail logs and remove apps on connected clusters ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* v1.4.0 Kubernetes clusters, cloud providers and the Integrations hub ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))


### Bug Fixes

* bind CI OIDC stack trust to repository IDs (migrations 3266 and 3267) and stop returning app managed webhook secrets ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* enforce the Docker guard on fresh installs and harden the systemd unit ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* harden cloud provisioning cleanup and limit checks ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* publish the Terraform provider mirror with a license, its own version and working releases ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* refuse sizes not offered in the region and tag DigitalOcean droplets ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* the CLI refuses to send credentials over plain http and SAML responses must carry a NameID ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))


### Documentation

* add pages for connecting Kubernetes clusters, alerts, frequently asked questions, accessibility, versioning and Oracle Cloud setup, and a table of every place to get Levelrail ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))
* troubleshooting steps no longer suggest loosening Docker socket permissions ([a4068f0](https://github.com/glincker/levelrail/commit/a4068f084d437dd4b283d16f86aa89af4ee29c89))

## [1.3.2](https://github.com/glincker/levelrail/compare/v1.3.1...v1.3.2) (2026-11-16)


### Features

* copyable Deployed with Levelrail badge on the deploy status card ([14c474c](https://github.com/glincker/levelrail/commit/14c474cf54499798076af5fffdb192105571585d))
* Levelrail v1.3.2 ([14c474c](https://github.com/glincker/levelrail/commit/14c474cf54499798076af5fffdb192105571585d))

## [1.3.1](https://github.com/glincker/levelrail/compare/v1.3.0...v1.3.1) (2026-11-16)


### Features

* **auth:** optional hold for sign-ins with no other live session ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* **auth:** policy toggle, CLI flag and docs for holding sign-ins without another session ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* bind and unbind connections from the Delivery strip and integration cards with inherited org defaults ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* blurred sticky top bar that separates from scrolled content ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* build queue controls in the dashboard ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* build queue pause, drain, resume and kill-all controls ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* build runner choice by capacity, pressure, architecture and labels, runners API and CLI ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* build runners panel, run header runner badge and per-app runner preference ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* build stage graph, stacked run sections, run actions and live feedback on the deploy run view ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* cli reuses saved logins, adds whoami, repo profile pointer and trusted device id ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* connection binding writes with scope checks ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* connection sidecar and bindings tables for the integrations hub ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* connections bind, unbind and bindings in the CLI with org default and scope tests ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* detect firewalld, ufw, shadowed and missing nft table for the mesh DNS accept ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* Docker Hub connection with token status and pull limits ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* egress dry run report from the mesh DNS query log ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* forward public DNS names from the mesh resolver and keep a fail open fallback ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* git credential health with OAuth auto-renew, expiry alerts and GitLab token rotation ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* Gitea and Forgejo OAuth app creation, idempotent webhooks, owner listing and real access view ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* guided connect panel for GitLab, Gitea, Forgejo and Bitbucket with redirect copy, scopes, app page link, inline checks and token fallback ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* hold image pulls under host pressure and label protection states in the dashboard ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* integrations hub page with connection cards, catalogue and create entry ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* integrations hub read model with connections and app bindings API ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* keep the builder cache within a size budget after each build ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* language menu with flags and native names ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* Levelrail v1.3.1 ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* levelrail-cli connections list, show and catalog for the integrations hub ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* name the builder in the preview note and document the merge request note ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* per-app Delivery tab with pipeline and integrations timeline ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* PKCE S256 on the GitLab, Gitea and Forgejo OAuth connect flows ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* provider access cards, access and scope panel and connect drawer for git providers ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* raise an attention row while the token grace sweep keeps failing ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* record build stages as trace steps with per-stage log tail, API and CLI ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* record deploys refused by the node capacity guard so they show in history, overview and attention ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* render ANSI colours in log viewer on an always dark terminal surface ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* report deploys to GitLab Deployments and Environments ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* rotate git tokens and show auto-renew status in the dashboard ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* run page opens with the section nav and puts diagnosis in Summary ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* shared code and log colour palette tokens, token driven scrollbars ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* shared object card anatomy for integrations, git methods and token pages ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* show forge commit statuses and connection bindings on the app timeline ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* show what a git connection can do with a per-capability access view ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* store commit statuses posted to git forges per app and commit ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* token expiry badges and rotate with a one-time secret in the dashboard ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* token expiry reminders and rotation with a grace period ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))


### Bug Fixes

* correct brand and kind icons across integration, registry and notification lists ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* delivery failing post flag follows the error part, not the status ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* **deps:** update Go modules to clear known vulnerabilities ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* **deps:** update remaining Go dependencies ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* **deps:** update web dependencies to clear known vulnerabilities ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* harden token rotation (one pending rotation per token, recheck after mint, current abilities and lifetime limits) ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* keep build cache keys stable when build limits are set ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* keep retained deploy copies out of an app's member set so scoped CI tokens still reach it ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* map the dns name IaC error codes to messages in the dashboard ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* name a container that exits right away and hide the build log link for deploys with no build ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* never send null for Go nil slices and maps in API responses, guard list endpoints against it ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* never send saved credentials to an address that came only from the repo pointer ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* register GitLab tag push events and keep the source connected when webhook registration fails ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* revoke the token a forced login replaces, name the next step on 401, show expiry in days ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* run the DNS response guard per caller and keep the shared cache unfiltered ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* scope deployments summary like the list, count failed apps as needing attention, and title a first deploy correctly ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* send credentials only to addresses the user saved or typed ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* tie connection bindings and scope to the app and org they belong to ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))
* type-safe git guide hints, quiet missing app header and show the Ctrl+Enter hint ([ab81174](https://github.com/glincker/levelrail/commit/ab811741b8edb4ec7c55e7ee375e2bdcb290128d))

## [1.3.0](https://github.com/glincker/levelrail/compare/v1.2.0...v1.3.0) (2026-11-15)


### Features

* detect an unclean control plane restart and show host protection state (beta) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* extra internal DNS names per app (beta, spec, API, resolver) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* hold new builds under host pressure and derive build slots from CPU and RAM (beta) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* host pressure guard with doctor rows, attention item and event (beta) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* IaC App dns names with plan, apply, export and codes ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* Levelrail v1.3.0 ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* mesh DNS on bridge gateways with firewall rule and doctor check (beta) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* out-of-memory protection drop-in for the control plane unit (beta) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* per-app mesh DNS query visibility (beta, off by default) ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* terraform levelrail_app internal_dns_names ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))


### Bug Fixes

* protection tunables are runtime settings, doctor row has tests ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* self-upgrade writes the host protection drop-in ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))
* settle deploys a restart left running and cancel orphaned builds ([91e351f](https://github.com/glincker/levelrail/commit/91e351f2387290554fd9057f5b61b3ee3694b65c))

## [1.2.0](https://github.com/glincker/levelrail/compare/v1.1.2...v1.2.0) (2026-11-15)


### Features

* apply and stack apply --wait report app failures after apply ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* declare cron jobs in files and reject invalid alert rules with stable codes ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* drift view with live compare in the IaC Studio ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* http jobs and a cron jobs data source in the Terraform provider ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* http-mode jobs in the CronJob kind ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* IaC stack Action caps the plan comment and exposes the exit code ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* import a deploy.yml or a Portainer stack into IaC documents ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* Levelrail v1.2.0 ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* levelrail_cron_job Terraform resource for scheduled jobs ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* levelrail_projects data source in the Terraform provider ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* manage app registry credential references in IaC ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* per-resource status and live diff in the IaC Studio plan ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* revision timeline for stacks in the IaC Studio ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* secret leak guard minimum length is a runtime setting ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* show message and fix for every frozen IaC plan code ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* skill reference for the projects command ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* stack plan and apply take --allow-mass-prune ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* Studio CronJob and AlertRule coverage, readable plan issue codes ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* top-level projects command and stack create project hint ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))


### Bug Fixes

* apps create keeps build.registryCredential and rejects unknown names ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* compose teardown refuses when any member service is protected ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* document the cron and alert rule codes in the generated error reference ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* drop the thread bound parent death signal from the sync clone ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* harden the sync clone path ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* harden the sync clone path further ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* iac plan refuses binding an App into a protected environment ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* import emits a portless app as commented guidance instead of failing ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* import no longer invents port 80 for services without ports ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* list the deploy.yml and portainer importers in the command tree and report unknown flags ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* list the sync sparse clone in the process spawn allowlist ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* map registry_credential_not_found plan code ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* oci connect cleanup names only created objects, full OCI errors, user email ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* remove containers a deploy pass created after its app was deleted ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* run the sync git child with a minimal environment ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* stack create with a missing project says to use stack apply ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* stack destroy labels, protected refusal status and sparse success log ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* stack destroy removes compose app members instead of reporting them destroyed ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* stack sync keeps the dropped-documents message in status ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* sync clones only the sync path, shallow and blobless ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* sync names the project filter when it drops every document ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))
* type IaC plan code and template i18n keys ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))


### Performance

* plan indexes domains per app instead of rescanning every resource ([dcc790c](https://github.com/glincker/levelrail/commit/dcc790c76c89d855f73b13f9109e1b14262041d3))

## [1.1.2](https://github.com/glincker/levelrail/compare/v1.1.1...v1.1.2) (2026-11-14)


### Bug Fixes

* keep report details, cap the error report and fall back safely for unknown providers ([#1515](https://github.com/glincker/levelrail/issues/1515)) ([7b4f5fd](https://github.com/glincker/levelrail/commit/7b4f5fd38c7b619b13bc5b4c39b23b3a4985224c))

## [1.1.1](https://github.com/glincker/levelrail/compare/v1.1.0...v1.1.1) (2026-11-14)


### Bug Fixes

* handle forgejo and bitbucket server repositories in the new app wizard ([#1512](https://github.com/glincker/levelrail/issues/1512)) ([e0699b9](https://github.com/glincker/levelrail/commit/e0699b942d782486f7ea0884d37a18eb6382e71f)), closes [#1500](https://github.com/glincker/levelrail/issues/1500)

## [1.1.0](https://github.com/glincker/levelrail/compare/v1.0.3...v1.1.0) (2026-11-14)


### Features

* Levelrail v1.1.0 ([#1507](https://github.com/glincker/levelrail/issues/1507)) ([38d1596](https://github.com/glincker/levelrail/commit/38d1596e7b225d92240e8b387540757298ef24d1))

## [1.0.3](https://github.com/glincker/levelrail/compare/v1.0.2...v1.0.3) (2026-11-13)


### Features

* Levelrail v1.0.3 ([#1491](https://github.com/glincker/levelrail/issues/1491)) ([9e97909](https://github.com/glincker/levelrail/commit/9e9790937f7131170d71d178d9463747f62b7f6d))


### Bug Fixes

* **web:** raise the cli-reference bundle budget for the new CLI flags ([#1502](https://github.com/glincker/levelrail/issues/1502)) ([891fd6a](https://github.com/glincker/levelrail/commit/891fd6a7fc2bc08f41d08c2ec0e83969879413e1))

## [1.0.2](https://github.com/glincker/levelrail/compare/v1.0.1...v1.0.2) (2026-11-13)


### Features

* Levelrail v1.0.2 ([f666db1](https://github.com/glincker/levelrail/commit/f666db1f934f4055a6e325660797cec44d63dd2d))

## [1.0.1](https://github.com/glincker/levelrail/compare/v0.9.6...v1.0.1) (2026-11-12)


### Features

* 12 more proven multi-service templates (database tools, apps with sidecars) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 12 more proven templates (envoy, telegraf, coredns, fluent-bit, dex, libsql, blocky, ejabberd, promptfoo, zot, livebook, karma) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 2 more proven templates (syncthing-discovery, syncthing-relay) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 4 more proven templates (oauth2-proxy, jupyterhub, agentgateway, lightrag) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 6 more proven templates (upsnap, vector, tika, webdav, picoshare, ttyd) and the timberio publisher ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 8 more proven templates (mimir, netbootxyz, fenrus, bifrost, falkordb, crowdsec, wyoming-piper, wyoming-openwakeword) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* 9 more proven templates (kellnr, sonic, krakend, sqlpad, traggo, smtp4dev, inbucket, matterbridge, ocis) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* apply approved template capability grants to containers ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* file input textarea and capability row in the template install form ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* file-input templates ddns-updater, unpoller, anubis, livekit, notifiarr, tempo ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* flag templates without a real-engine pass as preview, with a ledger-driven generator ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* guard, cache and renew vault connections ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* Levelrail v1.0.1 stable launch ([#1486](https://github.com/glincker/levelrail/issues/1486)) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* more proven templates, root layout tidy and ADR cleanup ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* named secret connections with vault, doppler, infisical and 1password adapters ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* prefix and environment allow lists for secret connections and a vault-required policy ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* preview cloud connections with a provider interface, store and API ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* proven templates, capabilities, verified publishers and flexible healthchecks ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* secret reference parser and provider interface ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* secret references in app specs, the reconciler and IaC ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* template capability tiers with declared grants and audit ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* template file inputs and generated secret files, haproxy proof ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))


### Bug Fixes

* allow private vault addresses by default for admin-set connections ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* bind the vault template internally and add an openbao template ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* check error returns in test shutdown waits (errcheck) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* check reconcile test errors and raise catalog chunk budgets for the larger template catalog ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* check the engine run result in reconcile tests (errcheck) ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* flowise templates boot past session init with generated auth secrets ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* gate deploy-written secret refs, bind allowed_envs to environment ids, refuse Doppler delegation, create connection row before credential ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* give the CI web build the same node heap as the release build ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* key the app resource usage read cache per router ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* pending changes, failure visibility and probe depth for secret references ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* prove media and storage templates ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* qbittorrent template healthy on first start ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))
* tolerate gRPC Canceled in live tests, regen changelog docs, raise MCP token budgets ([03cfba6](https://github.com/glincker/levelrail/commit/03cfba6652cc03ae4859ce17b97826208c190766))

## [0.9.6](https://github.com/glincker/levelrail/compare/v0.9.5...v0.9.6) (2026-11-10)


### Features

* Levelrail v0.9.6, build options, runtime, importers, new dashboard UI ([#1478](https://github.com/glincker/levelrail/issues/1478)) ([b5f9d08](https://github.com/glincker/levelrail/commit/b5f9d08b93b5c05c9d3d9a3186ffec737ceeb1d9))


### Documentation

* refresh README product tour gif with the new dashboard ([#1483](https://github.com/glincker/levelrail/issues/1483)) ([607342e](https://github.com/glincker/levelrail/commit/607342e317097cdf3e47453fc0c1d8babd34cb0a))

## [0.9.5](https://github.com/glincker/levelrail/compare/v0.9.3...v0.9.5) (2026-11-08)


### Features

* add apps backups services, schedule, runs and run to the CLI ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **agent:** show live health, restarts, networks and mounts for agent nodes ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **alerts:** explain why a deploy failed from its timeline ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **api:** app disk usage and periodic sqlite optimize ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **api:** club of git poll, net client, digest, mail cert and store lanes ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **api:** service runtime options, auth gate timeout, safer previews Change a service's container options from the API and CLI. Set the auth gate check timeout live; lone CHECKS file gives a readiness probe. KeyDB probes use keydb-cli; previews wait for a fresh database before migrate. Authz deny rows cover import, restore, abuse, preview policy and settings. ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* apps run, per-service scale and restart, logs follow on a terminal ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* apps validate-spec and listening-ports CLI verbs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **apps:** per-replica container details endpoint and CLI ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* build log names the builder that ran and why ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* build Procfile apps from their Dockerfile and override CMD per process ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cdn:** set up Cloudflare for an app in one command and see its edge status ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **ci:** generated proof tables and screenshots for PRs and tickets ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* cleanup alert, footprint knobs, up definition file, procfile port ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* cli databases engine-stats, query-history and saved-queries ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* cli update knows npm and brew installs and prints the right upgrade command ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** a rejected deploy removes the empty app it created ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** apps scale swap and cpuset flags, templates list category filter ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** database import, abuse limit settings, git credential helper ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** disk history, Infisical identity, preview gates, env restart ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** stack drift command, vm destroy and a clear missing-limactl hint ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** static deploys roll back a created app, up dry-run checks repo reachability, builds show the last build time ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **compose:** document and name per-service env scoping for compose apps ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **compose:** read env_file and merge same-file extends in compose deploys ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* connect a Git source to apps deployed from the CLI, plus a UI consistency sweep ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* create and place Coolify import environments in the API applier ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* database backups card for compose apps ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* database TLS for Valkey through the Redis TLS path ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* databases export and clone CLI commands ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **databases:** back up now with a target picker in the data card ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **databases:** download, clone and import from the dashboard ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* disable domain detail controls for read-only users ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* disable the database network page for read-only users ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* doctor checks registry reachability and points to mirror setup ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* domain traffic limits control on the domain page ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* dump command and detection for database services in compose apps ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* env set value sources KEY=[@file](https://github.com/file) and KEY=@- with bounded reads and value tests ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* git remote add and rotate --apply configure the push remote in a local repo ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **git:** connect Azure DevOps repositories with a token and deploy on push ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **iac:** Terraform provider manages app secrets and alert rules ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* import Coolify environments as Levelrail environments ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **import:** richer app import from docker, CHECKS and health checks ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* installer mirror variables for release base, docker mirror and registry mirror ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* Levelrail v0.9.5, backups, secret providers, git sources ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* map Procfile release to a pre-deploy hook on any deploy target ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **metrics:** token-gated Prometheus scrape with a live on/off setting and a CLI scrape config ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* next-advisor CLI, Coolify network report, live runtime option limits ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **nodes:** add a second server with one agent installer script ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **nodes:** adopt patch units after restart, refuse extra dependencies ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **nodes:** preview and safely apply OS security updates on the host ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **parity:** club go lanes b7 and b8 API, CLI and settings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **parity:** club of catalog, alerting, cost caps, service controls ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **parity:** ship reconcile stats, preview policy and web batch ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* per-domain request body cap and upstream read and write timeouts ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* per-service replica stepper and restart on the Services tab ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **preview:** CLI flags for migrate and prebuilt image, refuse unverifiable database migrations ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **preview:** open a PR preview from the CLI and tune preview lifetime live ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **preview:** run a migrate command and deploy prebuilt images per pull request ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **projects:** clone a project or environment as config only ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* publish levelrail and @levelrail/cli forwarding packages with each release ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* registry.mirror_prefix runtime setting for agent and buildkit images ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **release:** club go and web lanes, backups, secrets, oom alert ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* restore compose database backups with a safety dump and typed confirm ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* restore control for compose database backups in the dashboard ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* richer npm package metadata, README and public OpenSSF Scorecard results ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **rollout:** see gate, traffic flip and hold countdown of a release in one view ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* Ruby/PHP build tests, 1Password secrets, KeyDB TLS, preview migrate ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* run a one-off command in a fresh container from the Exec tab ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* runtime options allowlist for services (tmpfs, ulimits, init, stop timeout, hosts, dns, sysctls, cap_drop, pids limit) ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* schedule dumps of database services in compose apps ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **scheduling:** node scheduling guide for taints, affinity and score mode ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* secret providers section in vault settings (Doppler, Infisical) ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **secrets:** read app secrets live from Doppler and Infisical ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **secrets:** separate client ID and secret inputs for Infisical ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **secrets:** show Infisical client ID on edit, require a 1Password vault ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* service selector on the app Logs tab for multi-service apps ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **settings:** make clone, preview migrate, purge history, explain and channel tunables live runtime settings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **spec:** per-service user and working_dir from app.yaml and compose ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* SSH deploy key for private git repos ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* SSH deploy key section on the git source card ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **stress:** repeatable local stress harness with fake node fleet and budgets ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* switch the Cloudflare tunnel feature live from Settings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **templates:** add MongoDB, Cassandra, Kafka, EMQX, Solr, Nginx, Gokapi and OTel LGTM templates ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **templates:** re-add Cassandra, MongoDB and Solr on clean tags, bump otel-lgtm past a known-exploited CVE ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* translate a Procfile into services at deploy when no app spec exists ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* translate app.json healthchecks, cron, dokku scripts and formation with findings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* ui.outbound_utm runtime setting ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **updates:** automatic updates on by default with notice and CLI ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** accent primary, tinted and loading buttons ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** choose Glass-forward or Restrained look in Appearance ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** clearer active rows, tabs and selected table rows with a sticky header Accent rail on nav and selected rows, accent tab underline, 36px nav and header rows. ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** clone projects, preview migrate settings, Azure DevOps repo picker ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** compact upgrade history with latest 10 and quick acknowledge ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** consistent states and controls, plain background option, steadier backdrop ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** container details tab on the app page ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** customize the sidebar with pins, reorder, hide and recent ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** dense monochrome sidebar rhythm scaled by density, single-item groups render as rows ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** denser monochrome sidebar with a modern 52px icon rail ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** deploy history selection and actions visible without hover ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** edge pipeline card, CDN setup, auto-update card, Azure DevOps and Prometheus scrape ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** edit service runtime options and add 1Password provider ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** even 36px sidebar rows with a 4px gap, pinned header and footer, one version line ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** faster first load by deferring route transition and brand glow styles ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** five-group sidebar IA, folded pages as tabs, brand marks on the Git provider rail ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** glass overlays with spring enter and faster exit ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** glass sidebar, 40px switch, segmented control, object cards and denser tables ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** glass-forward alerts, error states and grouped lists across existing pages ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** glass-forward look with backdrop wash, capsule buttons and calmer field focus ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** live appearance preview and visual theme cards ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** log row copy action visible at rest with a 40px touch target ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** OLED black theme in the theme menu and appearance settings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** OLED mode and glass-forward design tokens for surfaces, status and motion ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** previews badge per gate flag, Connect server on 1Password rows ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** projects and backups show empty and error states with actions ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** responsive DNS, redirect and insights tables, sentence-case mesh labels Tables scroll inside their own box at 390, docs tables too. ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** rollout state, failed-deploy explanation and preview lifetime in the dashboard ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** self-hosted Geist fonts and density tokens for controls, rows and dialogs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** sentence-case labels, sturdier login on mobile, larger template chips - S2: tracked uppercase labels removed, ui-tells baseline lowered - S5: login 40px targets at phone width, footer landmark, TheAuth label starts with visible text - template category chips reach 40px on coarse pointers ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** server patching on the node page ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** settings search shows loading and retryable error states ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** shared UI primitives for cards, alerts, empty states, paging and progress ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** show basic auth gate state on the previews list ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** show partial node drains, placement warnings and registry-only preview image tags ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** status shapes, capsule badges and v2 spacing tokens ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** status tones use the new status tokens ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** toolbars wrap, palette results panel is readable, mobile tap targets and scrolling chip rows ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** translated create wizard and import front door with 40px touch chips ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** translated load balancer and mesh states, mesh peers in a real table ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** v2 checkbox and radio controls with a contrast guard on current tokens - contrast guard resolves var() aliases and alpha for light, dark and OLED - adds 3:1 control border pairs, thresholds unchanged - checkbox 16px with indeterminate, new radio group 18px, accent fill, offset focus ring ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))


### Bug Fixes

* **api:** hide ungranted environments, fix stale migration docs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **api:** one-off runs and scheduled jobs follow console exec access rules ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* apply runtime review findings (read_only bridge, stop timeout, per-option validation, pids clamp, migration 3215) ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* apply the registry mirror prefix to cloud provisioning, join commands and the buildkit image ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* apps run runs once by default, scale pairs roll back, replica cap, bounded job output ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **backup:** compose database backups run, reach remote nodes and restore cleanly ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **bench:** validate report output paths ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* CI lint, published schema and first-load budget (pin i18n packages) ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* clamp stored domain limits to current ceilings, merge CLI limit flags, tighten docs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* cli help covers apps delete --yes, vm destroy is json exempt, status test ignores the auto updates probe ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** git remote --apply keeps the push token out of .git/config ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** importers never print repository URLs with credentials ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** list --dockerfile and --image in up help ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **cli:** list upgrade, rollout state and tokens scrape in the completion tree ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* create the basic auth gate for static previews and refuse to publish without it ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **databases:** managed Redis stays on the private network, import errors stay out of logs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* drop compose database backup schedules when an app is deleted ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* drop partial es observability namespace that broke locale parity ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* enforce domain basic auth on static site routes, fail closed when unresolved ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* env set reads files only for explicit @./ or @/ paths, bare [@word](https://github.com/word) stays literal ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* fail closed on SSH deploy keys, block SSRF in host key scan ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* file values, imported jobs, job output and restore checks follow stricter rules ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* gate the database network page on the server's per-database root decision ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **git:** ssh sources use deploy keys only and follow the network guard ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* hold five templates back from 0.9.4 until their images pass admission ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* hold the otel-lgtm template back from 0.9.4 until its image passes admission ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* http cron jobs resolve app secrets at run time ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* import guard fails closed, runtime option drift, schedule cleanup ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* keep created apps when a build may be queued, hide repo credentials, gate gokapi setup ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* keep retain 0 when schedule omits it in compose db card ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* let static site domains own gate settings and clear the gate on preview teardown ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* make compose database restore atomic, single-flight and replacing ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* mount the next image cache volume where the standalone server writes it ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* next advisor detects next.js on upload deploys and the build report reads pages router routes ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* next cache handler honors soft tags in fallback and keeps invalidations during recovery ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* node patch status, install-agent flags, self-upgrade data dir and auto-upgrade docs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **nodes:** fail closed on wrapped dnf output and failed unit scans ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* old build requests pass the host auth chain and route to the right release ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* partial drain status, mesh self-peer and interface name, selector warnings, apps delete --yes, release branch version stamp ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* pin react-virtual to 3.14.17 so log terminal tests render rows ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* point the sidebar Registry row at a real page instead of the /images redirect ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **reconcile:** app delete removes its network on every node ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **reconcile:** apps wait for the node mesh and start once it is healthy ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **reconcile:** network cleanup never removes another instance's network ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **reconcile:** never collect networks without this instance label ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* rediss connect URL for TLS Redis and Valkey, Valkey connection probe ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* restore clitree, help and fan-in guards on the release tip ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* restore lint, build and test guards on the release branch ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* restore readable sidebar row size and contrast ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* runtime options apply on save, redis import guard, pinned release auth chain ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **secrets:** provider references follow provider scope and tier ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* serve both clears an existing www redirect ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **settings:** refresh keys.txt for registered runtime settings ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **spec:** carry user and working_dir through clone, export, compose redeploy and volume ownership ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* stop_timeout extends the stop grace, pids clamp on rootless, resolver drop warning ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **stress:** lift scratch rate limits and share the session with watch streams ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* unique build cache ids for long app names ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* upload deploys to a stopped app finish with a clear status and delete clears deploy history ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* vitals overall covers all routes, delete drops buffered vitals and cleanup respects name reuse ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* web build is green again (test type error and first load back under budget) ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** compact sidebar rows, 32px with a 2px gap ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** dialogs, menus and popovers render solid again ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** git provider rows show brand marks and tab strips no longer show a scrollbar ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** green type check, lint and tests for the release ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** mark invalid secret provider name and list Azure DevOps in git connections ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** one active sidebar row per page, consistent row and sub-row style ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** raise the spec reference chunk budget for the Procfile and app.json docs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** settings sidebar groups no longer scroll sideways ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** translate apps runtime settings, lock provider token save ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** type the import template dialog ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))


### Performance

* **api:** scoped app lists load one page instead of every app ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* faster mesh convergence on node join, clearer not-found page, labelled tables, quieter startup logs ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** load the OLED and glass material tokens only when needed Light and dark users no longer download the OLED block or the unused material tiers. ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** move palette and cleanup styles to lazy chunks, drop dead hero CSS ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** sidebar personalization loads on demand ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** split route loaders out of the first-load bundle ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))
* **web:** trim duplicate tone aliases and unused mesh token ([2299805](https://github.com/glincker/levelrail/commit/2299805513f7d31a8dd9faa8ce6ff99f16f637fb))

## [0.9.3](https://github.com/glincker/levelrail/compare/v0.9.2...v0.9.3) (2026-11-07)


### Features

* v0.9.3 ([#1442](https://github.com/glincker/levelrail/issues/1442)) ([43b39ba](https://github.com/glincker/levelrail/commit/43b39ba6c6ed55bf75e6ed40ddceafad6cb21633))


### Bug Fixes

* green CI after v0.9.3 (lint, schema, bundle budget, log terminal tests) ([#1446](https://github.com/glincker/levelrail/issues/1446)) ([e2a7f52](https://github.com/glincker/levelrail/commit/e2a7f527db32904543a4ba029d00751189d7e9c1))


### Documentation

* use a version placeholder in the pin example ([#1434](https://github.com/glincker/levelrail/issues/1434)) ([3235865](https://github.com/glincker/levelrail/commit/32358658675750786366f881b76228e5fa2eae59))

## [0.9.2](https://github.com/glincker/levelrail/compare/v0.9.0...v0.9.2) (2026-11-06)


### Features

* a moved domain is recorded as a change and can be rolled back ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* a stable Server Actions key for Next.js apps with several replicas ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* abilities hook and role-gated controls for the storage page ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* add Next.js doctor fixes for build, key, memory and shared cache ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* apex and www DNS plan endpoint and CLI ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* appearance follows the user across browsers ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* apply image auto-updates only inside an optional cron window ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* apply the apex and www DNS plan ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* apply typed diagnosis fixes from the crashloop card ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **apps:** read-only deploy plan for a repository ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **apps:** sticky app header with one primary action and a single diagnosis card ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* assemble the new storage page with verdict, disk bar, trend, policy and cleanup drawer ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* attention items carry a tier and a group, fixes reach their doctor rows, and no warning ships without a next step ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* audit anchor webhook, secret masking, plain-language errors, settings navigation, arm64 data and store and form refactors ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* audit log investigation with filters, chain verification and export ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* backup rows say what is wrong and offer the fix, stale drill targets are not restore failures ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* badge any non-normal runtime setting risk level ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* bulk actions on the domains list and parked group ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* bulk domain actions in one request and apps handler cleanup ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* calm selected states, appearance settings, related links and plainer wording ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* cleanup plan drawer with per-item selection, preview, apply and run history ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* cleanup runs accept an item allowlist and record who started them ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* compact app overview with visitors card, domain park, move and delete ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* compact settings sidebar and account page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* corner roundness, high contrast, code font and width control in appearance ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* create and plan install-scoped stacks through the API ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* daily disk history samples, forecast and system disk history API ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* **dashboard:** explain any doctor check from its row ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **dashboard:** sidebar groups the long tail behind seven primary links ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **dashboard:** version and health line in the sidebar footer ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* database volume lock on every volume delete path ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* default environment per project ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* deploy receipt approval window is a live runtime setting ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* deploy the pushed digest from GHCR and Docker Hub push events ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* derive template logos from @thesvg/react ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **dns:** more providers, token verification, a background DNS watcher and a rollback health floor ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* doctor warns when no one can be notified ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **domains:** explain every domain doctor check in plain words ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **domains:** one status bar on the domains page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **domains:** provider record steps, token verification result and live DNS watcher chips ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **domains:** show cause, evidence and fix steps in the domain doctor ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* download button for the visitors CSV export ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* downloadable deploy receipt with commit, digest, approver and gate timeline ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* eligible node sets and ordinal peers for per-node and ordered workloads ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* every status reason has a plain explanation and a drift test ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* existing secret references and typed placeholders for replicas, resources, domains, tolerations and labels ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* expired tokens are one quiet row and cleaned up, platform tokens rotate themselves ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* export domains and parked domains as CSV from the API and CLI ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* export one database or one node as code via database and node filters ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* export saved runtime settings as Setting documents ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* failing app rows show the reason and no zero apps flash ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* first run strip from install to a live app with an open link ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* first-run dashboard leads with one primary action ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* first-run onboarding shell with welcome, profile and preferences steps ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* flexible text size, custom accent and reduce motion in appearance ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* get started chip shows first app progress ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* get started stays reachable after dismiss ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* guided setup for using your own CI, and CI gate settings that explain unreadable sources ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* **iac:** configure existing node labels and taints from stack files ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **iac:** declare and export app tolerations and affinity in stack files ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* image auto-update window controls ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* image keep count and scheduled prune are runtime settings ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* images page with working remove actions and a clearer layout ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* inject PR_NUMBER into preview env for compose apps ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* install-scoped stacks may own only Node and Setting documents ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* installer enables HTTPS after a healthy install and prints provider firewall rules ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **jobs:** run now state, a history kept card and a clear never next run ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* keep the certificate attempt ledger across restarts ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **login:** follow the SSO auto redirect setting with a password escape hatch ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* MCP read tools for deploy policies and monitors ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* migration dry run on a copy of the database ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* new app page leads with what works without a git provider ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* nextjs.memory_floor_mb runtime setting for the Next.js doctor ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* offer a one-click fix when an image demands an env var such as a licence acceptance ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* OIDC listener port setting, plain directory up and upload progress lines ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **onboarding:** per-user onboarding API and CLI ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* one registry of pages for navigation, palette and breadcrumbs ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* optional automatic redirect to single sign-on ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* organization home page with profile and avatar ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* organization profile with avatar, slug and a home summary ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* palette and nav entries for the new settings pages ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* park keeps settings, parked and domain list state, persistent visitor history ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* park, move and attach for environment and static site domains ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* password policy settings with a strong default ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* per-environment values files for apply via --values ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* plain-language explanation and next step for every doctor check ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* plan apex and www records with a canonical host ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* posture checks for agent access, protected environments and audit anchors ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* posture copy for unencrypted offsite backups and an audit anchor status card ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* project export, certificate opt-out and budget, quiet sign-in ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* prove outside reachability with a staging HTTP-01 order ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* reachability card, alert kinds, parked cleanup strip, firewall commands and palette navigation ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* redesign the appearance settings page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* redesign the database setup progress card ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* refuse Node plans that weaken protected taints without allow_weaken ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* register Next.js doctor fixes for detected Next.js apps ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* remove chosen or unmanaged unused images from the API and CLI ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* report an issue opens the matching template with details prefilled ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* richer Next.js detection in the new app wizard ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* roll back a domain change within a window ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* roll back a domain DNS change from the domain page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* run storage commands from a terminal dialog with role-aware, copyable blocks ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* save appearance settings to the user's account ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* scheduled task run history cap is a runtime setting and unreachable cron schedules are rejected ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **scheduler:** taints, tolerations, affinity and live bin-pack scoring ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* Setting kind declares runtime settings in stack files ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* settings audit rows show stack, revision and token for stack applies ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* setup guide milestones and secret file cleanup ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* shared tile grid and settings layout primitives ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* show a Project or Install scope badge on stacks ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **spec:** reserve per-node and ordered workload fields ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack apply can weaken a setting only from a human root session ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack create --scope install and scope in stack list and show ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack lock covers runtime settings and fails closed on ledger errors ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack lock now covers node labels and taints routes ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack plan and apply take --allow-weaken for Setting documents ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack plan and apply take --values, plan values are capped and secret keys hidden ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* stack tokens get narrow node, setting and placement verbs ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* static site domain actions in the dashboard and scoped authorization for parked domains ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* static sites as IAM policy targets and parked domain test coverage ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* Status page keeps recommendations in a collapsed advisory block and silences work under both keys ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage 30 day disk trend chart with dashed fill forecast ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage inventory of volumes and stopped containers with a database volume lock ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage item list grouped by type or app with a reason column ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage policy strip with live cleanup and disk threshold chips ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage tunables are runtime settings that apply live ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage verdict line and interactive whole-disk bar ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* **store:** per-user onboarding state and the onboarding.enabled setting ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **store:** track workload instances with generation fencing ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* strict organization isolation with a cross-organization test matrix ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* subtle modern active and selected states ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* the CI gate reads GitLab pipelines and gates every automatic deploy, waiting in the background ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the command line tool guide is a terminal walkthrough personalised to the user and server ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the domains page has a structured header, status strip and first-run steps ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the Images page becomes a Storage hub with a disk breakdown and a node switcher ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the mesh endpoint resolves a hostname advertise address by itself ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the pre-upgrade backup is restored to a scratch copy and checked before the upgrade proceeds ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* token hygiene, project export and certificate budget in the dashboard ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* tokens page merges banners and flags unused tokens ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* translate the git source card and create-from-git networking fields ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **updates:** list pending migrations and test them on a copy ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* upgrade plan lists the pending database migrations ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* v0.9.1 ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* v0.9.2 ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* visitors CSV export, domain alert rules, parked retention and the reachability check ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* warn inline when a stored app redeploy schedule will never run ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **web:** edit node taints and app tolerations from the dashboard ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **web:** export an app or database as code from its page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **web:** Import YAML diff preview on app, database and node pages ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* week-2 restore reminder card on the dashboard ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))


### Bug Fixes

* a partial router never breaks a page through the related links row ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* a refused domain move rollback keeps the change available ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* app pages no longer scroll sideways on phones, nav labels keep their full text and the mobile menu opens at the top ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* appearance option groups use the full width and take half the height ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* audit range verify reports whole-chain state, honest head labels and complete CSV export ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* audit verify catches deleted oldest rows, export truncation is exact and complete ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* Base UI triggers declare when they are not native buttons ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* canvas link shows locked instead of hidden ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* close CLI help flag gaps and make the coverage check follow shared usage funcs ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* compact overview header and no waiting-for-DNS badge on automatic addresses ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* compact recommended strip and collapsed failure card on the app overview ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* deploy receipt only names a bound approval and marks failed lookups ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* dialogs no longer overflow their popup when content has a long unbreakable string ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* disk pressure no longer prunes anonymous volumes unless orphan volume deletion is on ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* doctor call-to-action guard reads only package-level consts so it is deterministic ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* domains table test finds its deploy link by the link role ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* error text fallback matches the plainer server error wording ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* firewall guidance prints commands for the detected backend only when a port is blocked ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* first app status test counts its https links now that link buttons keep their role ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* give the stack drift token its own GET allowlist ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* harden agent posture checks and the CLI score floor ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* image prune schedule and password policy edge cases ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* list doctor cloud in the command tree and budget the settings registry's readers ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* logs tab says when there is no container ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* make the apex and www apply safe to fail and undo ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* mobile header fits one row at 390 pixels ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* Next.js standalone apps start with the standalone server and keep static and public files ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* Next.js standalone start and Server Actions key edge cases ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **onboarding:** allow skipping for now before the flow has started ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* one Docker guard decision is one row and no state hides a real exposure ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* one replica restart never creates duplicate containers ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* pooler image is a pinned runtime setting with a verified default ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* preview database teardown removes its volumes and recreated databases are not purged ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* raise the settings registry fan-in budget to match its readers ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* release PR CI failures in orphan reclaim, route coverage, bare 500s and link buttons ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* restart policy sweep for containers created before the default ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **scheduler:** document --toleration-exists and add the Spanish score mode text ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* schedules with no real next fire time are rejected at save and never fire in the schedulers ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **schedules:** never run or fire a schedule with no next run, and validate every schedule at save ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **schedules:** validate spec jobs, guard tickers and report stored schedules that never run ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* self-upgrade stall detection, cancel and recovery with a redesigned updates page ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* **stacks:** drift checker sees hand edits to owned node taints ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* status reason catalog covers hold and queue reasons, shrink deploy row ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* storage disk bar without inline styles, soft card tooltip ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* **store:** renumber workload instances migration to 3195 ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* the appearance rail marks the last section at the page bottom ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the appearance section rail stays in view, follows scrolling and shows icons ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the audit export keeps paging against servers that send no truncation header ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the image removal preview reports the bytes it will free ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the page help button no longer overlaps the header action ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* the platform's own listeners are not exposure drift, and published ports are grouped per container ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))
* tighten who can grant stack verbs and which settings a token can write ([c12cbf6](https://github.com/glincker/levelrail/commit/c12cbf632f27b5d7eaeb25f7f521721f95376c6b))
* top bar count badges no longer clip or overlap neighbours ([f9ba5be](https://github.com/glincker/levelrail/commit/f9ba5be5a837c2bd30c96ab20486a768842ed026))

## [0.9.0](https://github.com/glincker/levelrail/compare/v0.8.8...v0.9.0) (2026-11-02)


### Features

* add 10 templates: imgproxy, rss-bridge, opengist, languagetool, ackee, hyperdx, romm, flagsmith, yourls, pgweb ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add 4 templates (Reactive Resume, Spliit, Jellystat, Gitness) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add chronograf and mkdocs-material templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add Cleanuparr, Multi-Scrobbler and SmokePing templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add database and data store templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add Docling Serve, Deluge and Mylar3 templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add eight templates (Seerr, Wizarr, Maintainerr, SABnzbd, LubeLogger, Spoolman, Shaarli, Element Web) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add Games template category and gallery filter ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add Kokoro TTS, MeshCentral and Ombi templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add license and source repo for AI, developer tool and productivity templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add license and source repo for communication, database, monitoring, media and application templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add license and source repo for infrastructure, security and automation templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add Lychee and LinkAce templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add observability, mail and self-hosted app templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add read-only cloud and iptables preflight checks to doctor ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add settings ddns CLI commands ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add swagger-ui, remark42, wiremock, plantuml-server and isso templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add thelounge, mafl, redis-commander, kroki and commafeed templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add tinyauth, filebrowser-quantum and rustfs templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* analysis reports on demand with digest evidence, right-sizing thresholds read from env, and a per-app report list ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* apps cdn CLI and safe re-sync of proxied DNS records ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* apps console for template-declared consoles ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* apps init writes a starter app.yaml from the embedded schema ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **apps:** give each life of an app its own identity ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* appwizard detects Hugo, Jekyll, .NET, Phoenix, Deno, Gatsby, Angular and Procfile apps ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* arm64 platform metadata for catalog templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* audit hook on every MCP tool call ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* audit local stdio MCP tool calls ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* BASE64BYTES template secret generator for N random bytes of padded base64 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* build network policy as a runtime setting, default open ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* cap build memory with a runtime setting and explain out of memory failures ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* CLI suggests the closest command or flag on a typo, explains empty lists and adds doctor paths and cleaner flag errors ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* Cloudflare client IP preset API, CLI and dashboard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* Cloudflare client IP preset with live range refresh and Shield guard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* count recorded smoke passes as Verified with tested architectures disclosed ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* cutover checklist card on the domain page ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* cutover verifier settings, scheduled database password rotation, app scale section ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* cutover verifier, atomic volume import, pooler upgrade without restarts ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* dashboard card for the dynamic DNS updater ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* dashboard switch for single-host DNS-01 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* database branches from a backup or point in time, safer firewall trial rules ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* decide domain DNS readiness from authoritative answers ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* default retention window for scheduled backups ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* deploy copies mode in the dashboard, smoother deploy CLI, redirect and boot fixes ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* deploy drain and watch windows as runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **deploy-urls:** copies mode setting so old deploy copies stay private by default ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* desktop mode token exchange with host and origin checks ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* disk guard and telemetry retention as runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* DNS host detection wizard with live record status, zone and delegation checks, and Platform settings split into searchable pages with a DNS providers page ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* dynamic DNS updater core with quorum IP detection and generic URL and DuckDNS providers ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* edit an app's rolling update budget from deploy settings ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* **email:** diagnose common SPF, DKIM and DMARC problems ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* enforce plugin egress through an allowlisting proxy sidecar ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* experimental managed mail server with guided setup, DNS records, mailboxes, aliases, queue, certificates, backup and restore, and system email through your own server ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* experimental remote MCP endpoint with an OAuth 2.1 authorization server, a consent page, a connected clients section in CLI access and mcp-clients CLI verbs ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* export an app as plain compose with an env template ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* expose license, trust and verification on templates in the API and CLI ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* fallback certificate and replica views, enable-pooler fix action, fresh checkout web build ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* field selectors on get, database edit, delete-data on delete and recursive cp ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* first-run polish with a compact Get started, one-click starts on the empty Apps page, visible template Deploy buttons and a clearer framework picker ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* flag hosted hosted package imports with a named replacement ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* framework preset icons and Oracle storage preset with per-preset account label ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* framework presets for Rust, Flask, NestJS, Astro SSR, Hugo, Jekyll and Eleventy ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* game server status card with join address on the app page ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* game server status ping and join address for TCP game ports ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* generate runtime settings docs from the registry ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* harden the Minecraft template and add Bedrock, Factorio, Terraria and Palworld game servers ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* heartbeat job tunables as runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* host firewall status for every backend, honest doctor firewall check, fallback certificate mode ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* hosted-platform cutover checklist, env pull import and Docker version doctor check ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* import self-hosted platform services, tasks and backups during migrate ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* ingress body limit and access log retention as runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **ingress:** cache hashed static assets and revalidate pages, compress static site responses ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* install kind and form fields in the catalog index ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* internal incidents opened from confirmed monitor outages, with draft then explicit publish, an operator incidents view, API and CLI, and signed webhooks to status page subscribers ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* interpolate default and required compose variables ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep volume backups when a pre-hook fails, flag them inconsistent, and always run the post-hook with env-bounded hook budgets ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* label the superseded release on new containers, show a held-release chip, and drop rollout progress when an app is deleted ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* levelrail vm commands for the managed macOS runtime ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* live replica count, Postgres pooler default setting and saturation alert, firewall ports tab ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* local backup targets default to a private folder under the data directory and refuse writes on a full disk ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* manage dynamic DNS from platform settings with live reload and boot wiring ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* managed VM runtime template and guest isolation ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* match running images against a verified advisory feed and refresh affected apps onto the newest digest, with a Security Advisories tab and an advisories CLI ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* no-container logs state, one-row mobile header, pin keyboard shortcut, es for first-week namespaces ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* one domains status bar, single tokens banner and create action ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* one TLS status for domains behind an existing proxy with retry and auto recheck ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* one-shot job status survives a control plane restart ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* opt-in DNS-01 certificate issuance for non-wildcard hosts ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* per-app Cloudflare proxy, app env in static builds, static framework matrix ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* per-app read-only root filesystem (security.read_only_rootfs) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* per-job heartbeat ping-out for scheduled tasks ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* plain-language request errors with a next step, default mutation failure toast ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* plugin egress proxy core and APP_ prefixed plugin and pipeline settings ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* plugins can take their allowed host from operator config, and the approval screens say what network access a plugin gets ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* Postgres pooler ships a pinned default image and cross-node apps reach it over the mesh ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* precise certificate diagnosis for domains behind an existing proxy ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **previews:** preview static sites from pull requests ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **previews:** remove static previews when a pull request closes ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* probe the declared health path from the host in template-smoke ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* publish the audit chain head off-box and verify against it ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* purge the Cloudflare cache when a static site is published or rolled back ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* rate limits, body limits and deploy concurrency as runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* read-only default and allow-changes switch in the token dialog ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* read-only default scope for new MCP tokens ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* record-verified tool, opt-in smoke recording and pinned scanner image ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* refuse a wrong-architecture image when the node cannot emulate it ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* resolve compose variables from the app environment ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* restart long-running apps after a host reboot with a runtime setting ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* rollout progress survives restarts, drains use live readiness, waves start replicas in parallel ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* runtime backup root and boot rechecks, clone placement, drift owners, Spanish settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* runtime setting for single-host DNS-01 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* runtime settings search, category jump list, risk badge and compact rows ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show authoritative, public and local DNS answers on the domain card ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show failure reason on app rows, header-first overview, no 0 apps flash ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show license, verification and deprecation facts with filters on the templates page ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show missing compose variables in the CLI ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show plugin egress denials in the dashboard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show plugin egress proxy denial counts in the plugins API ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stack detection for Ruby, PHP, Rust, Elixir, Deno, .NET, Procfile and static generators ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* start compose services in depends_on order ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **static:** keep only the newest static site releases ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* template PR workflow that checks only changed templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* Tigris S3 preset and docs for GCS HMAC keys and Oracle Cloud Object Storage ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* translate more of the dashboard into Spanish ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* translate more of the dashboard into Spanish (part 2) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* translate more of the dashboard into Spanish (part 3) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* translated runtime setting titles and descriptions, Spanish runtime settings ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* upgrade --dry-run and a visual upgrade preview with disk and backup checks, and an upgrade is refused when its pre-upgrade backup fails unless skipped ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* uptime monitors with confirmed failures, cron heartbeat and TLS expiry checks, a monitor_down alert rule and live monitors on the status page ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* v0.9.0 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* versioned catalog index with license, listing, verification and image facts ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* vm export, reset, upgrade, uninstall and token helpers ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* volume export and import, independent base backup schedule, exposure drift check ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **web:** single page app mode toggle in the new app wizard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **wizard:** carry single page app mode into manual static builds ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **wizard:** detect static site generators as static sites ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **wizard:** turn on single page app mode for client routed sites ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* zero-downtime domain cutover checklist and pre-flight probe ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))


### Bug Fixes

* accept only canonical hex in webhook signatures ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* accurate doctor port and arch text, installer and approval hints, docs ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add logo entries for the new catalog templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add missing Spanish keys for the Microsoft tenant id field ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* add the lima runner to the execgate allowlist with a reason ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* align API contract tests and keep exposure trial errors server side ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* allow deleting a backup target that only has history from deleted resources ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **analysis:** bound manual report runs ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **apps:** recreate a container that belongs to an older life of the app ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **apps:** serialize every path that creates an app by name ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* block deleting a backup target that buckets or DR settings still use ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* bound compose interpolation work and reset dependency waits on redeploy ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* bring internal/changes fan-in back under budget ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* build before stopping in the local dev script ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* cap a defaulted token at the caller's abilities and document behaviour changes ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* carry the build network mode to build nodes and refuse agents that cannot enforce it ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* clamp env limit seeds, confirm raised limits, stream direct asset uploads ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* clear lint findings and a timing-dependent limit test ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* clear sleep rows of deleted apps and create deploy-url copies suspended in one write ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* CLI polish from the real-host run ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* clip the Apps table node column and show realistic image digests in demo data ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* close the create vs orphan sweep race on the main create path ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* confirm weakening resets of runtime settings in the dashboard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* correct only and or-later license suffixes and unreleased license terms from upstream evidence ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* dashboard polish across incidents, consent, advisories, rollout, monitors, security tabs, upgrade card, backups, domains, login, deployments, templates and the Apps header, with clearer errors, retry actions, readable contrast, a single-row top bar and layouts that hold on phones ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* delete orphan sleep rows atomically so a recreated service keeps its row ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* deploy URL copies are really born suspended ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **dns:** keep DKIM key case and limit proxy checks to SMTP and IMAP names ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **dns:** report two SPF records as a failure ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* doctor image_arch also checks apps whose latest deploy failed ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* doctor image_arch reports apps refused for architecture from the stored condition ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* document heartbeat flags in jobs help ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* drop stdin_open and tty from the game templates ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* expose the SeaweedFS S3 API on its own route ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* fail closed on invalid build network values, confirm weakening, case-insensitive env seed ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* fail the zero-downtime probe when a redeploy never cuts over ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* flush held log lines before trace lines in the live deploy log ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* fold in the 0.8.13 line fixes ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* game templates boot by default and stop getting a web route ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **git:** apply the single page app setting to push deploys ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **git:** keep the single page app setting when a git source is reconnected ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* give TCP-only apps no automatic hostname, route or certificate ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* harden app export secret classification and authz ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* harden cutover verifier probes and volume transfer ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* harden desktop mode exchange (per-peer limits, host-only cookie, durable TTL) ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* harden the stdio MCP audit rows ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* hold log lines only for multi-line secrets and mask single lines directly ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* honest first-access path on a bare IP install ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **hooks:** stop two waiters reclaiming the same build slot ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **ingest:** only count failed authentications against the limit ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* inspect image architecture through the Docker API in doctor ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* issue the pre-switch certificate for one host over DNS-01 instead of flipping every host ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep bots and scanners from waking sleeping deploy-url copies ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep DDNS min gap across settings changes, add target clear and jobs heartbeat host ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep ingress serving when no config can be restored, back off failed CA switches, use the stored ACME email ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep ingress serving when the CA switch reload fails ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep masking carry raw and mask error issue titles before truncation ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep real ai tool input while a confirmation is pending and mask it on resolve ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep sleeping deploy-URL copies asleep across Tick and repair crashed wakes ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep sleeping deploy-URL copies down through unsuspend and report them stopped ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep the live log tail held after backfill so split secrets are masked ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* keep the VM app network pool inside the allowed range ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* label template memory as working set and apps get memory as the container limit ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* let an explicit retry clear a failed CA switch ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* let only inline-error consumers opt out of the default error toast ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* list backup history by storage destination ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* list stream and direct ports in doctor, clear stale Suspended, document private storage endpoints ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* list the smoke recorder in the process spawning allowlist ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* local backups on a fresh install, nftables firewall card, clearer app deploy and token CLI ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* make the openclaw template installable and trust the ingress proxy ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* make the vm commands boot a real control plane end to end ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* managed VM template and guest isolation issues from the first review and real boot ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mark archived and unmaintained upstream templates deprecated with a plain reason ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask deploy attempt reasons and extend the free-text sink guard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask error events and webhook delivery excerpts through the registry ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask free text in alert history, ai chat, gate, query history, team, node security and exit evidence, and mask log reads ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask secrets in build output, event streams and stored run text ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask secrets split across log lines in SSE streams and mask delivery, email and one-shot job text ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask secrets split across stream writes, JSON-escaped forms, overlaps and cap boundary ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask stored task output and deploy error text ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* mask stored telemetry log rows on read and in deploy notifications ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **mcp:** refuse OAuth tokens when the OAuth store is missing ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **mcp:** require a live client for grants and keep read with sensitive scope ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **monitors:** count repeated forced failures, reset heartbeat history, merge incident components ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* narrow the stop-first takeover and keep the old release down while the candidate runs ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* no duplicate loopback binding for a stream on the routed port ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* obtain certificates after switching ACME CA without a restart ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* one status for domain DNS and proxy TLS, recheck DNS, connect NS provider, ignore stale ACME log lines ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* pass public env vars to framework builds and send the cron secret from translated hosted-platform crons ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* plugin egress proxy mode starts under a root control plane ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* populate SERVICE_FQDN and SERVICE_URL for template services with a domain ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* preserve manual env edits on domain edits, report skipped members, test the authz gate ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* private template publishes no longer block a public game port, and port 80 redirects only certified hosts ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* proxy status summary tests and unreachable state ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* quiet shutdown, accurate doctor lines, clearer API and CLI errors, usable app export ports ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* quota and ownership checks for database restore and branches, seed preview databases from backups ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* raise fan-in budgets for the catalog platform tools ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* record license ids exactly as upstream states them, no invented only or or-later suffix ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* record real SPDX ids for source-available, EUPL and PostgreSQL licenses ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* refresh app ports after boot, import env into secrets, accurate standalone hint ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* refuse custom Dockerfile frontends when the build network is restricted ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* refuse to run query history entries that were masked ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* refuse tools/call for tools hidden from the token's abilities ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* regenerate runtime settings docs ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* register apps game-status in the command tree ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* register ddns, dns01 and heartbeat flags in CLI inventories ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* register trimmed and LF forms of multi-line secrets ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* register vault values and preload secrets at startup ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **registry:** compare host and port for the built-in registry ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* reject a bad repo URL before apps create inserts a row ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* release an app name only after a delete commits ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* require confirm_weakening when a runtime setting reset restores a weaker value ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* restrict the platform scan to the requested images ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* scan catalog platforms through the registry API ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* scope crash loop line and token dialog tests to the current UI ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* security and reliability hardening across sign-in, deploys, builds, storage and installs ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* set n8n WEBHOOK_URL instead of binding N8N_HOST to 0.0.0.0 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* set string runtime settings from the CLI and pick them from a select in the dashboard ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show can_change for tokens with attached IAM policies ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* show only published incidents and public updates on public status surfaces and open incidents past the global threshold ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* skip deploy URL copies when fallback domains are off and no base domain ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* skip the default error toast for mutations that show their error inline ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* split the domain editor description into typed t() keys to avoid deep Trans instantiation ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **sso:** require a tenant to create Microsoft accounts ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* start heartbeat and DDNS workers lazily to stay under the goroutine ratchet ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **statuspage:** never cache a read that raced a settings change ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stop deploy URL copies from running as extra replicas ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stop domain edits from rewriting stored secrets and honor the current domain ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stop search icons overlapping the placeholder text ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stop the previous release before a single-writer or stream-port takeover ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **store:** renumber the app incarnation migration to 3155 ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stream secretmask writer output when the registry is empty ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* stub the DNS-01 endpoint in the platform settings test ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **supplychain:** honour an emergency override when the scan is unavailable ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* surface the CA switch retry notice in the status API and CLI ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* tighter cutover verifier output, volume transfer limits, firewall restrict with lockout protection ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* translate the app overview, deployments page and shell panels and show a real deployments empty state ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* translate the navigation, status page admin, security center, access, audit, SSO, teams, firewall, platform settings, databases, nodes, updates, backups, templates, attention and cleanup pages to Spanish ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* type the domain editor Trans by namespace and list game templates without a mark ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* update the runtime settings registry size ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* use v4 container max variants so the mobile header collapses to one row ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* verify image digests on the direct promote path and treat private registry auth failures as inconclusive ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* wake deploy-url copies for browsers that send no Sec-Fetch-Mode on any scheme ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* warn on runtime settings only when weaker than default, restore env hint key, shorter search placeholder, larger env copy target ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **web:** follow zone record pages and retry in-flight detections ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **web:** hide restore command when the upgrade skipped its backup ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **web:** one DNS option, delegation warning, retry delay parsing ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* **web:** reset rollout form per app and keep publication errors ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* wipe backup target credentials inside the retire transaction ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))


### Performance

* load docs search text lazily so the eager manifest stays small ([715c078](https://github.com/glincker/levelrail/commit/715c078cdc6710ee1d657e25d13ac07a67626fde))
* lower boot peak memory from 229 MB to 157 MB and index the busiest read paths, with failed deploys lists up to 75 times faster ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))
* split the dashboard first load, 1794 kB down to 1642 kB, and keep i18next on 26.5.3 so the vendor chunk stays 43 kB smaller ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))


### Miscellaneous

* release v0.8.12 ([8fa3a0b](https://github.com/glincker/levelrail/commit/8fa3a0b6c3000679443feb2cb8b6bbcad4f3f33e))

## [0.8.8](https://github.com/glincker/levelrail/compare/v0.8.7...v0.8.8) (2026-10-30)


### Features

* add a sync workflow for translated READMEs ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add app type model, parameter schema subset and Check (ADR 052 slice 1) ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add app types store and API behind LEVELRAIL_APPTYPE_ENABLED ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add apps tree command ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add explain command for config fields ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add field descriptions and defaults to the config schema ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add fleet-wide widget types to dashboards ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add levelrail-cli app-types apply, list and check ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add offline validate command for resource files ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* add status page and status component terraform resources ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* analysis report API, CLI and MCP read tool ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* apply --server-side and edit as a compare-and-swap ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* apply and export inline app files ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* assistant write, loop, empty-result and error-scrub guards ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* detect the OrbStack socket for local development ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* deterministic incident and cost analysis reports, off by default ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* estimate monthly saving in the app resource recommendation ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* explicit release id on apps promote and rollback ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* grouped, branded status page with atom feed, history pages and badges ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* init --commented and --out render a schema-commented app.yaml ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* Levelrail v0.8.11 ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* list an app's releases in the API and CLI ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* list an app's releases on the overview ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* make release bindings authoritative for promote and rollback when on ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* manage status page groups, branding and public links in the dashboard ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* monitors CLI commands and experimental monitors docs ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* monitors REST API behind APP_MONITORS_ENABLED with boot wiring ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* pipeline promote and rollback steps retarget release bindings ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* server-side apply on the v2 app and database API ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* shadow-write release snapshots and environment bindings behind APP_RELEASE_BINDINGS ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show a QR code on the two factor setup dialog ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show analysis reports on the app overview ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show binding history in releases API and CLI ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show schema field help in the config editor ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show the pinned image digest on promotion approvals ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show the resource tree on the app overview ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* show the right-sizing saving on the app page ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* status page groups, branding and new public routes in the API ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* status-page group and branding CLI commands, docs ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* store for analysis reports ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* store release id on approvals and add binding retarget ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* translate new app, deploys and domains into Spanish (part 2) ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* translate the first-run dashboard flow into Spanish (part 1) ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* uptime monitor engine with http and tcp checks, batched results and hourly rollups ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** fleet overview widgets for the Metrics tab ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** offer an IP and port or a domain when the app address does not answer ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** one-row app navigation with thesvg glass icons ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** palette colour grade with a dark gradient field over a lighter glass panel ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** search across registries and docs, command pills, recent bubbles with local history ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** thesvg glass icons everywhere, new banner, one-row app nav and command search ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))


### Bug Fixes

* add fan-in budgets for deploy and kit/upgrade ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* allow existing nolint directives and re-balance the fan-in budget ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* apps create --file saves the spec rollout policy ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* audit invite and device paths even when a later step fails ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* check apps served only through the ingress and flag an unreachable public address ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* clear the CI failures on the release PR ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* correct alert rule schema descriptions ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* deleting a verified backup works and a restored one returns 409 ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* flag apps linked to a database as pending after pooler changes ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* gate before binding retarget, release rollback marking, authz before release lookup ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* give the pre-commit tsc stage a larger node heap ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* guard empty file list in check-i18n ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* keep existing status pages noindex after the v2 upgrade ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* keep translated READMEs out of the docs search index and give the CLI reference room ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* lazy-load the app overview sections to stay within the bundle budget ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* make binding undo conditional, uncancelled and audited ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* match the brew test to the current help output ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* pin promotions to the source image digest ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* register the apps tree subcommand in the command tree ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* restore drills skip local targets quietly and report them as not applicable ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* run the locale parity test under the shared vitest setup ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* save and export app rollout policy through apply ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* serve app routes on plain http when systemd holds port 80 ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* testing a local backup target checks the directory instead of asking for keys ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* undo binding on failed apply, verify release digest, audit retargets ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* verify pinned digest at promotion approval and pipeline rollback ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** hide the stray scrollbar on the dashboard tab strip ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* **web:** lead with an address that answers when the free test domain does not ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* wire the assistant write guard to the AI control mode ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))
* write audit rows for the remaining mutating auth routes ([3017b3a](https://github.com/glincker/levelrail/commit/3017b3a41546b45c6ac21d2017aae144bae72114))

## [0.8.7](https://github.com/glincker/levelrail/compare/v0.8.6...v0.8.7) (2026-10-29)


### Features

* **agent:** report a silent control plane to an off-host URL ([46d7f01](https://github.com/glincker/levelrail/commit/46d7f01144e677a720b169468d370bb801dca717))
* **api:** app urls report a plain-http link when the ingress routes one ([a0e426f](https://github.com/glincker/levelrail/commit/a0e426f060aa791331132776f8db52b4753e2d46))
* **api:** report deploy outcome and reason on every deploy response ([cf90975](https://github.com/glincker/levelrail/commit/cf90975a6130e6596bcbe4769e668c7f35d76f08))
* **api:** show UDP ports and refuse conflicting compose deploys ([adcbc1e](https://github.com/glincker/levelrail/commit/adcbc1e222b9fa5e16fd6884cd49a39b954abbad))
* **api:** v2 list, get and watch for apps, nodes and databases ([cff5d7f](https://github.com/glincker/levelrail/commit/cff5d7fb8c9711dbc87dda24d4c40156be466233))
* **api:** verify GitLab and CircleCI OIDC identity tokens ([1c6b267](https://github.com/glincker/levelrail/commit/1c6b2675cbbc88993a66c6f69e9f48caec529f3f))
* app status reports the deploy outcome and reason ([aa32fc4](https://github.com/glincker/levelrail/commit/aa32fc4041310371436d1b073216339788aa1953))
* apps deploy-compose prints the API's compose warnings ([4c15047](https://github.com/glincker/levelrail/commit/4c15047b52c0b2139340dc8f23ec0bf73e727f74))
* **apps:** private app tunnel from the CLI and dashboard ([c091157](https://github.com/glincker/levelrail/commit/c091157b031b0e74fa8360ab61f1fa4514e98a2b))
* **apps:** show template setup notes in Access details for any template app ([c2c45db](https://github.com/glincker/levelrail/commit/c2c45dba2158cd8be97be42750e2db4144daeb4c))
* **backup:** copies verify checksums and carry a manifest, add local directory targets ([18678d5](https://github.com/glincker/levelrail/commit/18678d5b72398860d95d649595a46a0377f8896b))
* **backup:** copy backups to a second destination with lag alert ([3f4f3bf](https://github.com/glincker/levelrail/commit/3f4f3bfa37ae668dc3b7d96f809ba1e74b349a36))
* **backups:** local directory target form and copy manifest indicator ([7e893be](https://github.com/glincker/levelrail/commit/7e893bea31956780d36c5484fd101c73dba53196))
* **catalog:** add Headscale and Authelia templates ([77c1fb4](https://github.com/glincker/levelrail/commit/77c1fb4be087c331841d5b60f247a114e1247827))
* **catalog:** add Radicale template ([711c5bf](https://github.com/glincker/levelrail/commit/711c5bf61bc629df38cb126b4fbc3fe1fec9ae74))
* **catalog:** add RSSHub template ([16126b1](https://github.com/glincker/levelrail/commit/16126b169f24bc47ca3b99aa041e5c0ed6ed8ec4))
* **catalog:** add RustDesk server template ([5350b08](https://github.com/glincker/levelrail/commit/5350b0816d2d78ee4a2066f63dc5246bd409d6bb))
* **catalog:** add setup notes to RustDesk, Mosquitto and two more templates ([a7ae492](https://github.com/glincker/levelrail/commit/a7ae492cd42aa061c0ec5202071dcb68363cb9a7))
* **catalog:** expose an optional template description in the API ([6a77b77](https://github.com/glincker/levelrail/commit/6a77b77dca839d03fa9d1e9bd15ba7ed85936db1))
* **ci:** trust GitLab and CircleCI pipelines to deploy with OIDC ([1b8afb4](https://github.com/glincker/levelrail/commit/1b8afb414c7b7528b192ee691c49b59a7f9c74e5))
* **ci:** trust GitLab and CircleCI pipelines to plan and apply stacks ([cf6ec5e](https://github.com/glincker/levelrail/commit/cf6ec5e3904c23ee9b94b65f55fecf86105ddca1))
* CLI status and wait print the server's deploy outcome reason ([fe916d4](https://github.com/glincker/levelrail/commit/fe916d46ec2283f06835dd0f12c38fa6cf473ef7))
* **cli:** add provider-neutral apps ci token and trust commands ([3135618](https://github.com/glincker/levelrail/commit/3135618d0a2bd5131ee9bf9c267a8c7efe60406e))
* **cli:** apps create --file sends published_ports ([70d8b2e](https://github.com/glincker/levelrail/commit/70d8b2e81d625799fc33f6a5abf6cd3159974b1e))
* **cli:** decode published ports on app and compose deploy responses ([a630c99](https://github.com/glincker/levelrail/commit/a630c9992ece68756f29303fe5a0db82f897511e))
* **cli:** deploy-compose warns about ignored compose keys ([0d180a1](https://github.com/glincker/levelrail/commit/0d180a1280edbd3b471af1fbbc9266f09d7b72ad))
* **cli:** explain a host port already in use ([14b49fa](https://github.com/glincker/levelrail/commit/14b49fa031bc7c2caa7879ef3c106a3d41db5536))
* **cli:** explain published port refusals with a next step ([786c18d](https://github.com/glincker/levelrail/commit/786c18df5a96d07f6923a9a5c85c8058e96c687f))
* **cli:** explain, api-resources, rollout, config contexts and -n/-A scope flags ([1068dcd](https://github.com/glincker/levelrail/commit/1068dcd93b2fec41c9c1e7a67ded8e64dcb69dc5))
* **cli:** kubectl style get, describe, delete, edit, port-forward and cp ([bf5f8ab](https://github.com/glincker/levelrail/commit/bf5f8ab3070851b42254124165e7cc0d98c1c11b))
* **cli:** list, copy and delete volume files with apps volumes ls, cp, rm ([c7c16e2](https://github.com/glincker/levelrail/commit/c7c16e20a45cfcdb323821f51766b63a3fa4c378))
* **cli:** restart --wait exits on the real outcome, add env unset ([ae4336b](https://github.com/glincker/levelrail/commit/ae4336b8934c8dfc74cbdcd6876966dfceca2399))
* **cli:** set the agent silence URL with settings heartbeat ([ecfcaee](https://github.com/glincker/levelrail/commit/ecfcaee49c92f0c9888da956a61a454e47b7b76e))
* **cli:** show published ports as 53/udp in apps and compose output ([cce31d8](https://github.com/glincker/levelrail/commit/cce31d8b5b39c4f41c36cfbfb558fda23ddfc763))
* **cli:** show template setup notes in templates get ([5a80fd9](https://github.com/glincker/levelrail/commit/5a80fd9355b889e1a8cb9adbad630244b4e09797))
* **cli:** up stops when the remote branch lacks your commit ([32c8a07](https://github.com/glincker/levelrail/commit/32c8a075cd999014995b1a03cfa9ffcc2c0bbf31))
* **cli:** up waits for a healthy first deploy ([3574b29](https://github.com/glincker/levelrail/commit/3574b29c11078f22073b16fe6cdaf674fac3d636))
* **cli:** yaml, wide, name, custom-columns and jsonpath output formats ([8e26907](https://github.com/glincker/levelrail/commit/8e26907992ee783a7f312f9341a88bf0155cd186))
* **compose:** accept UDP ports and store them per service ([19b4b92](https://github.com/glincker/levelrail/commit/19b4b92e8547f4cf9f7ae18eae3a6d9c588ff59b))
* **compose:** apply mem_limit, cpus and deploy resource limits ([4d98673](https://github.com/glincker/levelrail/commit/4d98673851913450d3cbe3ec2fabdc7e8c0487ca))
* **compose:** apply shm_size to /dev/shm with drift recreate ([29eb24c](https://github.com/glincker/levelrail/commit/29eb24c11026070afe75f42cb85077cb1b42d5b2))
* **compose:** corpus test and warnings for compose keys that are ignored ([e09ec38](https://github.com/glincker/levelrail/commit/e09ec38dc513d939833e201da18a2aefdad8f085))
* **compose:** health probes run from outside the container ([03abded](https://github.com/glincker/levelrail/commit/03abdede6461fb8465df36aed5accf4e769a048a))
* **compose:** record an explicit restart no or on-failure policy ([48c56ad](https://github.com/glincker/levelrail/commit/48c56adbd735460b53a2bbf66e054c9a2efa1fef))
* **compose:** refuse a UDP port another host process already binds ([259aafb](https://github.com/glincker/levelrail/commit/259aafbd7295c672b6c6922d88677763b7e9c52c))
* dashboard hero uses the server deploy outcome ([f779291](https://github.com/glincker/levelrail/commit/f77929117abf07c0eefcccb6577fd6d2912e188f))
* **dashboard:** give the available update its own strip ([739a26a](https://github.com/glincker/levelrail/commit/739a26acef2fb72bdbe98f9be510883bb05942bf))
* **databases:** per-database pooler pool size and max client connections ([2b7a823](https://github.com/glincker/levelrail/commit/2b7a823be1f052de4b5a6fb88c2f418b15f44e24))
* **databases:** run an opt-in transaction pooler beside managed Postgres ([3cd9cd9](https://github.com/glincker/levelrail/commit/3cd9cd99bcaeff550a5546f15f3346a258b120a1))
* **databases:** toggle and inspect the Postgres pooler from API and CLI ([1e42269](https://github.com/glincker/levelrail/commit/1e42269b2590e4381521572505b24acb03242585))
* **deploy:** snapshot linked databases before a deploy and roll back with data ([d38cb36](https://github.com/glincker/levelrail/commit/d38cb362cfddc767acb0ef03e67e000bdc61524c))
* **deploy:** wait for CI checks before a push deploy ([0fe52c8](https://github.com/glincker/levelrail/commit/0fe52c80081410f58905b79934de18d243ad34d6))
* **domains:** guided four-step domain setup stepper ([d73482e](https://github.com/glincker/levelrail/commit/d73482e08d04948d0e1f1c24a94ddc39f39e2c36))
* **files:** app files docs, template file checks and a Gatus template ([feae307](https://github.com/glincker/levelrail/commit/feae30725d99dcc31ef570be2dd036c787b8dcb2))
* **files:** apps files ls, set and rm in the CLI ([9711b29](https://github.com/glincker/levelrail/commit/9711b292ee16fef5612f8ea76414ae6d0d83e43b))
* **files:** files API and compose inline configs ([e444234](https://github.com/glincker/levelrail/commit/e444234b0b4edec4bbae1a79ce1fd9a24cd25cda))
* **files:** Files section on the app Configuration tab ([863de93](https://github.com/glincker/levelrail/commit/863de938153abdc2d58212da40ab13c0a5ff5b2f))
* **files:** inline config files written into the container before start ([816518c](https://github.com/glincker/levelrail/commit/816518cc99fb2b115e45846e292f946e85bb9ec5))
* **firewall:** list published UDP ports in the host firewall view ([5a09739](https://github.com/glincker/levelrail/commit/5a09739d57a8eec5f9964c731fcd3e78515e148d))
* **heartbeat:** off-host dead-man heartbeat with settings card and docs ([01facab](https://github.com/glincker/levelrail/commit/01facabb65013e4f1aac830a0cfb039a980ccf5a))
* **iac:** declare the Postgres connection pooler on databases ([25be3cb](https://github.com/glincker/levelrail/commit/25be3cb4e195324f8cbccd3442cabe5e0755a5c1))
* **iac:** stacks declare published ports and run-to-completion restart ([01ae110](https://github.com/glincker/levelrail/commit/01ae1108e7a0752ddb172ce1129dd9337e62a503))
* **import:** import k8s command, API route, client and docs ([4784a7f](https://github.com/glincker/levelrail/commit/4784a7f679d6ea49c6c5f9bb7a50ad0da95007f7))
* **jobs:** run-to-completion one-shot jobs with completions and backoff ([3bfb57f](https://github.com/glincker/levelrail/commit/3bfb57fe2a0b9b2b0a6d08c61952eb5daab8532c))
* **k8simport:** map Kubernetes manifests to stack documents with a findings report ([ba27ba0](https://github.com/glincker/levelrail/commit/ba27ba084bd81e9df7d1e0c67a1a51ee3906fde7))
* **labels:** labels on apps, databases, stacks and nodes with selector filtering ([df4426b](https://github.com/glincker/levelrail/commit/df4426b664e0816f1c518c9399d96f7f769c198c))
* **mcp:** deploy_app can wait for the outcome and diagnose failures ([9304dfe](https://github.com/glincker/levelrail/commit/9304dfe081a7135ee59f2014bd9b4922a7058ba2))
* **mcp:** deploy_template installs a catalog template from an agent ([0086a04](https://github.com/glincker/levelrail/commit/0086a04b58870648cd3ba2383cb62047bde35b23))
* **mcp:** failed deploy waits return a compact redacted diagnosis ([c43dc05](https://github.com/glincker/levelrail/commit/c43dc0585cbe891b60aa7a90bf0ab3691b73922c))
* **mcp:** stack tools and graduation tests for secrets and lease contention ([47a91cb](https://github.com/glincker/levelrail/commit/47a91cb43ecc4a54f753617ca32846629458f139))
* **prcmd:** add /levelrail help for users with write access ([cefec8f](https://github.com/glincker/levelrail/commit/cefec8febb9b272e880f590149b22682fc7844c3))
* **prcmd:** audit every refused pull request comment command ([deeaa90](https://github.com/glincker/levelrail/commit/deeaa909dc910fb7dcdcb1aeab78fa87698a6410))
* **prcmd:** ignore oversized pull request comments before parsing ([d5199bc](https://github.com/glincker/levelrail/commit/d5199bc5dd12a35378e2cfeeab3c47f02dba3979))
* **reconcile:** publish UDP ports directly on the host ([6ebe08a](https://github.com/glincker/levelrail/commit/6ebe08a16f520a1bfdf592706942c3c247a31994))
* **recovery:** plan and run whole-server data recovery from backups ([5bd4251](https://github.com/glincker/levelrail/commit/5bd42511850c03b1c67fef7a4bcac17982a38c10))
* **rollout:** rolling deploys replace replicas in max_surge waves ([ec2020b](https://github.com/glincker/levelrail/commit/ec2020b021239e690b8798da74e4b5444d1bccfa))
* **rollout:** rollout waves API and CLI, min_available blocks disruption ([6407163](https://github.com/glincker/levelrail/commit/640716317b2e0be522f6bccdb3978c054f4aa125))
* **shell:** link the sidebar version to update settings ([9e5d3f4](https://github.com/glincker/levelrail/commit/9e5d3f43fb5ff635cb25ea87bda977d0b9f0f530))
* show backup local root and add read-only doctor disk report ([225a1f4](https://github.com/glincker/levelrail/commit/225a1f4a6fa109521afaaf54487a5cf808346429))
* show backup local root in the target form and document doctor disk ([609a579](https://github.com/glincker/levelrail/commit/609a579a87b12a940e7cdeaa8c1e287bb43ced78))
* **store:** log app changes beside every app write, with backfill ([9b37d6c](https://github.com/glincker/levelrail/commit/9b37d6c4809e4f6de2bbbe5658e11f9d301cbfad))
* **store:** resource change log with versions, CAS and compaction ([b720848](https://github.com/glincker/levelrail/commit/b7208481c058852dc4ef0a75c709c8ffd1a770cd))
* **templates:** add ArchiveBox web archiver template ([b7a24fb](https://github.com/glincker/levelrail/commit/b7a24fb39942e57a93a546dac9602079734f6d4c))
* **templates:** add Backrest restic backup web UI ([0a8e17c](https://github.com/glincker/levelrail/commit/0a8e17ca3f9047baa0361c090ac1a9224112692b))
* **templates:** add Crawl4AI crawler API template ([0291441](https://github.com/glincker/levelrail/commit/0291441a9b461fda120e727db455d3ddb7f50e70))
* **templates:** add Open Notebook research template ([da57500](https://github.com/glincker/levelrail/commit/da57500857fcdc9ae6b7152086c5aec121ac13b6))
* **templates:** apply guarded template upgrades with auto rollback ([4584087](https://github.com/glincker/levelrail/commit/4584087fb5d9789bd766fbe296477afdd8e1f67c))
* **templates:** keep access details on the app page and in the wizard ([847136b](https://github.com/glincker/levelrail/commit/847136b119869607f5aee5bdac9c364cda7ea7fc))
* **templates:** mark smoke-tested templates as verified in API and CLI ([3f503bb](https://github.com/glincker/levelrail/commit/3f503bb522c2909545af7e487d06554a2d1466d5))
* **templates:** open a template deploy page from /templates?deploy=&lt;id&gt; ([eb3fbe3](https://github.com/glincker/levelrail/commit/eb3fbe374cfed672b4f8c9cf4cfccee58ad44bc9))
* **templates:** plan guarded template upgrades with risk and blockers ([c386d3c](https://github.com/glincker/levelrail/commit/c386d3c0b579c03f7e9376aa7d8d4e97dcff25bd))
* **templates:** show address, logins and notes after a template deploy ([8ad6963](https://github.com/glincker/levelrail/commit/8ad6963d495c7849923b3feec26e19e361064954))
* **templates:** Verified badge and Verified only filter in the dashboard ([8eecf51](https://github.com/glincker/levelrail/commit/8eecf5158ba55f31bbc7e432a9c9cefaebcb0b2c))
* **ui:** confirm app Restart and Stop before running ([b759fd8](https://github.com/glincker/levelrail/commit/b759fd814b5aecb5f91fe27e3ea5d7aefcfbd11e))
* **ui:** follow Restart and Stop until the app is really back ([f130bfa](https://github.com/glincker/levelrail/commit/f130bfac9eb5d8402abea32b0928376c3724834a))
* v0.8.9 UDP ports, partial PUT, CI OIDC providers, Access details ([e163305](https://github.com/glincker/levelrail/commit/e163305382ba8c01437e517f41ba9e38438b728d))
* **volumes:** browse, download, upload and delete single volume files ([90ced49](https://github.com/glincker/levelrail/commit/90ced490c3725cbbc967990c1668522c050c6c6d))
* **web:** agent silence URL on the heartbeat card ([c9777b9](https://github.com/glincker/levelrail/commit/c9777b9a19af73d7a72e5950c76fedff393cc415))
* **web:** browse, upload, download and delete files on an app volume ([1419e94](https://github.com/glincker/levelrail/commit/1419e948ce7dbb338970c42e5de3d9fa76ac2ae3))
* **web:** choose GitHub, GitLab or CircleCI when trusting a CI pipeline ([81d5352](https://github.com/glincker/levelrail/commit/81d5352759f345bf923cab522d079ce4ed41b43b))
* **web:** CI gate card on the Source tab and docs ([a1ea0af](https://github.com/glincker/levelrail/commit/a1ea0afb4d8e36e24fbd7175087f4c8381433a64))
* **web:** connection pooler card on the database page ([659b504](https://github.com/glincker/levelrail/commit/659b504b83218fe193274210ea3dd94c18bb2127))
* **web:** container port step in domain stepper, stepper in first run, palette entries ([bd8da31](https://github.com/glincker/levelrail/commit/bd8da31b1151b098f6d5790e426fcf1a38869c2f))
* **web:** deploy progress shows rollout waves and replica counts ([e5a852a](https://github.com/glincker/levelrail/commit/e5a852ab6a8a6799b4561ccc64fe62d68b1d5a71))
* **web:** edit UDP and TCP published ports in the app port editor ([3690f0c](https://github.com/glincker/levelrail/commit/3690f0c476cf680d55d99cd5966a05695b07b107))
* **web:** explain published port deploy errors with a fix hint ([1be4c72](https://github.com/glincker/levelrail/commit/1be4c7257c54c2f287e527702eb61cb232ec26e9))
* **web:** first app always shows an openable address and failure reason ([6c4ffb2](https://github.com/glincker/levelrail/commit/6c4ffb2b27002b0a576f2d1003641dd39ecc5720))
* **web:** label chips with edit on app and database pages, label filter on lists ([82c0dc6](https://github.com/glincker/levelrail/commit/82c0dc6d38c53b1232d284b2a0cee57a331d3a1d))
* **web:** one next action on the empty dashboard ([1df51cf](https://github.com/glincker/levelrail/commit/1df51cfb37c169d3db2038a9b1442c836f5a74c0))
* **web:** open the first app by its direct address when HTTPS is off ([71835d6](https://github.com/glincker/levelrail/commit/71835d68dce8c4958794342b868771d3ea92463c))
* **web:** pre-deploy snapshot setting and rollback with data from deploy history ([a710beb](https://github.com/glincker/levelrail/commit/a710beb19b759df493a6186d7bb18b5b65298772))
* **web:** recovery report page under settings ([31391b3](https://github.com/glincker/levelrail/commit/31391b343879861ffe78fdbe296f35777c2329d0))
* **web:** say a first deploy can take up to two minutes ([7d782a6](https://github.com/glincker/levelrail/commit/7d782a6d608cd699cd0a697ff91de0107ec13380))
* **web:** second destination copy status on backup settings ([94eef35](https://github.com/glincker/levelrail/commit/94eef35e5f3d7122b686ad754e7a79e423068a3e))
* **web:** show template setup notes in the detail page and deploy dialog ([d43509b](https://github.com/glincker/levelrail/commit/d43509ba96f298ab710c7c2a8002eb5721d2f9ce))
* **web:** show the approving state on deploy approvals ([249cafd](https://github.com/glincker/levelrail/commit/249cafd8eb5b5306c4140e2c010e489368d31dec))
* **web:** show UDP and TCP published ports on the app network panel ([5a8c21b](https://github.com/glincker/levelrail/commit/5a8c21be00b3cc56bff4bf8adc07b1310f9139fe))
* **web:** show UDP rows in the host firewall card and port-in-use hint ([4a65c01](https://github.com/glincker/levelrail/commit/4a65c01298ce8a50f7512d742a331098bbca8340))
* **web:** stacks page gets palette search keywords and preview ([548726e](https://github.com/glincker/levelrail/commit/548726ee9dcfaf91d643f6085e6a46044a453f67))
* **web:** type published ports on apps and compose services ([6e46267](https://github.com/glincker/levelrail/commit/6e462673ef3eb28e1808705c13e566dd02a546fd))
* **web:** upgrade button with risk diff and progress on template apps ([075b464](https://github.com/glincker/levelrail/commit/075b46486c6fdbfc1b91e9d8c795bfdb3f5e4e50))


### Bug Fixes

* **agent:** keep container image identity from remote nodes ([9201f82](https://github.com/glincker/levelrail/commit/9201f82623e33d7ecd3680723483bd551558dca7))
* **agent:** stop counting a never-started remote one-shot as completed ([031746c](https://github.com/glincker/levelrail/commit/031746ca4cb81478cc75b339d4c4409f9e7f2fa3))
* **api:** block self-approval through the requester's own token ([f728b14](https://github.com/glincker/levelrail/commit/f728b1452be012313f62d8de17b5e4a004b52f74))
* **api:** cap pull request comment refusal audit rows ([880e61f](https://github.com/glincker/levelrail/commit/880e61feea395f34c06374c2ab75a14f1097284d))
* **api:** claim a deploy approval before applying it ([b454a54](https://github.com/glincker/levelrail/commit/b454a54b25a966e5d14f51ac642841cbb930d952))
* **api:** deny self-approval when a requester token is gone ([dfb6ee4](https://github.com/glincker/levelrail/commit/dfb6ee44e6806bc5176942d42d4f166ee77c64e2))
* **api:** keep omitted fields on PUT /apps instead of clearing them ([b121ecb](https://github.com/glincker/levelrail/commit/b121ecb2b7cc9df86bd5b36f2d9e20ed67972f09))
* **api:** keep PR comment refusal reasons and counts in the audit log ([278e62c](https://github.com/glincker/levelrail/commit/278e62cab932f44290adb319dce4e21b3a451825))
* **api:** reject negative resources and oversize shm on app writes ([bafdb50](https://github.com/glincker/levelrail/commit/bafdb50acbba203690f1e7a7d85de93f14e70e46))
* **api:** return a same-tag approval to pending when its apply never ran ([6d303ed](https://github.com/glincker/levelrail/commit/6d303ed657c30165cdd6dcb2bdfbc703e1cf5c31))
* **api:** stop a stack reject from failing an apply in flight ([0a6495e](https://github.com/glincker/levelrail/commit/0a6495eb46830f8b68a390c94231e845ee16b61c))
* **apps:** accept a UDP-only app with no HTTP port on create and edit ([0dd838c](https://github.com/glincker/levelrail/commit/0dd838c54fd8204dd38cdff19294f7efd3a17743))
* **apps:** keep a one-shot restart policy across health edits ([0fef1b9](https://github.com/glincker/levelrail/commit/0fef1b9127878f24cda488378382697ffbb11fc9))
* **apps:** keep and admit published ports on app create and update ([1339423](https://github.com/glincker/levelrail/commit/133942338eccc8a06aa06f1d02f73d902089de18))
* **apps:** let a portless app edit or clear its published ports ([cb08820](https://github.com/glincker/levelrail/commit/cb0882099fe87ab615d4331f4a29f3c9d6639289))
* **apps:** refuse published ports the control plane or a host port holds ([794b28a](https://github.com/glincker/levelrail/commit/794b28ad74fe5253094f437a237ff9f6fa82eb60))
* **auth:** concurrent first sign-ins now trust exactly one device ([cbd5788](https://github.com/glincker/levelrail/commit/cbd57887725411908540e1f497e1ad56f2879288))
* backup copies read and write local and node destinations ([5cdaedc](https://github.com/glincker/levelrail/commit/5cdaedc476c96b436bd9a831f436e16fd4bab518))
* build failures no longer log a doubled build prefix ([a848b33](https://github.com/glincker/levelrail/commit/a848b33b515b9c316e4e39cbb400c53cdd7e939d))
* build script works in worktrees, upgrade-note help says what it does ([62c8f5f](https://github.com/glincker/levelrail/commit/62c8f5f328083a4edd5174995cb6547d1cebe996))
* **catalog:** Authelia keeps users.yml with argon2id or added users ([3560d4c](https://github.com/glincker/levelrail/commit/3560d4c93ddeaddffff431310b69d30b1385be74))
* **catalog:** Authelia says why it stopped when hashing fails ([57164b5](https://github.com/glincker/levelrail/commit/57164b5be1d1683984f1890247dcc8df88f913c9))
* **catalog:** Authelia start fails closed without a valid admin hash ([487e8db](https://github.com/glincker/levelrail/commit/487e8db633419bea30abdd1b8cfd27fe7581719f))
* **catalog:** drop ignored compose keys from three templates ([68b3dc1](https://github.com/glincker/levelrail/commit/68b3dc13865115b8ff95a81b7bdfe5d2c05b59ee))
* **catalog:** keep the Authelia admin password off the command line ([efeb9a2](https://github.com/glincker/levelrail/commit/efeb9a2b6b3e16cfd5ca13893c8ea544249f3f4a))
* **catalog:** mosquitto and registry auth use the generated credentials ([eb4145d](https://github.com/glincker/levelrail/commit/eb4145d850fd3327cf4350538970cb3f04c3ea6c))
* **catalog:** Open Notebook API_URL from domain, licence notes, Authelia fallback ([e9914b7](https://github.com/glincker/levelrail/commit/e9914b7674be5709468a0920fe0c4349625743bf))
* **catalog:** RustDesk template refuses to start without a relay host ([9d2145b](https://github.com/glincker/levelrail/commit/9d2145be95db4a0678389802d40f4d33aaac8c0b))
* **ci:** adding a CI trust needs deploy, custom issuers need root ([e3ee537](https://github.com/glincker/levelrail/commit/e3ee537a4b1cd5462eff849bb40ec7b3fd7ce824))
* **ci:** CI token exchanges are audited and old tokens refused ([1de7eeb](https://github.com/glincker/levelrail/commit/1de7eeb41b023ef3e8c5149af21aa2a73900ff21))
* **ci:** docs-only changes no longer trigger Go tests by name suffix ([d712dee](https://github.com/glincker/levelrail/commit/d712dee63a09ce856e106b686f5824f95f82518c))
* **ci:** GitLab trusts require protected refs and environments ([0ae4d3c](https://github.com/glincker/levelrail/commit/0ae4d3c6521a2ed1e2e90ac4c3b037d283cea4b0))
* **ci:** trusts on the same path no longer collide across providers ([b6b0148](https://github.com/glincker/levelrail/commit/b6b01480341b8d1ae9fda17309e9ebcd2108b4be))
* CLI console frees the run slot before its exit frame ([acc3a5e](https://github.com/glincker/levelrail/commit/acc3a5ebc3be1913da2406409f9e935eb6de457d))
* cli dispatch and usage text cover copy, rehydrate and upgrade flags ([efcba91](https://github.com/glincker/levelrail/commit/efcba91f6e46811a28290f2d8d8a494ca147c9b7))
* **cli:** deploy cert wait ends at its window and applies to static deploys ([22acd88](https://github.com/glincker/levelrail/commit/22acd88430b415af00055914594a6a61d64084c5))
* **cli:** deploy says when the new URL's certificate is still being issued ([f18d730](https://github.com/glincker/levelrail/commit/f18d7303252d869c0ec88195a96f934dcabcf288))
* **cli:** green the CLI tests after the kubectl verbs and new commands ([f73d42a](https://github.com/glincker/levelrail/commit/f73d42a20795d8fd21d3929a00d1db97aa8bfa41))
* **cli:** harden up push check git calls and allowlist it ([3e5b804](https://github.com/glincker/levelrail/commit/3e5b804dcc94a687b68151a345ab040f0a661ac9))
* **cli:** import config refuses and quotes unsafe names in printed commands ([757f7fe](https://github.com/glincker/levelrail/commit/757f7feee28e30d7857aff41c26ecb868ef95232))
* **cli:** list heartbeat and upgrade-plan in shell completion ([ce412ae](https://github.com/glincker/levelrail/commit/ce412ae96610f8444e1e4975716fd8417df8bf95))
* **cli:** up's push check ignores repo git proxy and credential hooks ([9224628](https://github.com/glincker/levelrail/commit/92246283c364b3f4839904cbc0e9d46affa7bf11))
* close the self-approval gap and harden first run, import and compose ([f5a826b](https://github.com/glincker/levelrail/commit/f5a826bb2852d7e40b3e602076ae4bd6468720d4))
* **compose:** cap shm_size by default and count it against memory quota ([40468c4](https://github.com/glincker/levelrail/commit/40468c4524bae025bc641ed6b0fd50a4df319a78))
* **compose:** enforce project and team quotas on compose deploys ([59e2ea5](https://github.com/glincker/levelrail/commit/59e2ea5087fb163ae36859d9b20dea0e8418f254))
* **compose:** keep the 2 GiB shm cap when its env value is invalid ([88caa56](https://github.com/glincker/levelrail/commit/88caa56c218f7fd7e7c503507919205171b67339))
* **compose:** reject NaN, overflowing and zero-rounding resource limits ([9955eb5](https://github.com/glincker/levelrail/commit/9955eb5c647dce3223fdab86c46cb5f65ab58b8f))
* **compose:** warn on and ignore a malformed on-failure:N restart value ([556e436](https://github.com/glincker/levelrail/commit/556e436c6c152e75fba7aeedeaa82670a4357385))
* **console:** mask secrets and strip escapes in console output ([2478ce0](https://github.com/glincker/levelrail/commit/2478ce003c04d8c931ae2838af8aca3f65fc65fa))
* **console:** run only allowlisted API-only CLI commands ([eddeee2](https://github.com/glincker/levelrail/commit/eddeee2b60eaa047d87eb937d45cb18991e830d6))
* **console:** start the CLI in its own session with no extra fds ([6619607](https://github.com/glincker/levelrail/commit/66196070aad898910a8812c8548ed37f805d69ac))
* **database:** replace the pooler when the database password rotates ([b6b15cb](https://github.com/glincker/levelrail/commit/b6b15cb01a0c740b8adfb6f2c0a2c456d90903f7))
* **deploy-urls:** retained deploy clones no longer bind published ports ([9bb8dd9](https://github.com/glincker/levelrail/commit/9bb8dd94e2ea9f4b60ff592c8a0aa3738b2d44f5))
* **deploy:** app.yaml deploys refuse host ports the API would refuse ([9914522](https://github.com/glincker/levelrail/commit/9914522de4987ce75ebe849f19552fb046dd8783))
* **deploy:** app.yaml host_port pins get the API's holder checks ([4870709](https://github.com/glincker/levelrail/commit/4870709495c475bf081d68accaa20d7ffd89477e))
* **deploy:** keep canaries, previews and revives off published host ports ([b88325a](https://github.com/glincker/levelrail/commit/b88325ad78319f645919abea535c66fd35c803fc))
* **deploy:** report a completed one-shot service as rolled out ([6d22f18](https://github.com/glincker/levelrail/commit/6d22f18b5ae840ee57abbacfbba6ef8baf3608e8))
* **deploy:** report a deploy stuck in a crash loop as failed ([173683f](https://github.com/glincker/levelrail/commit/173683f616b35ffeb5cdd81e97936832aa9b2c9f))
* **deploy:** report a one-shot past its completion budget as failed ([2abdcab](https://github.com/glincker/levelrail/commit/2abdcabb486d765629e16d7fddec55c90e3f4a97))
* **deploy:** require-mode snapshots need a target and a failed snapshot no longer asks to proceed ([ebb00c5](https://github.com/glincker/levelrail/commit/ebb00c553b45a617581104c19a058234b2912ece))
* **deploy:** skip or refuse pre-deploy snapshots when the estimated size is over the cap before backing up ([6458b96](https://github.com/glincker/levelrail/commit/6458b96197c273307666838a1492dcc61e2c63c8))
* **deploywatch:** ignore a one-shot service that exited 0 ([e38401a](https://github.com/glincker/levelrail/commit/e38401ab961bb09f150e4fe21d147e6a9cd7db10))
* **domains:** refuse a domain on an app with no HTTP port ([8e72c92](https://github.com/glincker/levelrail/commit/8e72c9221da0a69455d1c692c88fa3105415d47a))
* **exec:** wait for a restarting app instead of failing at once ([e69fe4a](https://github.com/glincker/levelrail/commit/e69fe4ab4823f17362be048a2ef9426c96e1bef2))
* green CI lint, fan-in budgets and the editor exec allowlist ([8c0d67f](https://github.com/glincker/levelrail/commit/8c0d67fde330cad2cba13718108f7d524dd63434))
* **import:** import config emits a file apps create accepts ([b6bb144](https://github.com/glincker/levelrail/commit/b6bb1448835e5279f71af5660c5d590c5d2dc3c5))
* installer token gate no longer relies on a guessed cloud-init variable ([c038d39](https://github.com/glincker/levelrail/commit/c038d399fbc29c57b2cb8ed650346b2382cff345))
* **jobs:** name the group's services when jobs run targets an app group ([f799561](https://github.com/glincker/levelrail/commit/f799561024610c507643fc5d0d5941af88646c44))
* label at top level in the command tree, pooler flags in help, refresh schema and doctor count ([6cef254](https://github.com/glincker/levelrail/commit/6cef254f5fd5c5e09310249c9204b3dc1c37b330))
* **mcp:** app tool output no longer fails on a null env ([715ed1a](https://github.com/glincker/levelrail/commit/715ed1ac88556cc33c3e199f60c0189e536a0927))
* **mcp:** deploy_app wait follows the deploy it started ([ca040c9](https://github.com/glincker/levelrail/commit/ca040c93c6736dc6c136dfeb8a6c0602da3a90f4))
* **ports:** close published port holes and dial the tcp binding ([22226c1](https://github.com/glincker/levelrail/commit/22226c196c0060dbcace5a40af2d8312476338e7))
* **ports:** proxy and probes dial the service port, not the first binding ([8cad70d](https://github.com/glincker/levelrail/commit/8cad70d5093fa820a9da84395b7c9c45431d71fe))
* **ports:** reserve the mesh's configured WireGuard port ([ca37316](https://github.com/glincker/levelrail/commit/ca37316471ac9f207fc29f5ae82b2f44bd939903))
* **publish-lock:** publishing a held build rechecks its host ports ([5406ac6](https://github.com/glincker/levelrail/commit/5406ac66017ee60cc936f009af21a81524cb20a0))
* PUT app counts Unicode-folded keys as sent ([0a24bb0](https://github.com/glincker/levelrail/commit/0a24bb012031ce78f1cb01f0a7b8267b7b1792b3))
* **quota:** count /dev/shm of apps without a memory limit in usage ([e04797a](https://github.com/glincker/levelrail/commit/e04797a1e936f420c96f51c72de348f01da04bcf))
* **reconcile:** exited port-less service no longer reports Ready ([4644fe1](https://github.com/glincker/levelrail/commit/4644fe12e058c3c5a06aa1bbe2a4578034c68600))
* **reconcile:** honor depends_on service_completed_successfully ([b853c41](https://github.com/glincker/levelrail/commit/b853c417e8a3890fe9119bfa0daca9b6a9d04b30))
* **reconcile:** judge a completed dependency by its current release only ([ed55ad6](https://github.com/glincker/levelrail/commit/ed55ad6a33487a097b814e96437d4349a2a8eb0a))
* **reconcile:** keep a worker crash restart from failing its deploy ([f32f6ae](https://github.com/glincker/levelrail/commit/f32f6aec3278ef015436346f3b4e491a1933858d))
* **reconcile:** let a long one-shot finish instead of killing it ([47ae3c7](https://github.com/glincker/levelrail/commit/47ae3c71998325a5f731b7d824cc5d31572df4fa))
* **reconcile:** stop counting a never-started one-shot as completed ([1ea59f5](https://github.com/glincker/levelrail/commit/1ea59f5e9f614c09d087d163d92d320a5f4ed34a))
* **reconcile:** stop rerunning a one-shot service that exited 0 ([b1a9356](https://github.com/glincker/levelrail/commit/b1a9356dd82f26676fa8e8d497a7a520fc41f4b3))
* restore, verify, download and delete work on local and node backup targets ([02656cd](https://github.com/glincker/levelrail/commit/02656cddfe8df08afdd6fe930f65fddc2f039076))
* **spec:** keep run-to-completion on app.yaml and compose build deploys ([cc46fbd](https://github.com/glincker/levelrail/commit/cc46fbd6d705e53c7b5f8ed33ddc52af3cef21a7))
* **stacks:** accept a UDP-only app with no HTTP port ([7eb7531](https://github.com/glincker/levelrail/commit/7eb753165e55add919d242eca0dafd8bab204a03))
* trim MCP tool descriptions back under the token budget and register stacks toolset ([b637ab0](https://github.com/glincker/levelrail/commit/b637ab0896d4170a8fe117461244c28557e303c7))
* **ui:** restart no longer reports a false failure while recovering ([7877ba7](https://github.com/glincker/levelrail/commit/7877ba70fad7b3c4e2567474aa426ab93d541915))
* unset GIT_* env in pre-push so Go tests see a clean git context ([ecfaa0f](https://github.com/glincker/levelrail/commit/ecfaa0f968252015a5e2664ed3f2acd9b214daaa))
* upgrade help lists --dry-run, shutdown test tolerates config pushes ([2bc5eff](https://github.com/glincker/levelrail/commit/2bc5eff01b3cc189fddcc415e7997b882394426e))
* **upgrade:** dry-run shows schema move and rollback, emergency-token prints the API URL ([57d8253](https://github.com/glincker/levelrail/commit/57d8253b5117bbe9ed7d15ceafd74096f13a5aaf))
* v2 routes visible to route guards, one-shot job ref authz, rehydrate 500 handling ([ab05fb5](https://github.com/glincker/levelrail/commit/ab05fb51eb60232070ea5e4069b7d9c26e173850))
* **volumes:** require read:sensitive for file edits and audit real outcomes ([10befe3](https://github.com/glincker/levelrail/commit/10befe3f874e7bd0d120f8b9a89ecf2e99af1e3f))
* **web:** 44px tap targets for first-run secondary links on phones ([3f0451a](https://github.com/glincker/levelrail/commit/3f0451a9234ff92c8fde7bb6d94b85e334d85cc1))
* **web:** 44px tap targets on phones for first-app and confirm buttons ([8fefeeb](https://github.com/glincker/levelrail/commit/8fefeeb2f62e0c1367b354549340c71af2c312ec))
* **web:** compact first-run path cards on narrow screens ([d05350c](https://github.com/glincker/levelrail/commit/d05350c0884e35d0d1cc8618bf0272139868666c))
* **web:** firewall rows keep bind and state together, loopback reads Local only ([fcd570e](https://github.com/glincker/levelrail/commit/fcd570e7b135c4d24dce1220dd2f5ea6a88c5804))
* **web:** first app live state states its status once ([acf2f0c](https://github.com/glincker/levelrail/commit/acf2f0cd6f170e3af43dbd7f64cf4965ac43a3d2))
* **web:** focus Cancel first and make Stop confirm solid destructive ([ea78aba](https://github.com/glincker/levelrail/commit/ea78abaa64cce661c0c398c71875e0751bd010c9))
* **web:** hide the published ports hint while its error shows ([f4184fb](https://github.com/glincker/levelrail/commit/f4184fb2c9af0eb69c59e9ab085c7c10f899429a))
* **web:** keep a link's hash across the sign-in redirect ([4fe904f](https://github.com/glincker/levelrail/commit/4fe904f6d29184f7edb189ed93979b3b8fdc5283))
* **web:** keep the assistant button clear of page actions on phones ([4d41269](https://github.com/glincker/levelrail/commit/4d41269c088731ee5c567b22c24f3be4c8324348))
* **web:** live title and real scheme on the first-app screen ([2fbb728](https://github.com/glincker/levelrail/commit/2fbb728247e76ffddaadb8623981522cb77a4854))
* **web:** map authelia and rsshub marks, list five known-missing logos ([0c4be3f](https://github.com/glincker/levelrail/commit/0c4be3f666ca1b34f24bbd265fa5bb2790a8b23b))
* **web:** map RustDesk mark and list Radicale as known-missing ([c4954e5](https://github.com/glincker/levelrail/commit/c4954e5c88ec9bd3ea399cbc0618ff1cbe7eb69f))
* **web:** mount rollback-with-data dialog on demand, list gatus as missing logo ([b70b5df](https://github.com/glincker/levelrail/commit/b70b5df53fbe7367c7609cff8b684adfdbe7fde5))
* **web:** one compact HTTPS prompt in the first-app flow ([4be8a97](https://github.com/glincker/levelrail/commit/4be8a97e31158bcc73fe97859cb4d0ca8a23ce45))
* **web:** one compact HTTPS prompt on first run ([ee87213](https://github.com/glincker/levelrail/commit/ee87213063cfd953ac06ecccde926f31e3eeb8a8))
* **web:** one HTTPS prompt on the first-app card and no no-op shortcut ([d1557e6](https://github.com/glincker/levelrail/commit/d1557e67dde6ac7a63efd7c2381c4b36c7d3e29e))
* **web:** only link https release notes from the update strip ([1bd0acd](https://github.com/glincker/levelrail/commit/1bd0acd5e85b84b527ad918789abb1663db95cf7))
* **web:** published port chips carry the container mapping inside ([7b62acd](https://github.com/glincker/levelrail/commit/7b62acdc5badc27720965bbf8c329fb36a0baa37))
* **web:** show a crash-looping first deploy as failed ([9903725](https://github.com/glincker/levelrail/commit/990372501e99fda6e71dc710614f083a22e2d7b2))
* **web:** show one open action for a live first app ([f96bbc5](https://github.com/glincker/levelrail/commit/f96bbc5eb9f5682ca6d4349fc953385b0c3e0c9e))
* **web:** show server deploy outcome on deploy history rows ([68cd270](https://github.com/glincker/levelrail/commit/68cd270e64e2938e4f5677f9c4b88e1ea570288c))
* **web:** sign-in keeps deploy links and the first-run setup token ([6b672cf](https://github.com/glincker/levelrail/commit/6b672cfb75a5ccf9a980c6f12f876cb920476094))
* **web:** trust the server deploy outcome for crash-looping apps ([e7a27a1](https://github.com/glincker/levelrail/commit/e7a27a1b010ab6f12f74ecb7f89ebf4ce61588d5))
* **web:** wrap long notes and tokens in the template result dialog ([387c9f9](https://github.com/glincker/levelrail/commit/387c9f96b9cd60bb93edea8b5b1120497339aade))


### Performance

* **api:** take the host port lock only for deploys that claim one ([716a251](https://github.com/glincker/levelrail/commit/716a2514ab58f80fd729aa30ac10fc6a9576f052))
* let parallel agents lint at once with a shared cache and bounded lock wait ([04af603](https://github.com/glincker/levelrail/commit/04af60387a846d44721812f944153f0fc8f5ddca))
* **mcp:** slim compact tool schemas, free about 1.5k tokens ([1855bea](https://github.com/glincker/levelrail/commit/1855bea9a44d915afc2d799691429f898a820de8))


### Documentation

* add deploy and debug from an AI agent flows to MCP recipes ([eed5305](https://github.com/glincker/levelrail/commit/eed5305c69d031b8105110c6500ac38e791fe511))
* **adr:** plan UDP ports, then gated NET_ADMIN and sysctls ([3bc187c](https://github.com/glincker/levelrail/commit/3bc187c0393c8dfcff4cdaf72e0df15b1608ec81))
* **adr:** propose promote from pull request comments ([e17647e](https://github.com/glincker/levelrail/commit/e17647e131f0f1f8b90d73aab0f8ab9f58f1ad35))
* **adr:** require resolved-human self-approval check for PR promote ([40287c0](https://github.com/glincker/levelrail/commit/40287c0cdb081137bae86dc942cc77d2cc13939e))
* **api:** regenerate the API reference with rehydrate routes ([0e203f8](https://github.com/glincker/levelrail/commit/0e203f88e6746ad9f5f5e7930ee9ad3a9bbfcb2d))
* **api:** regenerate the API reference with v2 and tunnel routes ([58e0c6c](https://github.com/glincker/levelrail/commit/58e0c6cee4c01b6ce39200d955ed299e30c221e0))
* **backup:** document copy verification, manifest sidecar and local targets ([f55b59a](https://github.com/glincker/levelrail/commit/f55b59ab5d1a3ffefe8fc69c5781798af04b3414))
* **catalog:** mark seven new templates verified ([db53b46](https://github.com/glincker/levelrail/commit/db53b46cc22aa34038d3bba5126d79b320cb0a90))
* **ci:** deploy from GitLab CI and CircleCI with OIDC, no stored token ([856c015](https://github.com/glincker/levelrail/commit/856c015432ae598578afbfb4f43eaf5b589e6cba))
* **ci:** GitLab safe defaults, audit entries and downgrading ([57ccb0c](https://github.com/glincker/levelrail/commit/57ccb0c70906ad3ada779836d05643c3fa182931))
* **ci:** tested pipeline files for GitHub OIDC, GitLab and CircleCI ([d625495](https://github.com/glincker/levelrail/commit/d6254950b75ac0af1b2ee4639a3219863a5451ec))
* **compose:** document run-to-completion restart and completed depends_on ([e399a51](https://github.com/glincker/levelrail/commit/e399a51d91420e6d77b2d078e8ea0add205b4b6e))
* **compose:** document shm_size and platform hardening keys ([58e2eca](https://github.com/glincker/levelrail/commit/58e2eca8cd7dc0fa3e60516233b28fbf21154e49))
* **compose:** document UDP published ports and what is not yet supported ([e93a5ad](https://github.com/glincker/levelrail/commit/e93a5ad90980b6e6f55a31fdf64ea5e02fba26f7))
* **compose:** fix UDP ports page link and DNS example ([f519c7e](https://github.com/glincker/levelrail/commit/f519c7e3e13af158c7444513c31724639bd014ec))
* **console:** add CLI console page and list both beta features in status ([523e8c1](https://github.com/glincker/levelrail/commit/523e8c1a32caeb962f4032c145376eae523dd6dd))
* **console:** document the allowlist, drift tests and per-mode limits ([836d37e](https://github.com/glincker/levelrail/commit/836d37ec7b505dcee2012a04e50b296af011fdf4))
* **databases:** explain the Postgres pooler, pooled and direct URLs ([76a7350](https://github.com/glincker/levelrail/commit/76a7350118711dce36886868134724ea838ec644))
* deploy_template tool, PUT keep semantics and template Access details ([f2db211](https://github.com/glincker/levelrail/commit/f2db2119f24d629c5d49f91d274db782f35284a1))
* **deploy:** add the pre-deploy database snapshot guide ([86bef24](https://github.com/glincker/levelrail/commit/86bef240fe9cd192d2163d3e57bf23beacd3d808))
* **deploy:** describe rolling back with data from the dashboard ([cf8a043](https://github.com/glincker/levelrail/commit/cf8a043bb040f8ca0f80965432db38cbb5f6b5fa))
* describe the template description field for authors ([6cfeb36](https://github.com/glincker/levelrail/commit/6cfeb36d1157d172da7c127b939e17fce95b3929))
* explain previous-release hold and rollback pins ([b92be07](https://github.com/glincker/levelrail/commit/b92be07a9fd03ac0a127202344b8bf33297cdbab))
* explain retained deploy containers and when they stop ([5780b0e](https://github.com/glincker/levelrail/commit/5780b0e921944d640fc8799f9f6e466bd056b79b))
* kubectl style CLI verb mapping ([3e68761](https://github.com/glincker/levelrail/commit/3e68761993cadb4b0c3528d72f037af8e92d6774))
* **labels:** labels and namespaces guide ([c40d4f3](https://github.com/glincker/levelrail/commit/c40d4f3b6a024403904b36215e1968b0f49b0d8a))
* note that chat approvals trust the channel, not a person ([0bde83b](https://github.com/glincker/levelrail/commit/0bde83b67fa4df049943933b793d95b2efe3a96a))
* **recovery:** whole-server recovery guide ([3fbb5ef](https://github.com/glincker/levelrail/commit/3fbb5ef236c7062fe28921e0e2af334842844813))
* refresh the MCP tool surface numbers ([55fb6ad](https://github.com/glincker/levelrail/commit/55fb6ade6c85ed2a3ca1f0088c6d8cb8d3b8424f))
* self-hosted guide no longer says autoscaling is missing ([aee69c4](https://github.com/glincker/levelrail/commit/aee69c404cdf28d024a6206c276cbf6fea453a9e))
* **setup:** show the setup link with the token in the hash ([8c01eeb](https://github.com/glincker/levelrail/commit/8c01eeb841dc6c43e11da0c46e256b0120b25fb9))
* **stacks:** published ports and restart in app documents ([c5acde9](https://github.com/glincker/levelrail/commit/c5acde9e8c994d5d833944a7aada97125df77325))
* **udp:** examples verified by running them ([54dcf05](https://github.com/glincker/levelrail/commit/54dcf05698ffac1b61dc97efa1fd294ce9257454))
* **volumes:** add the volume files guide and env limits ([cb16fbe](https://github.com/glincker/levelrail/commit/cb16fbeb3fd078baf8b760b65a70d542469ed9ef))

## [0.8.6](https://github.com/glincker/levelrail/compare/v0.8.5...v0.8.6) (2026-10-27)


### Features

* **web:** show failure class and copyable error excerpt on deploys ([4ceea67](https://github.com/glincker/levelrail/commit/4ceea6715d3ce7ac75d33005477e3540863316b2))


### Bug Fixes

* **agent:** keep container creation time from remote nodes ([c1cc5d1](https://github.com/glincker/levelrail/commit/c1cc5d17a7c408d98e5055558e1e9a10224a9ad6))
* **cli:** clearer errors for up without git and a non-numeric match ([61fff3b](https://github.com/glincker/levelrail/commit/61fff3b3dc7cbe04f19410639c33ebd9a6ba3191))
* **cli:** deploy exits right after the summary ([94f3bef](https://github.com/glincker/levelrail/commit/94f3befa69eec874f870bdc264718fe36d83a5c6))
* **deploy:** a serving release keeps its drain after a restart ([834a465](https://github.com/glincker/levelrail/commit/834a465b9a5d7bb7eac8bd38d12f93114aa49eb3))
* **deploy:** classify failed build steps correctly and link full docs URLs ([c6c8158](https://github.com/glincker/levelrail/commit/c6c8158d0ff691cd19a111a33d1ac4b87c94aae9))
* **deploy:** overlapping deploys no longer cut a release mid-drain ([11213b4](https://github.com/glincker/levelrail/commit/11213b4dc7431229c85576636b9f3615d37ef240))
* **deploy:** rollback no longer leaves older releases running ([846fee4](https://github.com/glincker/levelrail/commit/846fee47398ee010fc701878830452a1899035b1))
* **deploy:** show why a build failed, stop claiming services run early ([cb58273](https://github.com/glincker/levelrail/commit/cb582736da6f4df1bca2519c5f7b6cbff383adf4))
* **install:** keep the setup token out of cloud-init and CI logs ([9fef9a0](https://github.com/glincker/levelrail/commit/9fef9a0c4f12f0b6c193ddd6c16679806457fe5c))
* **install:** one copy-pasteable CLI login sequence after install ([a27f396](https://github.com/glincker/levelrail/commit/a27f3962913ed0b548e1f7447597970aba32919b))
* **podman:** a zero OIDC retry interval no longer spins ([f7b25a9](https://github.com/glincker/levelrail/commit/f7b25a9c1493dbefa7a622096c174961cfbd75cf))
* **podman:** OIDC endpoint waits for the bridge instead of failing to bind ([a0c4425](https://github.com/glincker/levelrail/commit/a0c4425c9a6d8d2424784422d4c0803db71ff493))
* **reconcile:** drain each release from when traffic left it ([c73a286](https://github.com/glincker/levelrail/commit/c73a286dbfa7742d0e8d9687c52ed86bc3891078))
* **reconcile:** drain replicas removed by a scale-down ([4dab2bd](https://github.com/glincker/levelrail/commit/4dab2bd103dbf35167ec608ae758c0acee10eba8))
* **security:** keep the first-run setup token out of the service log ([9fd4616](https://github.com/glincker/levelrail/commit/9fd4616c5aa9f99b554a1cf1f8455a4ac3d417ea))
* **security:** strip terminal control codes from build errors ([4513331](https://github.com/glincker/levelrail/commit/4513331873035723f97bffafd84f606f61e85b74))
* stability fixes from real-host QA on Docker and Podman ([40648b1](https://github.com/glincker/levelrail/commit/40648b17db278ccc771c1a5c86db3af35f490be9))


### Documentation

* **install:** setup-token command that works on the server ([fe0be5f](https://github.com/glincker/levelrail/commit/fe0be5f483e286ce92704f010e01634a07bc6292))

## [0.8.5](https://github.com/glincker/levelrail/compare/v0.8.4...v0.8.5) (2026-10-26)


### Features

* safer rollbacks, hosted imports, Podman and multi-node fixes ([#1387](https://github.com/glincker/levelrail/issues/1387)) ([9c7a032](https://github.com/glincker/levelrail/commit/9c7a0323ba0e8850f97ace35b4d3da93f858791b))
* stacks and GitOps, test speed, multi-node fixes (v0.8.6, in progress) ([b966071](https://github.com/glincker/levelrail/commit/b96607141b217db2e237616012f0cb65baf9dcef))
* v0.8.6 stacks and GitOps, assets, concurrent reconcile, catalog hardening ([20bd36a](https://github.com/glincker/levelrail/commit/20bd36ad2dd141f7d29dca9ee7734b7c5431478c))


### Bug Fixes

* CI fan-in, keyed timeout test and first-load bundle ([6b902db](https://github.com/glincker/levelrail/commit/6b902dbb0718dd2961bf5c1fc7f2e8dd3b2e1231))
* keep the ui-kit chunk inside its bundle budget ([78e4dde](https://github.com/glincker/levelrail/commit/78e4ddea1651a7065a1efd75779ea124de064bc0))

## [0.8.4](https://github.com/glincker/levelrail/compare/v0.8.3...v0.8.4) (2026-10-24)


### Features

* cleanup center, security settings, safer enrollment and faster CI ([#1376](https://github.com/glincker/levelrail/issues/1376)) ([7ee64bf](https://github.com/glincker/levelrail/commit/7ee64bf050acf5f8a31f238e43aca3d998347992))

## [0.8.3](https://github.com/glincker/levelrail/compare/v0.8.2...v0.8.3) (2026-10-23)


### Features

* email failover, spend caps, traffic export and ingress rate limits ([#1363](https://github.com/glincker/levelrail/issues/1363)) ([11f20b0](https://github.com/glincker/levelrail/commit/11f20b00f626eca91b0bc1cca3bac47770c235db))

## [0.8.2](https://github.com/glincker/levelrail/compare/v0.8.1...v0.8.2) (2026-10-22)


### Bug Fixes

* the release image build copies install-cli.ps1 so the web stage builds ([#1346](https://github.com/glincker/levelrail/issues/1346)) ([dc8d0f4](https://github.com/glincker/levelrail/commit/dc8d0f429c473c6650ccc021f2a9dcf5e6554a4c))

## [0.8.1](https://github.com/glincker/levelrail/compare/v0.8.0...v0.8.1) (2026-10-22)


### Features

* Functions, migration agent, cloud readiness and a safer database flow ([#1327](https://github.com/glincker/levelrail/issues/1327)) ([1ae9020](https://github.com/glincker/levelrail/commit/1ae9020f889c3a831c310e166c7b3daca65b72ff))
* group deploy timeline, builds and cost explorer under tabbed sidebar entries ([1ae9020](https://github.com/glincker/levelrail/commit/1ae9020f889c3a831c310e166c7b3daca65b72ff))


### Documentation

* note what the 0.8 release line adds on the roadmap ([#1340](https://github.com/glincker/levelrail/issues/1340)) ([864bd5f](https://github.com/glincker/levelrail/commit/864bd5f0df0969eb879e2fbc7202282f19f325cd))

## [0.8.0](https://github.com/glincker/levelrail/compare/v0.7.0...v0.8.0) (2026-10-21)


### Features

* 0.8 with inbox, upgrade recovery, secret rotation and zone spread ([#1316](https://github.com/glincker/levelrail/issues/1316)) ([fec2538](https://github.com/glincker/levelrail/commit/fec2538615e5bdcb25169ccf852afb6a03140d64))


### Bug Fixes

* build the CLI for Windows again by splitting the unix-only inode call ([#1325](https://github.com/glincker/levelrail/issues/1325)) ([92c1bae](https://github.com/glincker/levelrail/commit/92c1baeb1b84a9bd7c39bfafc7753b699c83d6fb))

## [0.7.0](https://github.com/glincker/levelrail/compare/v0.6.0...v0.7.0) (2026-10-20)


### Features

* release 0.13 with safer defaults, a plugin marketplace and one search across everything ([#1291](https://github.com/glincker/levelrail/issues/1291)) ([8bfd8c7](https://github.com/glincker/levelrail/commit/8bfd8c7b22747a8a0fc007194c9b1ce9aa4f558f))
* release 0.14 with easier migration, one-command deploys, git push deploys and stronger SSO ([#1294](https://github.com/glincker/levelrail/issues/1294)) ([6a2bafe](https://github.com/glincker/levelrail/commit/6a2bafe173ca88222c11d2b943f4b18a55d268aa))


### Bug Fixes

* **ci:** get main green again after 0.14 ([#1297](https://github.com/glincker/levelrail/issues/1297)) ([5215583](https://github.com/glincker/levelrail/commit/5215583099e1885262a5217f491ce44bc6c8d268))

## [0.6.0](https://github.com/glincker/levelrail/compare/v0.5.1...v0.6.0) (2026-10-17)


### Features

* add container and registry files for levelrail-mcp ([#1251](https://github.com/glincker/levelrail/issues/1251)) ([97b62b9](https://github.com/glincker/levelrail/commit/97b62b9d5c3232c2cdbae32f51a54c913c2848ec))
* CPU models, pipeline artifacts and triggers, maintenance alert silencing and AI providers ([#1256](https://github.com/glincker/levelrail/issues/1256)) ([6801959](https://github.com/glincker/levelrail/commit/68019590a34c04b6d05ecc0a55313e3505ba5713))
* **nodes:** flag nodes that must re-enroll and show why renewal fails ([#1261](https://github.com/glincker/levelrail/issues/1261)) ([d714e06](https://github.com/glincker/levelrail/commit/d714e06862bf1536d7381b388a3e84ba954fd247))
* release notes between deploys, monorepo detection, and build performance stats ([#1253](https://github.com/glincker/levelrail/issues/1253)) ([af1a9db](https://github.com/glincker/levelrail/commit/af1a9db81b4346b16dfde1a98f06bd19f7266364))
* stream pipeline artifacts through the Docker archive API ([#1259](https://github.com/glincker/levelrail/issues/1259)) ([7082779](https://github.com/glincker/levelrail/commit/70827794123316824d3da5b0cd262ed25ba447d9))


### Bug Fixes

* agents always make their own key at enrollment ([#1258](https://github.com/glincker/levelrail/issues/1258)) ([c56db13](https://github.com/glincker/levelrail/commit/c56db130a4dbe79007a8b1c8cc7533f329424e4c))
* **maintenance:** keep CPU, memory, disk and crash alerts firing ([#1260](https://github.com/glincker/levelrail/issues/1260)) ([e33c371](https://github.com/glincker/levelrail/commit/e33c3710970c6b6b142983e8681e4b5f5d9ada1a))


### Documentation

* **adr:** record scale-out roadmap and plugin architecture ([#1262](https://github.com/glincker/levelrail/issues/1262)) ([2323d3f](https://github.com/glincker/levelrail/commit/2323d3f75f35bdbeb6b8e774ca8be2206cad065d))
* correct Pages guide and stale release notes, add discovery files ([#1249](https://github.com/glincker/levelrail/issues/1249)) ([91b6b87](https://github.com/glincker/levelrail/commit/91b6b876501106965758bc3b6cd8795ca54588e2))
* redesign README as a quickstart-first front door ([#1238](https://github.com/glincker/levelrail/issues/1238)) ([1bfd126](https://github.com/glincker/levelrail/commit/1bfd12693684474bba4c6adb7e1fcb51a492e81f))

## [0.5.1](https://github.com/glincker/levelrail/compare/v0.5.0...v0.5.1) (2026-10-16)


### Documentation

* fix missing titles and descriptions, add OG cards and an SEO audit script ([#1227](https://github.com/glincker/levelrail/issues/1227)) ([ba18948](https://github.com/glincker/levelrail/commit/ba1894852f74ce57abf20d16886e25d9650f617a))

## [0.5.0](https://github.com/glincker/levelrail/compare/v0.4.0...v0.5.0) (2026-10-16)


### Features

* observability suite, Pages, and hardened git deploys ([#1223](https://github.com/glincker/levelrail/issues/1223)) ([6bfee2d](https://github.com/glincker/levelrail/commit/6bfee2dd57688d3ebc57336f7382f8175997519a))

## [0.4.0](https://github.com/glincker/levelrail/compare/v0.3.0...v0.4.0) (2026-10-15)


### Features

* 0.8 demo mode, infra canvas, deploy timeline, webhooks, secret rotation ([#1216](https://github.com/glincker/levelrail/issues/1216)) ([63adae1](https://github.com/glincker/levelrail/commit/63adae190d8d84d7493f0df3b9ab0eaccb3aca1d))
* default the dashboard theme to dark instead of following the OS ([#1211](https://github.com/glincker/levelrail/issues/1211)) ([cceb614](https://github.com/glincker/levelrail/commit/cceb614416b01d450db7bb9de29e109e71b6810e))
* marketing site moves to site/ with a Pages deploy, docs links and redirects point at docs.levelrail.com ([#1213](https://github.com/glincker/levelrail/issues/1213)) ([3bf2011](https://github.com/glincker/levelrail/commit/3bf2011a355ca7cd1069651fe2ac98ac2c00b38a))
* sleep when idle, sign-in recovery, key wrapping, deploy guardrails and a clearer Help ([#1217](https://github.com/glincker/levelrail/issues/1217)) ([125f733](https://github.com/glincker/levelrail/commit/125f733ee1e6a05d588c022d2699193e64d49502))


### Bug Fixes

* git forges dial through the SSRF guard, plus accessibility fixes and dependency bumps ([#1221](https://github.com/glincker/levelrail/issues/1221)) ([bbdfb7a](https://github.com/glincker/levelrail/commit/bbdfb7a3c560ad4bf00dd9027a106e3951231694))

## [0.3.0](https://github.com/glincker/levelrail/compare/v0.2.2...v0.3.0) (2026-10-12)


### Features

* restructure dashboard and settings sidebars, keep groups stable on navigation ([#1207](https://github.com/glincker/levelrail/issues/1207)) ([58149ec](https://github.com/glincker/levelrail/commit/58149ec0d8cd7cf0652e89166f884429348c4a01))


### Bug Fixes

* authorize resources named in request bodies and queries ([#1203](https://github.com/glincker/levelrail/issues/1203)) ([f30bb0a](https://github.com/glincker/levelrail/commit/f30bb0ac2949e363350fa990497bc68cd828235c))
* envelope-encrypt notification channel secrets ([#1201](https://github.com/glincker/levelrail/issues/1201)) ([fb8b38f](https://github.com/glincker/levelrail/commit/fb8b38f3a64a75c8983617026775007241bcd853))
* master key file outside the data dir, protect executable dirs and the configured data dir from bind mounts ([#1193](https://github.com/glincker/levelrail/issues/1193)) ([8ebf85f](https://github.com/glincker/levelrail/commit/8ebf85f5a3e754087d0eadc5456e4205778d0b9f))
* pin hosts to signed releases once a signature verifies ([#1204](https://github.com/glincker/levelrail/issues/1204)) ([ab9339a](https://github.com/glincker/levelrail/commit/ab9339a5f9f334afcf8b4534c16e342a82d8b1a8))
* remove the blue brand glow from the dashboard ([#1209](https://github.com/glincker/levelrail/issues/1209)) ([3934e87](https://github.com/glincker/levelrail/commit/3934e87a5feeb87e75fa2a9628a769bd84dd528d))
* require agent CSRs by default, keep the Docker guard rollout, loopback dashboard when fronted ([#1197](https://github.com/glincker/levelrail/issues/1197)) ([373e0d7](https://github.com/glincker/levelrail/commit/373e0d723218bd0ca44b4dd7cb68ae3eb92fc91c))
* run assistant tools as the sender with a per-turn token ([#1202](https://github.com/glincker/levelrail/issues/1202)) ([677d640](https://github.com/glincker/levelrail/commit/677d6405de75f5c9359c1aeead033b9ca7609856))
* security wave 0, authorize database refs, real client IP, body caps ([#1187](https://github.com/glincker/levelrail/issues/1187)) ([1310aa3](https://github.com/glincker/levelrail/commit/1310aa3fbb6585d86580001a5af07a022b49e9a0))
* small security hardening batch (session links, OAuth redirect, IaC export, containers, brand SVG, webhooks) ([#1200](https://github.com/glincker/levelrail/issues/1200)) ([143def8](https://github.com/glincker/levelrail/commit/143def8f18b1e9271da6f558a5e91d4df7e66a8b))


### Documentation

* advisories for the second wave of merged security fixes ([#1206](https://github.com/glincker/levelrail/issues/1206)) ([098c580](https://github.com/glincker/levelrail/commit/098c5805c667f33bbc04a7cce52e74972089feb9))
* advisory for the release signature pin ([#1208](https://github.com/glincker/levelrail/issues/1208)) ([7b95c24](https://github.com/glincker/levelrail/commit/7b95c2419af9b78d1dfa5575c1df0716bbdccbae))
* complete the Mintlify docs rebuild ([#1189](https://github.com/glincker/levelrail/issues/1189)) ([970fa25](https://github.com/glincker/levelrail/commit/970fa253cfb07650b775575180e6e8e0ca25891b))
* document APP_MASTER_KEY_FILE in the security overview and threat model ([#1194](https://github.com/glincker/levelrail/issues/1194)) ([c2fbe8b](https://github.com/glincker/levelrail/commit/c2fbe8b77f1bf0bba8e7de9aef17890ebab8a3fc))
* fix redirect loops, load logos from jsDelivr, colour the active icon ([#1199](https://github.com/glincker/levelrail/issues/1199)) ([af801af](https://github.com/glincker/levelrail/commit/af801af4af7943df635a6e81e6967cb9039e2713))
* give Phosphor icons an explicit neutral fill so they never render black ([#1198](https://github.com/glincker/levelrail/issues/1198)) ([a5ebe70](https://github.com/glincker/levelrail/commit/a5ebe709031d4233e0587586cc2a7391b3db9775))
* move the docs site from VitePress to Mintlify ([#1186](https://github.com/glincker/levelrail/issues/1186)) ([2b83371](https://github.com/glincker/levelrail/commit/2b833716cb32aff7cce84707545c769fbda09e5a))
* neutral graphite dark surfaces ([#1205](https://github.com/glincker/levelrail/issues/1205)) ([97af587](https://github.com/glincker/levelrail/commit/97af5877b812b486ba4e41223d20912e37877131))
* render landing pages on Mintlify, convert callouts, fix titles and descriptions, correct master key claim ([#1191](https://github.com/glincker/levelrail/issues/1191)) ([5c3ebff](https://github.com/glincker/levelrail/commit/5c3ebff5612e3d0bb84b6fb54a0a0faf2400e635))
* table padding, opaque navbar, theme-aware icons ([#1196](https://github.com/glincker/levelrail/issues/1196)) ([650342f](https://github.com/glincker/levelrail/commit/650342fe0bd1837449ae8860f9902dbdbcfbcbce))

## [0.2.2](https://github.com/glincker/levelrail/compare/v0.2.1...v0.2.2) (2026-10-12)


### Bug Fixes

* add the frontmatter description the docs build requires to design tokens ([#1180](https://github.com/glincker/levelrail/issues/1180)) ([46fa0ee](https://github.com/glincker/levelrail/commit/46fa0eeec8544902cd193dc706a123c27f51cea2))

## [0.2.1](https://github.com/glincker/levelrail/compare/v0.2.0...v0.2.1) (2026-10-12)


### Bug Fixes

* restore the all-features test baseline in the CLI and bound two integer conversions ([#1177](https://github.com/glincker/levelrail/issues/1177)) ([1397f84](https://github.com/glincker/levelrail/commit/1397f84714fc36be269e2cab24e77df30d0cabd4))
* updates channel resolution, Edge dead end and Cloud Run guides for launch ([#1175](https://github.com/glincker/levelrail/issues/1175)) ([8d9f783](https://github.com/glincker/levelrail/commit/8d9f7839eaeca17ec5c7e67228c754c0f4d8d340))

## [0.2.0](https://github.com/glincker/levelrail/compare/v0.2.0-beta.20...v0.2.0) (2026-10-12)


### Features

* 0.6 upgrades, dashboard v2, standalone domains, secrets v2 and reliability fixes ([#1164](https://github.com/glincker/levelrail/issues/1164)) ([0c6fd6c](https://github.com/glincker/levelrail/commit/0c6fd6c0ac4737981691c9cbc43786278108d48d))
* attribute dashboard memory to the control plane and unmanaged containers ([aafa40d](https://github.com/glincker/levelrail/commit/aafa40da963e8a4d3ced4c79d05b9cd8421c11f1))
* CLI for standalone domains and the server address ([c748d6c](https://github.com/glincker/levelrail/commit/c748d6c1d80beb34b6cdcd08273b948cf652df01))
* cost showback per app, project, environment and team ([66750ba](https://github.com/glincker/levelrail/commit/66750ba88b837c4c994c1a76a734e9af22292df0))
* coverage-first backups page, protect-all, and orphaned data reclaim ([4d51dc0](https://github.com/glincker/levelrail/commit/4d51dc08d5281bab5b3b8486ad88683d85473d0e))
* dashboard restart, dock and CLI console, forward auth, responsive pass ([f9f7e20](https://github.com/glincker/levelrail/commit/f9f7e20ca015545afd8c63976f5661746c7efa7b))
* dock as fixed overlay widget with float, bottom and side modes ([ce2f759](https://github.com/glincker/levelrail/commit/ce2f75962a2f3ae6760a465467149b36a7e89006))
* docked bottom panel hosting the AI chat with ctrl+j toggle ([4aade49](https://github.com/glincker/levelrail/commit/4aade494139703e672bdc1cfcc0195f36b601a94))
* fold the create-app repo fields into a summary once a repo is picked ([#1168](https://github.com/glincker/levelrail/issues/1168)) ([9906f44](https://github.com/glincker/levelrail/commit/9906f448af97d2edd0208b5a9ddf4d5fdd91dbea))
* Get started hub with live setup steps, server-side progress and CLI ([5b2d364](https://github.com/glincker/levelrail/commit/5b2d3640bfe8050acdd9a9d46898921a87d3d1d9))
* levelrail-cli tui, a k9s-style terminal UI for apps, deploys, logs and actions ([4499dca](https://github.com/glincker/levelrail/commit/4499dca5eb23f83d71bea34f0c8407a48fe6eef1))
* log explorer with saved queries, error signatures and log alert rules ([0b246f6](https://github.com/glincker/levelrail/commit/0b246f6e16b6034ca4c9bd4de388e477657c3b37))
* mask sensitive env everywhere, step-up reveal, one environment editor ([7b9e454](https://github.com/glincker/levelrail/commit/7b9e454980a422d36f3c3e5efbc4573899cc35ab))
* MCP prompts, resources and --print-config for levelrail-mcp ([0a2e459](https://github.com/glincker/levelrail/commit/0a2e459c6aede77a858e7cf91ab5e2ad140ceab2))
* mobile pairing API and built-in sign-in provider for the auth gate ([#1173](https://github.com/glincker/levelrail/issues/1173)) ([67c1e6e](https://github.com/glincker/levelrail/commit/67c1e6e32356df462ef25211c84cd34a21ccddcd))
* network page groups this server as a real node and mesh can be enabled from the UI and CLI ([b33140e](https://github.com/glincker/levelrail/commit/b33140ead73bd55141878a42a3c54a286d646e4e))
* one click quick actions in the web CLI console ([ba4b3a9](https://github.com/glincker/levelrail/commit/ba4b3a96fc1be171d7560a69e9063ab0186960ea))
* per-domain auth gate (forward auth) in the embedded ingress ([6061ab6](https://github.com/glincker/levelrail/commit/6061ab6e4db021dc64cea25beb3c058989707512))
* per-domain auth gate (forward auth) with header spoof stripping ([944dfc8](https://github.com/glincker/levelrail/commit/944dfc8f9c1a5e9008116c1b71706c176426f61a))
* read-only host diagnostics in the web CLI console ([26b5089](https://github.com/glincker/levelrail/commit/26b508928e22b389a5e6438b8f5df855e13c7aa9))
* redesign deploy history rows and the deploy page around the logs ([#1165](https://github.com/glincker/levelrail/issues/1165)) ([a3742d9](https://github.com/glincker/levelrail/commit/a3742d9d124312a253cf3323f41bc76fe53976d1))
* resource advisor dashboard, Optimise panel, beta settings and docs ([30c6324](https://github.com/glincker/levelrail/commit/30c632431ee2ab8cad55815a7d995669a6aea6b4))
* resource advisor engine, API, CLI and MCP tool behind a beta flag ([4b1abf8](https://github.com/glincker/levelrail/commit/4b1abf8b1bef5c2d243ac37fade6d15dc16b5d73))
* responsive pass for phone and tablet across dashboard, lists and settings ([427afe5](https://github.com/glincker/levelrail/commit/427afe5dcdca5bc264f022e0809d3424cdd389ea))
* restart the control plane from the dashboard ([aefb0e0](https://github.com/glincker/levelrail/commit/aefb0e0564093e59a2e833c5b2bccf75eec6c553))
* show the live preview image and commit subject on the app overview ([#1167](https://github.com/glincker/levelrail/issues/1167)) ([288ec96](https://github.com/glincker/levelrail/commit/288ec96e369b1893eb9083075d5e19b006a9e0ff))
* sign-in attribution footer with GLINR Studios and TheAuth marks ([d19355b](https://github.com/glincker/levelrail/commit/d19355be4e54ddfa044b8991e20afee1947c9934))
* sign-in screens and remaining charts use design tokens ([c17a766](https://github.com/glincker/levelrail/commit/c17a7660080ca020557fc210a96fd6d46cd611c4))
* single-node placement shows this server, nodes table and settings index regrouped ([41384a9](https://github.com/glincker/levelrail/commit/41384a9c1462ce3258f2d0ccb3f16e4477744a26))
* split-screen sign-in with a rotating brand showcase from the TheAuth visuals ([#1169](https://github.com/glincker/levelrail/issues/1169)) ([4e1d555](https://github.com/glincker/levelrail/commit/4e1d5552e727f47764ca8d42a4476500d7ed3048))
* standalone domains proxy to a port, address, URL, app or container ([d6deec7](https://github.com/glincker/levelrail/commit/d6deec7c95815084472c13f446f6baaad2de1f43))
* sticky dashboard header, dark elevation tokens and GLINR CSS tokens ([5573cfe](https://github.com/glincker/levelrail/commit/5573cfe81143b31817ad71d1a63a032ed76ba94f))
* suggestion-driven New app wizard with repository analysis ([f29163a](https://github.com/glincker/levelrail/commit/f29163a5f869ae139b7a654664c6360ff194dad1))
* system restart CLI command with --wait and status ([126011f](https://github.com/glincker/levelrail/commit/126011f356118030b5aca2b6fb7a7bf6161e46c5))
* triage model, certificate guardrails and resources-first dashboard home ([cb03ac2](https://github.com/glincker/levelrail/commit/cb03ac278eb806991b1abcc7c4057e914c36ed56))
* turn AI chat on from Settings, Beta features, and fix header right alignment ([00b1acf](https://github.com/glincker/levelrail/commit/00b1acf490c5ed46b72c5a971bee6e159074bfbd))
* two-mode add domain dialog, standalone rows and server address card ([7aa9c8b](https://github.com/glincker/levelrail/commit/7aa9c8bb2a375bc10941dcf4c3e53f58d418512d))
* upgrade blockers with fixes, upgrade now, scheduled and automatic upgrades ([70b677c](https://github.com/glincker/levelrail/commit/70b677c68e8476caec42a48c4356b7f9fac447ea))
* web CLI console over WebSocket, scoped to the platform CLI ([e913570](https://github.com/glincker/levelrail/commit/e9135707b5767b795a0b9307774d3b1cd64e8c55))
* web CLI console route, dock tab and beta toggle ([c555dfe](https://github.com/glincker/levelrail/commit/c555dfe72e9dc4f39b22df1c46c2d23865fb0770))


### Bug Fixes

* auth gate keeps the client query on the auth subrequest ([8036bbc](https://github.com/glincker/levelrail/commit/8036bbc9ce9072fdd77e091d6f9584080a12f96c))
* deployments rows open the deploy page, and long commit messages no longer flood the drawer ([#1163](https://github.com/glincker/levelrail/issues/1163)) ([5858816](https://github.com/glincker/levelrail/commit/5858816ba7480915497ccb1c584544796f39a14b))
* dock AI tab explains when the ai-chat experimental flag is off ([22f5e5f](https://github.com/glincker/levelrail/commit/22f5e5f51a86dd67e24f9fe5fc88572faece79c8))
* keep placement display fields out of the MCP client types to stay under the tool token budget ([a009399](https://github.com/glincker/levelrail/commit/a0093992caa418bbdd8ce755311006a33855eb40))
* keep pre-library API tokens working after upgrade ([e7cc8b2](https://github.com/glincker/levelrail/commit/e7cc8b21e4cda0753fe2c86bae6b118c32a7aaf1))
* merge edge channel modelling and stale incident fixes with scheduled upgrades ([63c2390](https://github.com/glincker/levelrail/commit/63c23901e61f34045222d1202b6ee5fcfdcef17c))
* picking a repo prefills the create-app form and collapses the repo grid ([#1166](https://github.com/glincker/levelrail/issues/1166)) ([a661d57](https://github.com/glincker/levelrail/commit/a661d57b84d22ae6165a21cb6ffbffadb14b0820))
* sanitize terminal escape sequences in web console output ([5a1c837](https://github.com/glincker/levelrail/commit/5a1c837f070e39581b5869ccc87bc5cc90c3093c))
* serve /metrics and jwks, restart after swap on self-upgrade, restore-as-new owner, ungate data export CLI ([536d94f](https://github.com/glincker/levelrail/commit/536d94f4094358132304f68c2550c7fdc986b833))
* serve internal fallback certs when ACME fails, validate ACME contact, abort never-listening deploys ([8d82c09](https://github.com/glincker/levelrail/commit/8d82c09fab0e7643b68cfe581772bee7d343bee0))
* stale data copy incidents, plain-language copy failures, and edge channel update messaging ([1109cee](https://github.com/glincker/levelrail/commit/1109ceeacbba27c7234b6064f5a71004aa55d4af))
* tcp readiness fallback, server help flags, backup target validation, version stamp ([cb01128](https://github.com/glincker/levelrail/commit/cb01128313e239338a9550605540826e57cebb5b))
* wait for proxy route load in verify, warn on alert rules with no channel ([ff4ce70](https://github.com/glincker/levelrail/commit/ff4ce70039afd9150a5a15817cbe68f1cc3915ba))


### Documentation

* standalone domains, server address, and confirmation fixes ([1626c51](https://github.com/glincker/levelrail/commit/1626c5106ad3e3478dc128bde8454ce9e790a3ed))

## [0.2.0-beta.20](https://github.com/glincker/levelrail/compare/v0.2.0-beta.19...v0.2.0-beta.20) (2026-10-11)


### Bug Fixes

* dockerguard builds on Windows, and CI cross-compiles the CLI ([#1157](https://github.com/glincker/levelrail/issues/1157)) ([b31c380](https://github.com/glincker/levelrail/commit/b31c38074dbf065d1ec4dc995f435a7d99d2d179))

## [0.2.0-beta.19](https://github.com/glincker/levelrail/compare/v0.2.0-beta.18...v0.2.0-beta.19) (2026-10-11)


### Features

* 0.4 compose, cutover, previews, teams, backups, observability, multi-node, upgrades ([#1140](https://github.com/glincker/levelrail/issues/1140)) ([defbafe](https://github.com/glincker/levelrail/commit/defbafe010f5affeeb47ebd49447a6b79e15d73b))
* 0.5 dashboard performance, smart deploy, proxy-managed domains, shell and database UI, MCP ([#1147](https://github.com/glincker/levelrail/issues/1147)) ([a3b182a](https://github.com/glincker/levelrail/commit/a3b182a4cbed2013420d9df557584a76d2f31e66))
* **api:** publish an OpenAPI 3.1 spec generated from the route table ([#1037](https://github.com/glincker/levelrail/issues/1037)) ([5b7b48b](https://github.com/glincker/levelrail/commit/5b7b48bcad6690b4e00ebcba8461c38fa2105625))
* attention center, device login approval, setup redesign, release rollback ([#1077](https://github.com/glincker/levelrail/issues/1077)) ([3e5571d](https://github.com/glincker/levelrail/commit/3e5571d8ec1ae38b1ed1174ca89970ba46845291))
* brand kit page, headline variants and per-page social cards ([#1094](https://github.com/glincker/levelrail/issues/1094)) ([5fa8ad3](https://github.com/glincker/levelrail/commit/5fa8ad37635f3718c6ab2969c190f95ba5e5ff40))
* canary deploys with weighted traffic ([#1065](https://github.com/glincker/levelrail/issues/1065)) ([1173645](https://github.com/glincker/levelrail/commit/117364550c0df141d7983327c5d365321dab9860))
* claim containers from a docker inspect snapshot (no platform token) ([#1092](https://github.com/glincker/levelrail/issues/1092)) ([bab26aa](https://github.com/glincker/levelrail/commit/bab26aa0bbc3649639267c7acd13ce1956e5b48c))
* CLI insights commands, reconciler half-success tests, 19 catalog templates ([#1033](https://github.com/glincker/levelrail/issues/1033)) ([7b4fcb2](https://github.com/glincker/levelrail/commit/7b4fcb2f97083eff49127388cc913cee7d0c0add))
* coolify migration data path, domain wizard, environment domains, db viewer ([#1074](https://github.com/glincker/levelrail/issues/1074)) ([4d4f55e](https://github.com/glincker/levelrail/commit/4d4f55e1259fb2a67b36b590dbc388461a390ebf))
* database access and network, IAM policy builder, app import wizard ([#1091](https://github.com/glincker/levelrail/issues/1091)) ([261852f](https://github.com/glincker/levelrail/commit/261852f22eb6971bc955662ce31ab784ee92822c))
* **docs:** animate the product mock, add mock carousel, scroll reveal and stats strip ([#1041](https://github.com/glincker/levelrail/issues/1041)) ([363dd66](https://github.com/glincker/levelrail/commit/363dd666333f2bc4a1d91558c733c54ea800a96b))
* **docs:** favicons, guides, template gallery, announcements feeds ([#1060](https://github.com/glincker/levelrail/issues/1060)) ([281f201](https://github.com/glincker/levelrail/commit/281f201d408ac2336617b42d55c2234aa25497f9))
* **docs:** flat full-window hero mock, seam fix and Mastra-style FAQ ([#1038](https://github.com/glincker/levelrail/issues/1038)) ([0aa0e4d](https://github.com/glincker/levelrail/commit/0aa0e4d499f899993e4a9b64fe3ca459b2d784c8))
* **docs:** hero uses the product mock, .well-known ships, light-mode fix ([#1035](https://github.com/glincker/levelrail/issues/1035)) ([367a042](https://github.com/glincker/levelrail/commit/367a042404387733434be19738b9a8031e1b4a23))
* **docs:** homepage hero, feature cards, install chip, nav fixes ([#1024](https://github.com/glincker/levelrail/issues/1024)) ([d09533f](https://github.com/glincker/levelrail/commit/d09533fcbd947567acf7d3ea9df286b2abd8574c))
* **docs:** site overhaul with new landing pages, grouped nav, mock kit, legal and agent-readiness ([#1034](https://github.com/glincker/levelrail/issues/1034)) ([07ce93c](https://github.com/glincker/levelrail/commit/07ce93c78ca833ab52695a3ec2a7091135740f38))
* domains, DNS, proxy coexist, traffic controls and platform hardening (0.3) ([#1125](https://github.com/glincker/levelrail/issues/1125)) ([7cbfd3c](https://github.com/glincker/levelrail/commit/7cbfd3cdbc43fa06118bfde2d33efc76e3675837))
* extract generic packages into a nested kit module ([#1014](https://github.com/glincker/levelrail/issues/1014)) ([6c6ddda](https://github.com/glincker/levelrail/commit/6c6dddaf16fbbc9e5f02ffef8cda10056293886d))
* first-run fixes: hide domains from search engines, proxy coexist guide, IPv4 public host ([#1102](https://github.com/glincker/levelrail/issues/1102)) ([5e94820](https://github.com/glincker/levelrail/commit/5e9482091f720d73db0f4de78f2a95888bffac5e))
* functions, requests that wake a sleeping app wait and are replayed ([#1068](https://github.com/glincker/levelrail/issues/1068)) ([ea10f20](https://github.com/glincker/levelrail/commit/ea10f20eaa23b5b56ae62d93c527d3953429fea6))
* glinr-bot policy evaluator, shadow-mode workflow and client-id for app tokens ([#1100](https://github.com/glincker/levelrail/issues/1100)) ([44857c1](https://github.com/glincker/levelrail/commit/44857c1a0c1c11c81974df1161f9162df792c4db))
* install cosign by default and add upgrade-note for manual binary swaps ([#1110](https://github.com/glincker/levelrail/issues/1110)) ([689055f](https://github.com/glincker/levelrail/commit/689055f061e1cc5aebb6a1a70b621a553445a1d2))
* legacy passkeys sign in and OAuth keeps built-in callback URLs under the library engine ([#1029](https://github.com/glincker/levelrail/issues/1029)) ([89dc5e7](https://github.com/glincker/levelrail/commit/89dc5e7c491893d81c75d1efa36c820e02048694))
* library auth engine behind APP_AUTH_ENGINE with backfill ([#1015](https://github.com/glincker/levelrail/issues/1015)) ([30de820](https://github.com/glincker/levelrail/commit/30de820bfab943b7173ed86a2aea44a9b5c1e9dc))
* list case-duplicate email groups in auth-backfill, add go/no-go checklist ([#1023](https://github.com/glincker/levelrail/issues/1023)) ([7201368](https://github.com/glincker/levelrail/commit/72013680f478dfe3d2145021ad9dcbe354e7c8d1))
* managed postgres pgvector variant ([#1078](https://github.com/glincker/levelrail/issues/1078)) ([1821625](https://github.com/glincker/levelrail/commit/1821625756c8010893f4c5cfc4247d9a65e10a2c))
* migrate auth to the theauth library behind default-off flags ([#1021](https://github.com/glincker/levelrail/issues/1021)) ([35709ed](https://github.com/glincker/levelrail/commit/35709ed245c1abcfd40a7ca7216da9997f971bf2))
* move upgrade into kit and brand-drive agent provisioning names ([#1020](https://github.com/glincker/levelrail/issues/1020)) ([63d654e](https://github.com/glincker/levelrail/commit/63d654e72d4e231772cca3880f9a0863d47a39dc))
* perf, exposure audit, migration hub, upgrade history, external databases, attention v2, fleet overview ([#1087](https://github.com/glincker/levelrail/issues/1087)) ([b53d560](https://github.com/glincker/levelrail/commit/b53d560a48ca183918717284f804f53b2d533997))
* public HTTPS port and TLS terminated upstream ingress settings ([#1117](https://github.com/glincker/levelrail/issues/1117)) ([29a6ac5](https://github.com/glincker/levelrail/commit/29a6ac5759d97b68d811f1abf1b7f106e31396bc))
* regenerate OG and social images on the petrol brand ([#1093](https://github.com/glincker/levelrail/issues/1093)) ([57ad3b7](https://github.com/glincker/levelrail/commit/57ad3b7a19e363b9205dd4f173fa2779ba6d046a))
* roles and guest access, global environments, environment-aware IAM and AI control ([#1048](https://github.com/glincker/levelrail/issues/1048)) ([1ad266a](https://github.com/glincker/levelrail/commit/1ad266a67889f06dcb13901810d823e1e9f5edd6))
* scripts/build-linux.sh builds the embedded-web binary with the version stamped ([#1112](https://github.com/glincker/levelrail/issues/1112)) ([9e31a8b](https://github.com/glincker/levelrail/commit/9e31a8b718cfa850c3e5157dc4dbff1fa0c92ea8))
* security center, session management and sign-in hardening ([#1133](https://github.com/glincker/levelrail/issues/1133)) ([f56e2b9](https://github.com/glincker/levelrail/commit/f56e2b9f1d1e5881c55b68f0457632a50ee684e8))
* setup, HTTPS, token and image auto-update improvements ([#1062](https://github.com/glincker/levelrail/issues/1062)) ([f950623](https://github.com/glincker/levelrail/commit/f95062375a2dea9b8ddf0d0d5d260923509b41f9))
* sign in with a code and new-browser approval ([#1115](https://github.com/glincker/levelrail/issues/1115)) ([57d51da](https://github.com/glincker/levelrail/commit/57d51daa3d354ecab63d0337910d37d37697f015))
* sleep idle apps and wake them on the next request ([#1066](https://github.com/glincker/levelrail/issues/1066)) ([a6ac9b2](https://github.com/glincker/levelrail/commit/a6ac9b28463ec61e4f6707abe0c281666be00a07))


### Bug Fixes

* [HIGH] Server-Side Request Forgery (SSRF) in Git provider integrations ([#1051](https://github.com/glincker/levelrail/issues/1051)) ([383fa03](https://github.com/glincker/levelrail/commit/383fa0365c7c8e2f3ea9c4da11c9d2b19155abba))
* bump the mealie template to v3.28.0 ([#1019](https://github.com/glincker/levelrail/issues/1019)) ([68b8b94](https://github.com/glincker/levelrail/commit/68b8b94ab5abc0da75a9970552f63501733a558c))
* database explorer schema for large databases, mark explorer beta ([#1080](https://github.com/glincker/levelrail/issues/1080)) ([c9aa45c](https://github.com/glincker/levelrail/commit/c9aa45cb891c5f9e55eaa70dd7a1beb42912bc7f))
* deflake scheduledtask replace and agent TTY close tests ([#1053](https://github.com/glincker/levelrail/issues/1053)) ([28c9c24](https://github.com/glincker/levelrail/commit/28c9c248407ee8290bac7e7a5620209943cab3c7))
* DNS check shows what each resolver answered, a timestamp and a propagating state ([#1123](https://github.com/glincker/levelrail/issues/1123)) ([5dcb0dd](https://github.com/glincker/levelrail/commit/5dcb0dd862aca7461c171803a39dab139aeb5ce8))
* docker snapshot apps stay image apps with a load hint, neutral secret hint ([#1096](https://github.com/glincker/levelrail/issues/1096)) ([11f518a](https://github.com/glincker/levelrail/commit/11f518a3b5fe025f10af748188fd6ac9a187f7a9))
* **docs:** code block copy button back in the corner, inline code tint only inline ([#1042](https://github.com/glincker/levelrail/issues/1042)) ([fc680c8](https://github.com/glincker/levelrail/commit/fc680c8ed1a7e96fa0ee6833942b112aa72f6112))
* **docs:** readable light-mode nav panel and a balanced footer ([#1040](https://github.com/glincker/levelrail/issues/1040)) ([3eb84b5](https://github.com/glincker/levelrail/commit/3eb84b5df4c18225bbc7da20cec45f3bb7c1617b))
* **docs:** use the app metrics screenshot in the home hero ([#1026](https://github.com/glincker/levelrail/issues/1026)) ([f30aec4](https://github.com/glincker/levelrail/commit/f30aec4b641ac8f7e02fc4972b435165cff9c06c))
* egress sidecar gets NET_RAW, e2e cleanup removes service volumes ([#1059](https://github.com/glincker/levelrail/issues/1059)) ([c7423ef](https://github.com/glincker/levelrail/commit/c7423ef38f1f53cc057bafc3f6887aeeedf40f08))
* exact 1200x630 social cards with a CTA, og:site_name, short descriptions, bolder favicon ([#1097](https://github.com/glincker/levelrail/issues/1097)) ([5ca01e7](https://github.com/glincker/levelrail/commit/5ca01e77306e7ab1e5449c7cb843457bdb62d5ab))
* explain and link the private GitHub App case when adding an organization ([#1130](https://github.com/glincker/levelrail/issues/1130)) ([2f4b4d7](https://github.com/glincker/levelrail/commit/2f4b4d7cf3c4a30ef74d207171bc91f8a2d3828c))
* explain and offer a fix when real certificates cannot work on non-standard ingress ports ([#1114](https://github.com/glincker/levelrail/issues/1114)) ([de9807c](https://github.com/glincker/levelrail/commit/de9807cd899858d7e8e2761eb57dcfa38f59b59c))
* fall back to the embedded default logo and colors when brand.yaml leaves them empty ([#1075](https://github.com/glincker/levelrail/issues/1075)) ([a7d7a8b](https://github.com/glincker/levelrail/commit/a7d7a8b126deeaa77c5fcb8125df89cba6aed55c))
* findings from real-server QA (sign-in, firewall, redeploy, templates, status UI) ([#1043](https://github.com/glincker/levelrail/issues/1043)) ([037b89d](https://github.com/glincker/levelrail/commit/037b89d10bf34889cf97f18b59069f30c49d7953))
* git push deploys fall back to the GitHub App installation token ([#1145](https://github.com/glincker/levelrail/issues/1145)) ([5974525](https://github.com/glincker/levelrail/commit/5974525859bc3cb8d9062a7af1a38bd5eb2033ff))
* glinr-bot talks to the GitHub API over net/http instead of spawning gh ([#1103](https://github.com/glincker/levelrail/issues/1103)) ([b1f27b7](https://github.com/glincker/levelrail/commit/b1f27b7a21927ff97bab65f4a419a71099b83c55))
* levelrail.com uses the transparent mark like the control plane; add 96px icon and manifest ([#1104](https://github.com/glincker/levelrail/issues/1104)) ([b4b46da](https://github.com/glincker/levelrail/commit/b4b46dad0f5c4c95d275336fe987e0af6e78b05c))
* library sign-in returns the second-factor step for users with TOTP ([#1025](https://github.com/glincker/levelrail/issues/1025)) ([09ce968](https://github.com/glincker/levelrail/commit/09ce9682d2d3522e189734c31064e5b106e25dd5))
* match legacy device and recovery code behavior in library auth mode ([#1027](https://github.com/glincker/levelrail/issues/1027)) ([651e98b](https://github.com/glincker/levelrail/commit/651e98bb2addd9d71b28476f64c8346c46581f28))
* README typing banner on the petrol brand with the new headline ([#1095](https://github.com/glincker/levelrail/issues/1095)) ([a21053c](https://github.com/glincker/levelrail/commit/a21053c98d464b615656b1ee39849fb517e85149))
* repair 7 catalog image pins that no longer resolve ([#1031](https://github.com/glincker/levelrail/issues/1031)) ([0e4d6c2](https://github.com/glincker/levelrail/commit/0e4d6c2d8e5304ed711ee32a30fd1a7c0f305dc6))
* serve plain HTTP for a TLS-terminating proxy and show setup on the Proxy page ([#1127](https://github.com/glincker/levelrail/issues/1127)) ([d137fc2](https://github.com/glincker/levelrail/commit/d137fc261afcff0bcfea26aa808b11b1cc5f133e))
* short delta percentages and proxy-served certificate in app health ([#1141](https://github.com/glincker/levelrail/issues/1141)) ([4d965a9](https://github.com/glincker/levelrail/commit/4d965a9e1eee1a346808f4b8071cd826814ec8f2))
* unblock CI on main (execgate allowlist for self-upgrade files, skip test-only packages in go build) ([#1148](https://github.com/glincker/levelrail/issues/1148)) ([562cc6e](https://github.com/glincker/levelrail/commit/562cc6e8a29d8b14f27768832b34da74e8a0f713))
* verify moved images by content, not image ID ([#1121](https://github.com/glincker/levelrail/issues/1121)) ([ce95bee](https://github.com/glincker/levelrail/commit/ce95bee92e0a96652e9e723a8ffb0dc25126f526))


### Performance

* cut PR CI wall time (live suite gate, parallel fleet, plan job) ([#1090](https://github.com/glincker/levelrail/issues/1090)) ([4b74e4b](https://github.com/glincker/levelrail/commit/4b74e4be41dc828253b51edc7b16e41aa0c01645))
* optimize string concatenation in joinErrors ([#1061](https://github.com/glincker/levelrail/issues/1061)) ([e0a8f73](https://github.com/glincker/levelrail/commit/e0a8f735dd816256ba16253b4b50c92a60756bed))
* scope migrations by table, guards lane, green-based nightly, scoped hooks, remote Go cache ([#1131](https://github.com/glincker/levelrail/issues/1131)) ([c5a3fbd](https://github.com/glincker/levelrail/commit/c5a3fbd0d7a78b69aab66b4bfa56e128314506d3))


### Documentation

* add see-also sections to multi-node and cli-reference pages ([#1030](https://github.com/glincker/levelrail/issues/1030)) ([cc1456a](https://github.com/glincker/levelrail/commit/cc1456af772feef92fc41c25af0d10fbbd6847ed))
* full pass for accuracy, components and coverage ([#1036](https://github.com/glincker/levelrail/issues/1036)) ([a4c776a](https://github.com/glincker/levelrail/commit/a4c776a96c904241536392eb8298e854790438bd))
* polish code blocks, tables, callouts and doc components ([#1028](https://github.com/glincker/levelrail/issues/1028)) ([56ea1d7](https://github.com/glincker/levelrail/commit/56ea1d7133623049bfb50e21ec62a330ef8aa337))
* README and social card tuned for conversion ([#1063](https://github.com/glincker/levelrail/issues/1063)) ([0622504](https://github.com/glincker/levelrail/commit/0622504df54a51d07615a82b7012f5a544465bd1))

## [0.2.0-beta.18](https://github.com/glincker/levelrail/compare/v0.2.0-beta.17...v0.2.0-beta.18) (2026-10-05)


### Features

* harden ingress edge, hold pages, and systemd socket activation ([#999](https://github.com/glincker/levelrail/issues/999)) ([03c6d91](https://github.com/glincker/levelrail/commit/03c6d91b50c25dfbe38dd36b8330d420e49fd929))
* orphan reaper, retried teardown paths, cascading project/env/org delete ([#1008](https://github.com/glincker/levelrail/issues/1008)) ([f87707f](https://github.com/glincker/levelrail/commit/f87707f60b1306b84609454cadc040df782c418c))


### Bug Fixes

* database data safety, remote WAL, guarded Postgres major upgrade, DR runbook ([#1009](https://github.com/glincker/levelrail/issues/1009)) ([0a7bdf1](https://github.com/glincker/levelrail/commit/0a7bdf16faf45c34c00a9567d4d9b044cbde8b38))
* git private-network opt-in with its own env, unbreak e2e fixtures ([#1010](https://github.com/glincker/levelrail/issues/1010)) ([456ec9b](https://github.com/glincker/levelrail/commit/456ec9bd033b90018f5fb99b1c46eb9a91bb4379))
* harden alerting, auth and day-2 paths ([#1007](https://github.com/glincker/levelrail/issues/1007)) ([b2e7897](https://github.com/glincker/levelrail/commit/b2e78971f51e1705b72edc223e0e341802725c27))
* local-node replicas published on loopback are balanced, not dropped as remote ([#1003](https://github.com/glincker/levelrail/issues/1003)) ([4a4e140](https://github.com/glincker/levelrail/commit/4a4e140c477a54086c689aacdd4f59d7f0cac66b))
* publish prerelease npm builds as latest until a stable release exists ([#1002](https://github.com/glincker/levelrail/issues/1002)) ([f4f4985](https://github.com/glincker/levelrail/commit/f4f49854e5b80d546d40616ebfa057631e349910))

## [0.2.0-beta.17](https://github.com/glincker/levelrail/compare/v0.2.0-beta.16...v0.2.0-beta.17) (2026-10-05)


### Features

* one-command npm bootstrap and opt-in hands-off releases ([#995](https://github.com/glincker/levelrail/issues/995)) ([ff224c0](https://github.com/glincker/levelrail/commit/ff224c0d943e45f653d9192c654239594a22b8ab))
* route ingress to apps on remote nodes over the WireGuard mesh ([#996](https://github.com/glincker/levelrail/issues/996)) ([45d24a7](https://github.com/glincker/levelrail/commit/45d24a78b47bf11c93c92ad0542ed807264d831a))


### Bug Fixes

* app delete tears containers down and retries until gone ([#991](https://github.com/glincker/levelrail/issues/991)) ([9ce2ae1](https://github.com/glincker/levelrail/commit/9ce2ae125e0af5ebb1f453ac2217c7ddc9f88266))
* **auth:** token ownership, OAuth state binding with PKCE, atomic device redeem ([#981](https://github.com/glincker/levelrail/issues/981)) ([d564160](https://github.com/glincker/levelrail/commit/d564160b6cb036d9faa99add2a43dfc821cb9dd1))
* balance multi-replica apps by default and route the local node's replicas ([#994](https://github.com/glincker/levelrail/issues/994)) ([4982c46](https://github.com/glincker/levelrail/commit/4982c46b81691a150e8d0615b5e9a0f323a6ff04))
* Homebrew formula exec bit, npm trusted publishing, split publish jobs ([#992](https://github.com/glincker/levelrail/issues/992)) ([b4b86b5](https://github.com/glincker/levelrail/commit/b4b86b553e09229a1048341e42df0a6cb4999b4e))
* make node enrolment and mesh work out of the box on the agent image ([#983](https://github.com/glincker/levelrail/issues/983)) ([9070648](https://github.com/glincker/levelrail/commit/90706483c58642c63430612b526a52dac0616a6e))
* security review hardening (CSRF, cert purge churn, placeholder escape, git SSRF, hardening default) ([#997](https://github.com/glincker/levelrail/issues/997)) ([ae25465](https://github.com/glincker/levelrail/commit/ae25465e3985558200f7512fa47cd74ade03ad69))

## [0.2.0-beta.16](https://github.com/glincker/levelrail/compare/v0.2.0-beta.15...v0.2.0-beta.16) (2026-10-05)


### Features

* CLI and agent distribution, Windows CLI, agent skill files, update-check and main CI fixes ([#972](https://github.com/glincker/levelrail/issues/972)) ([17e7967](https://github.com/glincker/levelrail/commit/17e7967bbfdae7526db6831ff0e874bb412c22a7))
* zero-DNS sslip.io HTTPS, db cert storage, http redirect ([#977](https://github.com/glincker/levelrail/issues/977)) ([fdf1a57](https://github.com/glincker/levelrail/commit/fdf1a57027215513b778be21273d2da8d343a44d))


### Bug Fixes

* data safety hardening for databases, backups, restore and volumes ([#980](https://github.com/glincker/levelrail/issues/980)) ([cfc4586](https://github.com/glincker/levelrail/commit/cfc4586074d2188bbd986b60844c9fd7168c122f))
* mention levelrail-cli install and login in install.sh summary ([#970](https://github.com/glincker/levelrail/issues/970)) ([4f884ad](https://github.com/glincker/levelrail/commit/4f884ad0492be1c769f88eea0184644f29f3b0fa))
* reject cross-origin cookie-authenticated mutations ([#976](https://github.com/glincker/levelrail/issues/976)) ([544e5af](https://github.com/glincker/levelrail/commit/544e5af38ebb32dfd605daf067e7838bafa3c96a))
* zero-downtime hardening for pinned ports, rolling, secrets, replicas ([#978](https://github.com/glincker/levelrail/issues/978)) ([4cd2550](https://github.com/glincker/levelrail/commit/4cd2550cb6f54f5e21619147d7d30ff08f3c3ff4))


### Documentation

* add seven tutorials for search and fix restore-as-new race ([#979](https://github.com/glincker/levelrail/issues/979)) ([8b4103a](https://github.com/glincker/levelrail/commit/8b4103a5686f7cddcc3a1e08bf7eb336a78189a7))
* fix MCP tool count and ci.md Vue interpolation build error ([#975](https://github.com/glincker/levelrail/issues/975)) ([cbafa97](https://github.com/glincker/levelrail/commit/cbafa9706cee7c04921581933788aa67c35ec93d))
* rewrite deploying-apps as a lifecycle guide, refresh landing, comparison, troubleshooting, status ([#974](https://github.com/glincker/levelrail/issues/974)) ([91277f9](https://github.com/glincker/levelrail/commit/91277f96a71b58db81e615cae27cf22aa245c8fc))

## [0.2.0-beta.15](https://github.com/glincker/levelrail/compare/v0.2.0-beta.14...v0.2.0-beta.15) (2026-10-05)


### Features

* add 12 service templates (catalog tranche 5) ([#683](https://github.com/glincker/levelrail/issues/683)) ([8dde671](https://github.com/glincker/levelrail/commit/8dde6718d139d7b0307092af8e1a401b6a203f9e))
* add 16 new self-hosted service templates to catalog ([#807](https://github.com/glincker/levelrail/issues/807)) ([e38fde8](https://github.com/glincker/levelrail/commit/e38fde8a446307841181dba1b24f0490331a26c1))
* add Azure and GCP cloud node provisioning ([#782](https://github.com/glincker/levelrail/issues/782)) ([9bd9492](https://github.com/glincker/levelrail/commit/9bd94929c5a8c1388a53ed2747ad6cd0d4c0105c))
* add dashboard toggle for HSTS ([#840](https://github.com/glincker/levelrail/issues/840)) ([496b63f](https://github.com/glincker/levelrail/commit/496b63f50ed44434614beccbf22a8de8c9cca0cf))
* add opt-in per-app deploy status badge ([#898](https://github.com/glincker/levelrail/issues/898)) ([d8770ef](https://github.com/glincker/levelrail/commit/d8770ef3434b3b36e7033653511deb2da8148a24))
* add platform capabilities panel to empty dashboard ([#870](https://github.com/glincker/levelrail/issues/870)) ([e1684d2](https://github.com/glincker/levelrail/commit/e1684d25fb5134b282bf5a6b20d5b80eed4d3182))
* add react-i18next foundation, migrate 3 deploy settings cards ([#905](https://github.com/glincker/levelrail/issues/905)) ([e95018a](https://github.com/glincker/levelrail/commit/e95018a36c2b39bdfad7c00c1ea359444f7a7c1a))
* add standalone template detail and catalog routes ([#814](https://github.com/glincker/levelrail/issues/814)) ([d21ab4f](https://github.com/glincker/levelrail/commit/d21ab4ff2ccea2846385a48a50be4935a8875e09))
* add thesvg logo mappings for 4 catalog templates ([#805](https://github.com/glincker/levelrail/issues/805)) ([4803b75](https://github.com/glincker/levelrail/commit/4803b75bf066581060ac67d4f661bdb6d1942b8e))
* add whole-mesh network topology view ([#819](https://github.com/glincker/levelrail/issues/819)) ([f148a98](https://github.com/glincker/levelrail/commit/f148a982df1a7193c44ac44ff015dd9ec25402a1))
* adopt an existing machine as a node over SSH ([#822](https://github.com/glincker/levelrail/issues/822)) ([bff6298](https://github.com/glincker/levelrail/commit/bff62987a40088e89f8f0897f4e1c17851ae21e2))
* agent certificate renewal, agent-generated keys, re-enrollment and agent version reporting ([#710](https://github.com/glincker/levelrail/issues/710)) ([d272963](https://github.com/glincker/levelrail/commit/d272963dd5363f134079ade24cc58fee8e9e649e))
* agent identity on API tokens and audit entries ([#765](https://github.com/glincker/levelrail/issues/765)) ([17832ae](https://github.com/glincker/levelrail/commit/17832ae506b8c2a980378b539b966ff3fe52cac8))
* agent onboarding (init, agent identity UI, log levels, agents settings page) ([#769](https://github.com/glincker/levelrail/issues/769)) ([c439bdd](https://github.com/glincker/levelrail/commit/c439bdd6632dfe5b45a5e5c10250fdd7c8108567))
* AI model deploys on GPU nodes, load balancer, S3/R2 log archive, pipelines, catalogue ([#701](https://github.com/glincker/levelrail/issues/701)) ([9b65885](https://github.com/glincker/levelrail/commit/9b6588557a944c9eebcddb88b859f557bd93bdf4))
* AI serving load (model page, engine metrics, VRAM fit, on-demand residency, CDI attach) ([#770](https://github.com/glincker/levelrail/issues/770)) ([5d62605](https://github.com/glincker/levelrail/commit/5d62605434b6c6874c840ae85d010a0d19512922))
* app health timeline on the overview page (deploys, restarts, error windows) ([#694](https://github.com/glincker/levelrail/issues/694)) ([b6e7551](https://github.com/glincker/levelrail/commit/b6e75516b0eb5ab4b06bdbeb48a176a98d3cafc5))
* app quick actions menu, redeploy button, empty-state CTAs ([#672](https://github.com/glincker/levelrail/issues/672)) ([81e9d4b](https://github.com/glincker/levelrail/commit/81e9d4b123f6e2d8f2ebfb7b321aba8a0bb3ba32))
* app timeline, pending changes, secret declaration on set, domains CLI and previous-release hold cap ([#718](https://github.com/glincker/levelrail/issues/718)) ([74a6c0d](https://github.com/glincker/levelrail/commit/74a6c0d63025a82040a3a3cb4aa4c3f2849c8a7d))
* audit MCP tool surface and add a token budget test ([#758](https://github.com/glincker/levelrail/issues/758)) ([67ab2b6](https://github.com/glincker/levelrail/commit/67ab2b6e71050d0f54233ffce929f686fb5ace54))
* auto-pick a free dashboard port, make ingress ports overridable ([#926](https://github.com/glincker/levelrail/issues/926)) ([7eb2f06](https://github.com/glincker/levelrail/commit/7eb2f068c946e5a0f625666fac5be09b0446cd59))
* auto-route the status page's custom domain through the embedded ingress ([#936](https://github.com/glincker/levelrail/issues/936)) ([43e220a](https://github.com/glincker/levelrail/commit/43e220ad6c04b0eb9e82408163c5f0b516bbb63d))
* beta feature push (domains/DNS, SSL certs, volumes, NAS, VPN mesh, firewall, signatures) ([#884](https://github.com/glincker/levelrail/issues/884)) ([b9004a9](https://github.com/glincker/levelrail/commit/b9004a948488fbd446198919b1b36c60393b1f6f))
* brand logos for frameworks, integrations and backup targets ([#671](https://github.com/glincker/levelrail/issues/671)) ([e1e1cd4](https://github.com/glincker/levelrail/commit/e1e1cd41dff408da6f953fa7b9d593e59c56b181))
* bring glinui tokens into the control-plane dashboard ([#907](https://github.com/glincker/levelrail/issues/907)) ([a665abc](https://github.com/glincker/levelrail/commit/a665abc6c03a52ece99db535cfe3f179521102d6))
* browsable template marketplace with category filters and search ([#882](https://github.com/glincker/levelrail/issues/882)) ([13f1c5f](https://github.com/glincker/levelrail/commit/13f1c5f591367bfeef5615db1173d3a39629bbff))
* build node routing preference and node onboarding clarity ([#775](https://github.com/glincker/levelrail/issues/775)) ([9f8927c](https://github.com/glincker/levelrail/commit/9f8927c6255a36a1f847d59f25b0a67f782eb1f0))
* cancel, queue and digest-pinned rollback for deploys ([#731](https://github.com/glincker/levelrail/issues/731)) ([a3ce5d0](https://github.com/glincker/levelrail/commit/a3ce5d0dc55fa2481604057197aec1c35ca31b10))
* **catalog:** add batch 3 of new self-hosted templates ([#925](https://github.com/glincker/levelrail/issues/925)) ([d7d17d9](https://github.com/glincker/levelrail/commit/d7d17d9258ca7cbeb538d35215ef41d7b6411938))
* **catalog:** add batch 4 of self-hosted templates ([#940](https://github.com/glincker/levelrail/issues/940)) ([9151186](https://github.com/glincker/levelrail/commit/91511862c37305e1b972b998bf0c48023a82f719))
* **catalog:** add batch 5 of self-hosted templates ([#954](https://github.com/glincker/levelrail/issues/954)) ([0532aeb](https://github.com/glincker/levelrail/commit/0532aeb71553c8b14ce446191934618caed478b1))
* **catalog:** add YAML-loaded template path for contributors ([#918](https://github.com/glincker/levelrail/issues/918)) ([a682f8c](https://github.com/glincker/levelrail/commit/a682f8ce05cf0822f6048e5b9e766d5cbc3cd923))
* change correlation on alerts and SLO burn-rate rules ([#742](https://github.com/glincker/levelrail/issues/742)) ([70aabce](https://github.com/glincker/levelrail/commit/70aabce29ff02c13235a93aebe36d8f1a777756b))
* clean no-root install path for levelrail-cli, like aws/gh ([#889](https://github.com/glincker/levelrail/issues/889)) ([430184d](https://github.com/glincker/levelrail/commit/430184db9a86abdf9a4f88bf44cfbf668f34604d))
* cli build detect/branches and restore history lists (backups, pitr, app-volume-backups) ([#684](https://github.com/glincker/levelrail/issues/684)) ([f2fe3e0](https://github.com/glincker/levelrail/commit/f2fe3e03639d81f90272dfea69f8a215612a5746))
* **cli:** add global deploy freeze commands ([#951](https://github.com/glincker/levelrail/issues/951)) ([40fc4d3](https://github.com/glincker/levelrail/commit/40fc4d37c3041a6fe50fff787edd6683424ec3db))
* **cli:** wire up orphaned containers, network shares, and topology/traffic views ([#945](https://github.com/glincker/levelrail/issues/945)) ([482fde2](https://github.com/glincker/levelrail/commit/482fde2b1bb044aa14206122deed51f1728034e8))
* cloud node provisioning (Hetzner, DigitalOcean) ([#776](https://github.com/glincker/levelrail/issues/776)) ([015ad7f](https://github.com/glincker/levelrail/commit/015ad7fa50c019b5359f900bd26ca12ec54f28e1))
* command palette actions, per-app quick actions, recent items and keyboard hints ([#693](https://github.com/glincker/levelrail/issues/693)) ([b4e5252](https://github.com/glincker/levelrail/commit/b4e52528f9a222f88cf6b79303f8343ea4b47660))
* compact log query for agents (MCP query_logs, CLI logs query) ([#763](https://github.com/glincker/levelrail/issues/763)) ([671ae55](https://github.com/glincker/levelrail/commit/671ae557de2422a0ef479d8f66d120ae598a5068))
* connect apps to managed databases via API, CLI, and UI ([#818](https://github.com/glincker/levelrail/issues/818)) ([be1cc14](https://github.com/glincker/levelrail/commit/be1cc141137b161c8f1124ed282aba7fac7b72e9))
* connection-lost banner with backoff reconnect and 12 new service templates ([#696](https://github.com/glincker/levelrail/issues/696)) ([ca77421](https://github.com/glincker/levelrail/commit/ca774212c3da3ab860719deebdc77005a3f8a839))
* control plane backups card on general settings ([#675](https://github.com/glincker/levelrail/issues/675)) ([c8ee001](https://github.com/glincker/levelrail/commit/c8ee0016e5a6696c28d6970811b07a46621c09d0))
* control plane self-backup and offline restore (snapshots, scheduler, pre-migration copy, downgrade guard, CLI, docs) ([#678](https://github.com/glincker/levelrail/issues/678)) ([efe0c6d](https://github.com/glincker/levelrail/commit/efe0c6d1aae13977fa25d450012df3a2f3e3bebf))
* cross-app deployments API with summary, stream, CLI and MCP tools ([#725](https://github.com/glincker/levelrail/issues/725)) ([955dcde](https://github.com/glincker/levelrail/commit/955dcde4393a6ba7e8253adb538fdff0e4d64d7c))
* cross-app deployments page with live feed, filters, drawer and shortcuts ([#728](https://github.com/glincker/levelrail/issues/728)) ([dcc5013](https://github.com/glincker/levelrail/commit/dcc50135682e7fdb690244628dd07493c538a027))
* dashboard consistency pass (settings nav, search, headers, InfoTip docs links) ([#838](https://github.com/glincker/levelrail/issues/838)) ([514aff3](https://github.com/glincker/levelrail/commit/514aff32195bf48b0dd42da264e137e002782666))
* dashboard redesign with a UI kit, overview v2, mission control home, visual apps list and grouped navigation ([#715](https://github.com/glincker/levelrail/issues/715)) ([ed40d9f](https://github.com/glincker/levelrail/commit/ed40d9f50369d228c4d6cf120593d0da90dc964e))
* dashboard setup checklist, deploy failure summary and keyboard shortcuts help ([#699](https://github.com/glincker/levelrail/issues/699)) ([03de1e6](https://github.com/glincker/levelrail/commit/03de1e6f9ecd54815f3e3041d10bbf3b6a20aaae))
* dashboard waves 1-2, domains attention and backup relocation ([#844](https://github.com/glincker/levelrail/issues/844)) ([3c3881a](https://github.com/glincker/levelrail/commit/3c3881abd8dcd20c7606340ef3f28798b85c49a8))
* deploy preview screenshots (opt-in thumbnails per deploy) ([#727](https://github.com/glincker/levelrail/issues/727)) ([a68fb9f](https://github.com/glincker/levelrail/commit/a68fb9f066295cad6bcf53b8e0b9d65d144a64b6))
* Docker Compose depends_on start ordering, unsupported key validation, apps validate ([#784](https://github.com/glincker/levelrail/issues/784)) ([3ae52a7](https://github.com/glincker/levelrail/commit/3ae52a744222f35936cac58c4d306a3d39fd459b))
* **docs:** add amber WebGL ambient field to homepage hero ([#832](https://github.com/glincker/levelrail/issues/832)) ([0f04842](https://github.com/glincker/levelrail/commit/0f04842c3947f476d45b5440dfcaa852a39e36d1))
* **docs:** give each landing feature card real proof, not a generic icon ([#878](https://github.com/glincker/levelrail/issues/878)) ([f5a6db8](https://github.com/glincker/levelrail/commit/f5a6db8f96e72f6ca4e417df77a43d84e4903578))
* **docs:** redesign footer with scroll-reveal and glass pill accents ([#871](https://github.com/glincker/levelrail/issues/871)) ([c88e68e](https://github.com/glincker/levelrail/commit/c88e68e81d58443f222857c6b815d7568a5c99e1))
* **docs:** scope hero WebGL field to hero, add scroll parallax and footer stars ([#834](https://github.com/glincker/levelrail/issues/834)) ([d4f8a8d](https://github.com/glincker/levelrail/commit/d4f8a8df34099fed220dbe0b9a92c96df8c8aceb))
* doctor check for stale control plane backups, verified pre-upgrade snapshot and downgrade guard live ([#685](https://github.com/glincker/levelrail/issues/685)) ([ddc273a](https://github.com/glincker/levelrail/commit/ddc273adedc128b14fe3067d8dc09b229157081e))
* encrypted off-box control plane backups, platform as code, alert silences and a public status page ([#712](https://github.com/glincker/levelrail/issues/712)) ([f9c114e](https://github.com/glincker/levelrail/commit/f9c114efd9e905fb2495db20ad7343fc6792a99a))
* enlarge Levelrail mark, fix header's placeholder logo ([#868](https://github.com/glincker/levelrail/issues/868)) ([659cd9d](https://github.com/glincker/levelrail/commit/659cd9de8078c8753a6af3465a5cd84412c83ba3))
* env editor .env import preview, pending diff, secret-safe export, and apps env import/export CLI ([#690](https://github.com/glincker/levelrail/issues/690)) ([85bf8a8](https://github.com/glincker/levelrail/commit/85bf8a841ccc94e0966cc819d4399bef29af7c2d))
* failed deploys and disk pressure in attention ([#673](https://github.com/glincker/levelrail/issues/673)) ([567a125](https://github.com/glincker/levelrail/commit/567a125b77c47e36ebd4708ec8e4d999d86c3951))
* fan out container metrics collection to remote node agents ([#960](https://github.com/glincker/levelrail/issues/960)) ([039d573](https://github.com/glincker/levelrail/commit/039d5739d3a77564ac21d2038dc51ea5a5b39660))
* forward raw TCP streams through the embedded ingress ([#921](https://github.com/glincker/levelrail/issues/921)) ([87d1b76](https://github.com/glincker/levelrail/commit/87d1b766bb6fab619a7f89366e5eeaa7945dfb34))
* GPU-aware scheduling, S3 build cache, pipeline graph and repo sync, fork PR guard, gateway fix ([#702](https://github.com/glincker/levelrail/issues/702)) ([50c87a2](https://github.com/glincker/levelrail/commit/50c87a2c07b620a56fb441120c3df381caf8d0a4))
* harden and polish the in-app AI assistant chat ([#899](https://github.com/glincker/levelrail/issues/899)) ([56e5ceb](https://github.com/glincker/levelrail/commit/56e5cebbae831abcfbf9e52b11e7e5b288baf2f8))
* harden PR preview environments (caps, fork approval, single comment) ([#745](https://github.com/glincker/levelrail/issues/745)) ([13a50c3](https://github.com/glincker/levelrail/commit/13a50c339fe5bc4fe02c440cb0e5bd1adbc7613f))
* Hugging Face preflight and model cache manager ([#741](https://github.com/glincker/levelrail/issues/741)) ([898eb78](https://github.com/glincker/levelrail/commit/898eb78e8c7ba4b8a98a917cca447295937aaa33))
* import 36 Coolify-compatible catalog templates (devtools, productivity, automation) ([#896](https://github.com/glincker/levelrail/issues/896)) ([522b285](https://github.com/glincker/levelrail/commit/522b2853ac8abe1798eedb1c84af5b535ad768ee))
* **integrations:** add free self-hosted catalog entries ([#914](https://github.com/glincker/levelrail/issues/914)) ([49a63e0](https://github.com/glincker/levelrail/commit/49a63e03425f4f4630946488021c5c4bc263c5cc))
* label certificate events in the audit log ([#919](https://github.com/glincker/levelrail/issues/919)) ([3463094](https://github.com/glincker/levelrail/commit/3463094fc5ecee739f859abb7e902afb103cbe8f))
* land beta-push waves 2-8 (cloud provisioning, scheduled deploys, preview DB isolation, pipeline OIDC, node doctor checks) ([#962](https://github.com/glincker/levelrail/issues/962)) ([85f9c4c](https://github.com/glincker/levelrail/commit/85f9c4c684cb150366740a3d9f8c8c8e0234bd84))
* load balancer check history, check now and per-upstream admin state ([#719](https://github.com/glincker/levelrail/issues/719)) ([7262460](https://github.com/glincker/levelrail/commit/7262460202094c12bd2389969363eea76ef73d53))
* load balancer page redesign with live topology, suggestions, health history and export ([#721](https://github.com/glincker/levelrail/issues/721)) ([331fda3](https://github.com/glincker/levelrail/commit/331fda3ab15734907158dac4b5154778529e1fbf))
* local checks post PR signal, flag new comment bloat pre-commit ([#862](https://github.com/glincker/levelrail/issues/862)) ([df21bfc](https://github.com/glincker/levelrail/commit/df21bfce465296449e452d102ce67c50abddf7c6))
* local dogfood run, experimental gate cleanup, security alert verdicts ([#773](https://github.com/glincker/levelrail/issues/773)) ([2b0910d](https://github.com/glincker/levelrail/commit/2b0910d4b8c9d69ce3904a225ce8616d460854a7))
* lock Levelrail visual identity and wire it in ([#867](https://github.com/glincker/levelrail/issues/867)) ([b56d896](https://github.com/glincker/levelrail/commit/b56d8964363c1a188c79cd9e75869aeca940a077))
* log API request latency with slow/critical bands ([#924](https://github.com/glincker/levelrail/issues/924)) ([6b877d2](https://github.com/glincker/levelrail/commit/6b877d2772a900ff365859b4c3e88256f72ef667))
* log controls, brand logos, status page, disk and cert guards ([#663](https://github.com/glincker/levelrail/issues/663)) ([9684013](https://github.com/glincker/levelrail/commit/96840139f0f5f2f4b5b5e4828a1261e995d0385b))
* log level tags, level filter chips, expandable rows and jump to first error ([#669](https://github.com/glincker/levelrail/issues/669)) ([fd7281c](https://github.com/glincker/levelrail/commit/fd7281cc587b7b65eec448b2096e6693e57f9968))
* machine-readable CLI errors and a --json coverage test ([#762](https://github.com/glincker/levelrail/issues/762)) ([8554b61](https://github.com/glincker/levelrail/commit/8554b61cf95f16cd69df3c9b1956b8a0153a25f8))
* manage orphaned containers, not just view them ([#859](https://github.com/glincker/levelrail/issues/859)) ([604a9f0](https://github.com/glincker/levelrail/commit/604a9f04457515d3e2ece6ff1bb9d13a19ef499f))
* mark one-click template deploys as trials, add a stop-and-delete banner ([#886](https://github.com/glincker/levelrail/issues/886)) ([b9b9480](https://github.com/glincker/levelrail/commit/b9b94800510ca5ad203ff51f146c63227e19c0a2))
* MCP tools for attention, node status history, audit search and control plane backups ([#682](https://github.com/glincker/levelrail/issues/682)) ([5c47421](https://github.com/glincker/levelrail/commit/5c47421166b2ceb1b51604431c5b9fc7a9bd94c3))
* node_offline alert kind (API, CLI, dashboard, docs) ([#691](https://github.com/glincker/levelrail/issues/691)) ([418f713](https://github.com/glincker/levelrail/commit/418f713a632c42e40049fd432ac3efa86dd6eea0))
* observability settings, smarter health checks, Ask AI, test perf ([#922](https://github.com/glincker/levelrail/issues/922)) ([9065526](https://github.com/glincker/levelrail/commit/9065526414aae84d20908bb5db244a39b37a19fe))
* one-click deploy for templates with no required config ([#811](https://github.com/glincker/levelrail/issues/811)) ([7260f50](https://github.com/glincker/levelrail/commit/7260f50368d006911dc6a772b924c31f421f813e))
* overnight batch - docs, domain collision guard, ingress-aware placement, traffic screen, db backup fixes ([#938](https://github.com/glincker/levelrail/issues/938)) ([42d8cad](https://github.com/glincker/levelrail/commit/42d8cadfc0d741822324e1e193de4d3a337a1810))
* overnight batch (cloud node provisioning, real 2-node verification, scheduled deploys, agent/MCP tooling, templates, and more) ([#792](https://github.com/glincker/levelrail/issues/792)) ([065085b](https://github.com/glincker/levelrail/commit/065085b628a1b782e04d40ba36a86d9e3950cc27))
* overnight batch 2 (compose replicas, scheduled-deploy verification, pipeline OIDC, Redis preview isolation, node doctor checks) ([#801](https://github.com/glincker/levelrail/issues/801)) ([8ef3299](https://github.com/glincker/levelrail/commit/8ef3299f2503256b35366a21658ae514d846f80b))
* passkey login, Microsoft OAuth, Resend email, and a redesigned login screen ([#855](https://github.com/glincker/levelrail/issues/855)) ([d87c96e](https://github.com/glincker/levelrail/commit/d87c96e226ded2592c7c94ff8dc72626dacef630))
* path filters, merge queue trigger, and forge status reporting for pipelines and deploys ([#744](https://github.com/glincker/levelrail/issues/744)) ([6f4c1b8](https://github.com/glincker/levelrail/commit/6f4c1b80cea09aecdb44c384fa70a25d7d65a50e))
* per-key daily token budget, created_by, revoke MCP tool and reworked model keys panel ([#740](https://github.com/glincker/levelrail/issues/740)) ([2bc97f1](https://github.com/glincker/levelrail/commit/2bc97f14cf5385770b5ff9b99cb272f7e81eacdc))
* platform ops load (apps metrics batch, promote/clone plans, safe upgrade, move plan, honest comparison) ([#768](https://github.com/glincker/levelrail/issues/768)) ([56bdc42](https://github.com/glincker/levelrail/commit/56bdc42b870469fc9fedaef061c85f8c872f152c))
* readyz endpoint, CLI parity tranche 2, MCP backup verify and failed deploys tools, e2e cleanup ([#700](https://github.com/glincker/levelrail/issues/700)) ([f201d3e](https://github.com/glincker/levelrail/commit/f201d3ef839194a1b9b4a4e62600bcd2ff0456e5))
* real preview thumbnails on the deployments page and cross-app API ([#737](https://github.com/glincker/levelrail/issues/737)) ([a186dd9](https://github.com/glincker/levelrail/commit/a186dd9ead5711b376902a8a7950737f3ce0550d))
* rebuild homepage sections to drop templated card-grid feel ([#872](https://github.com/glincker/levelrail/issues/872)) ([9e1d86c](https://github.com/glincker/levelrail/commit/9e1d86cc8f5a8751cfa8c02d80261bca43a87881))
* redesign docs site with custom nav/sidebar and AI-readiness ([#860](https://github.com/glincker/levelrail/issues/860)) ([3dce436](https://github.com/glincker/levelrail/commit/3dce436c040b3071b1fa2f496649792038dd0a47))
* redesign setup wizard server check into a compact summary ([#821](https://github.com/glincker/levelrail/issues/821)) ([fd5bd23](https://github.com/glincker/levelrail/commit/fd5bd23172c42915ebad6304844032f955b11414))
* redesign the git repo picker as a searchable card grid with provider tabs ([#935](https://github.com/glincker/levelrail/issues/935)) ([9139e26](https://github.com/glincker/levelrail/commit/9139e26fd6532d95568530fb085b986b49d6d4c0))
* replace keyboard shortcuts dialog with a stage-overlay nav surface ([#908](https://github.com/glincker/levelrail/issues/908)) ([dea9675](https://github.com/glincker/levelrail/commit/dea96753ca56dd1fbdbad45143ba72f7ba85aa84))
* report certificate renewal state (ok or stalled) in API, CLI and dashboard ([#670](https://github.com/glincker/levelrail/issues/670)) ([5af9598](https://github.com/glincker/levelrail/commit/5af9598bfce3b8affb415d28030fab225b6e0d4a))
* request metrics, deploy safety, model keys, app management, import, preflight and migration runner fix ([#711](https://github.com/glincker/levelrail/issues/711)) ([56d8e27](https://github.com/glincker/levelrail/commit/56d8e27b332b4def6ba0ac28fa222aca66a0599e))
* roll the real mark out to every remaining fallback spot ([#873](https://github.com/glincker/levelrail/issues/873)) ([74704aa](https://github.com/glincker/levelrail/commit/74704aac35f6f23427245ec502e8431d2b7cd665))
* rootless Docker/Podman detection + pipeline OIDC federation ([#785](https://github.com/glincker/levelrail/issues/785)) ([b22ade8](https://github.com/glincker/levelrail/commit/b22ade829398b315eb32f1ccb83402a7b907578e))
* search public Docker Hub from the docker-image deploy picker ([#815](https://github.com/glincker/levelrail/issues/815)) ([73c588e](https://github.com/glincker/levelrail/commit/73c588ec72a494dc8a182b661657a3dd4e8f2a87))
* security follow-ups, control plane backup stale alert and verify, generated API reference ([#697](https://github.com/glincker/levelrail/issues/697)) ([0a6077c](https://github.com/glincker/levelrail/commit/0a6077c699b85373d7661a19f4f19a701a20b8e4))
* server-side audit log search and failed-only filter ([#674](https://github.com/glincker/levelrail/issues/674)) ([6e6fa28](https://github.com/glincker/levelrail/commit/6e6fa280662373935cbebf3a8ddad69d9d258661))
* settings sidebar UX, readable in-app docs, CLI --debug/pagination, 16 more catalog templates ([#912](https://github.com/glincker/levelrail/issues/912)) ([280ffac](https://github.com/glincker/levelrail/commit/280ffac1e001cecda05fd7ed30ad933aee088405))
* show WAF, redirect, and maintenance status on the Domains page ([#843](https://github.com/glincker/levelrail/issues/843)) ([8fb6ea9](https://github.com/glincker/levelrail/commit/8fb6ea9423f442f592042b67560a12db241051d9))
* sidebar visual redesign with a real expandable Projects tree ([#857](https://github.com/glincker/levelrail/issues/857)) ([9918caf](https://github.com/glincker/levelrail/commit/9918caf3ac3e7a8e1af7b40f15209ba621344380))
* skeleton-first loading states across remaining detail and settings routes ([#847](https://github.com/glincker/levelrail/issues/847)) ([46f5d5e](https://github.com/glincker/levelrail/commit/46f5d5ec8b571df2f1ab4427beba779ef363943f))
* SLO burn-rate auto-rollback with auto, dry-run, and pause-for-human modes ([#810](https://github.com/glincker/levelrail/issues/810)) ([ead450e](https://github.com/glincker/levelrail/commit/ead450ecb8548be119a452966086635a293acb5f))
* structured deploy failure object across API, CLI and MCP ([#761](https://github.com/glincker/levelrail/issues/761)) ([bc1b37a](https://github.com/glincker/levelrail/commit/bc1b37ad552146a21e39afe4f138369be3a35ea9))
* supply chain visibility per deploy (SBOM, optional scan gate) ([#743](https://github.com/glincker/levelrail/issues/743)) ([d1c2a70](https://github.com/glincker/levelrail/commit/d1c2a700f7fffea33ed71353be62f1fc93ab14b6))
* support connecting multiple GitHub orgs to the GitHub App ([#958](https://github.com/glincker/levelrail/issues/958)) ([cab91b7](https://github.com/glincker/levelrail/commit/cab91b7883cee5cca89c69f16e6c69a04944c780))
* support MariaDB in the slow query log viewer ([#858](https://github.com/glincker/levelrail/issues/858)) ([31093a3](https://github.com/glincker/levelrail/commit/31093a34f03d83399ca2e5c833018dd139bba2a4))
* surface cross-node ingress unreachability instead of failing silently ([#933](https://github.com/glincker/levelrail/issues/933)) ([ffeca7b](https://github.com/glincker/levelrail/commit/ffeca7b92d21ccaf10e4bf3d14c641fe82d0afd8))
* surface IAM/registry in top nav, real skeletons on detail pages ([#842](https://github.com/glincker/levelrail/issues/842)) ([26f737c](https://github.com/glincker/levelrail/commit/26f737cff34fd7e4fe9ae1d9de8e2d8760aca26b))
* tiered deploy previews with a free metadata default ([#736](https://github.com/glincker/levelrail/issues/736)) ([92f2913](https://github.com/glincker/levelrail/commit/92f2913dd4a5c2209d3f4f26cd1f60f6495e8ff5))
* **toast:** wire navigable actions into high-value toasts ([#952](https://github.com/glincker/levelrail/issues/952)) ([510fe7a](https://github.com/glincker/levelrail/commit/510fe7ad323d2cd42245758c7dcbed546b8848e7))
* unify brand to petrol-blue, redesign docs homepage, bring glinui tokens to web ([#909](https://github.com/glincker/levelrail/issues/909)) ([9e2ff11](https://github.com/glincker/levelrail/commit/9e2ff11ef4a65ed136609962b41c7195baa288bb))
* unify wizard step chrome across setup and node wizards ([#849](https://github.com/glincker/levelrail/issues/849)) ([d2a19fe](https://github.com/glincker/levelrail/commit/d2a19fe42a0c429ce5d3930cdd80e13af70b5b88))
* update channel settings, scheduled check, and version-skew notice ([#866](https://github.com/glincker/levelrail/issues/866)) ([6edcdd7](https://github.com/glincker/levelrail/commit/6edcdd79cb9029b1518b46b8fc81b0395d343ba9))
* wait_for_deploy and plan_change for the agent layer ([#766](https://github.com/glincker/levelrail/issues/766)) ([6576abb](https://github.com/glincker/levelrail/commit/6576abb3d74c3ec50a01d3b17fbb6bf4e687c3bf))
* wave 3 (changelog, API explorer, cost estimator, templates, push, env diff, topology, forecast, chat approvals) ([#890](https://github.com/glincker/levelrail/issues/890)) ([35ef71e](https://github.com/glincker/levelrail/commit/35ef71e3968533b54f5f6285a83b3d2ea456834a))
* wave 3 agent surface (experimental gate, failure classes, failure view, agent loop e2e, launch docs) ([#772](https://github.com/glincker/levelrail/issues/772)) ([8a39249](https://github.com/glincker/levelrail/commit/8a3924966819b0989c77399e6d79790e25095c29))
* **web:** add brand logos for 5 of the selfhosted4 templates ([#812](https://github.com/glincker/levelrail/issues/812)) ([4a73fe2](https://github.com/glincker/levelrail/commit/4a73fe2706251405360edab05d1f5a6d003ad102))
* weekly GHCR cleanup for orphaned untagged image versions ([#864](https://github.com/glincker/levelrail/issues/864)) ([001a5c9](https://github.com/glincker/levelrail/commit/001a5c95ae6795a6993f243a6df5f51e5d322c5f))
* wire queue, cancel and digest rollback into the deployments page ([#750](https://github.com/glincker/levelrail/issues/750)) ([42018aa](https://github.com/glincker/levelrail/commit/42018aacb754d18cccf93302630462d94827a90e))
* wire up support@levelrail.com and support@glinr.com contacts ([#827](https://github.com/glincker/levelrail/issues/827)) ([e4a6f1d](https://github.com/glincker/levelrail/commit/e4a6f1d384dc036e834ce14212618efb81a070ce))


### Bug Fixes

* [HIGH] ssrf in http log drain sinks ([#894](https://github.com/glincker/levelrail/issues/894)) ([db5a4a4](https://github.com/glincker/levelrail/commit/db5a4a4313abc0a25dcca215284a90565e7ae076))
* [HIGH] ssrf in http log drains ([#688](https://github.com/glincker/levelrail/issues/688)) ([8b1e58a](https://github.com/glincker/levelrail/commit/8b1e58a0bd855f791911b18fe57a97bec2e8e6e4))
* accessibility and baseline-ui pass on the beta feature wave ([#887](https://github.com/glincker/levelrail/issues/887)) ([8236001](https://github.com/glincker/levelrail/commit/82360015f61fcc264cb5cc244e156c1cba15ac44))
* accessibility pass on status, log viewer and node events, plus component tests ([#681](https://github.com/glincker/levelrail/issues/681)) ([ebc7b88](https://github.com/glincker/levelrail/commit/ebc7b888003c31664646413cbbb3436d0408c7cc))
* acknowledge GitHub ping events on the git webhook route ([#932](https://github.com/glincker/levelrail/issues/932)) ([049af7d](https://github.com/glincker/levelrail/commit/049af7dcf7fab7d62c293889a9603e8cbda36c78))
* add bearer-compatible /auth/whoami so auth whoami works with API tokens ([#966](https://github.com/glincker/levelrail/issues/966)) ([4a19bd2](https://github.com/glincker/levelrail/commit/4a19bd27a3cc908cce68bfc6efa35075130c5636))
* address SonarCloud gate findings on overnight2 ([#804](https://github.com/glincker/levelrail/issues/804)) ([e628a53](https://github.com/glincker/levelrail/commit/e628a5390c7eaea18414a365a595b451a701b29c))
* bound agent gRPC GracefulStop so upgrades stop blocking ingress ([#943](https://github.com/glincker/levelrail/issues/943)) ([e042b72](https://github.com/glincker/levelrail/commit/e042b7231b740a48ac8ef1f36240eb55d4d8feaf))
* bridge managed databases onto an app's own network ([#937](https://github.com/glincker/levelrail/issues/937)) ([f2b7b00](https://github.com/glincker/levelrail/commit/f2b7b00cf758d9b6478350988484326370572e38))
* cache-bust the favicon so a redeploy actually shows the new one ([#877](https://github.com/glincker/levelrail/issues/877)) ([42066d8](https://github.com/glincker/levelrail/commit/42066d87ac6e21ea80b16ef749393bbc0f3b56aa))
* cap API token abilities to the caller's own, add route guard test ([#689](https://github.com/glincker/levelrail/issues/689)) ([6ec382b](https://github.com/glincker/levelrail/commit/6ec382bf4a4c675b6f3ba24d541bcc3e880ecac8))
* **catalog:** correct pairdrop image tag, 1.19.0-ls94 does not exist ([#961](https://github.com/glincker/levelrail/issues/961)) ([ef8681d](https://github.com/glincker/levelrail/commit/ef8681d785a28158ee22e21d024fcd221d47f582))
* change correlation and SLO burn review follow-ups ([#746](https://github.com/glincker/levelrail/issues/746)) ([a83636b](https://github.com/glincker/levelrail/commit/a83636b9dfb3c027270c80e453ae246fd46ace78))
* close a status race in SSH node provisioning ([#863](https://github.com/glincker/levelrail/issues/863)) ([1bd5e1f](https://github.com/glincker/levelrail/commit/1bd5e1ff29e4f8517112b2a7d7cdc79112244b77))
* collapse long always-visible prose into on-demand InfoTip ([#903](https://github.com/glincker/levelrail/issues/903)) ([e8924e5](https://github.com/glincker/levelrail/commit/e8924e589b839e9197a80490fcd3dcfdd41758a7))
* confirm dialog for deploy cancel, aria-hidden on status header icon ([#895](https://github.com/glincker/levelrail/issues/895)) ([0f334c3](https://github.com/glincker/levelrail/commit/0f334c3fd20b7f4cefcf8376d6b6563b765e002e))
* CPU percent always reads near zero on some Docker installs ([#904](https://github.com/glincker/levelrail/issues/904)) ([9ba5d91](https://github.com/glincker/levelrail/commit/9ba5d91905153c68a543d814afdfaad910cdb967))
* dashboard review follow-ups (health link, fallback url, unhealthy diagnosis, cleanup card, read on open, lazy row metrics, stop polling on 404/501) ([#722](https://github.com/glincker/levelrail/issues/722)) ([62f8772](https://github.com/glincker/levelrail/commit/62f8772dce1420ab2038a4d43bc97998e26c22bb))
* dashboard visual polish across metric tiles, node providers, and domains ([#856](https://github.com/glincker/levelrail/issues/856)) ([a1b5bd5](https://github.com/glincker/levelrail/commit/a1b5bd59d245e93ffd58db38eea20458fa7b91b5))
* deploy preview review follow-ups (opt-out, deletion, labeling races) ([#733](https://github.com/glincker/levelrail/issues/733)) ([ac7c712](https://github.com/glincker/levelrail/commit/ac7c712b1078c198a8497f5b32a1a3632ed05d85))
* deployments page review followups (pinned redeploy, confirm copy, deep link, retry loop) ([#730](https://github.com/glincker/levelrail/issues/730)) ([411b06f](https://github.com/glincker/levelrail/commit/411b06fc345dd2b1ad6bc7064c8c89d6e78af64f))
* deployments preview follow-ups ([#739](https://github.com/glincker/levelrail/issues/739)) ([94f0b68](https://github.com/glincker/levelrail/commit/94f0b683a23ae5cd2a4f7d1c43c0d669bdf00933))
* deployments review follow-ups (per-event visibility, old held in needs_attention, rollback and live precision) ([#726](https://github.com/glincker/levelrail/issues/726)) ([f75cd01](https://github.com/glincker/levelrail/commit/f75cd0159bac816efcd95abd1f0bae8375b9b4e2))
* detect actually-open dialogs, not closed-but-mounted ones ([#820](https://github.com/glincker/levelrail/issues/820)) ([9f99fdf](https://github.com/glincker/levelrail/commit/9f99fdfdeee5737df08edb671739b5c8cf503d3e))
* Docker web-build symlinks, stop forcing full CI on every main push ([#911](https://github.com/glincker/levelrail/issues/911)) ([7a12fa2](https://github.com/glincker/levelrail/commit/7a12fa2d16effac1001595ccf001c8eca517ae23))
* **docs:** footer giant mark position, mobile overflow, and scroll reveal ([#875](https://github.com/glincker/levelrail/issues/875)) ([5b92e88](https://github.com/glincker/levelrail/commit/5b92e8851fa2e52037bef7ae7df9afd8c78172f9))
* **docs:** keep hero stars twinkling instead of fading to black, pause offscreen ([#874](https://github.com/glincker/levelrail/issues/874)) ([b17ec7e](https://github.com/glincker/levelrail/commit/b17ec7ea11faedb99086657750eb959b8e2316ff))
* drop --delete-branch from dependabot auto-merge, incompatible with the merge queue ([#906](https://github.com/glincker/levelrail/issues/906)) ([698b1c2](https://github.com/glincker/levelrail/commit/698b1c22c6f2fce052f9a7e03fd00afd4e124eb1))
* extend pre-commit comment-density check to web/*.ts and *.tsx ([#910](https://github.com/glincker/levelrail/issues/910)) ([653bcca](https://github.com/glincker/levelrail/commit/653bccac7207d6263c594bfbadc07b63e99dd921))
* force vite to apply CJS interop to mermaid's fastdom dep ([#831](https://github.com/glincker/levelrail/issues/831)) ([fe22464](https://github.com/glincker/levelrail/commit/fe22464a16f43552148e8a22ff2d087ceb698cac))
* gate ingress routing and deploy-attempt status on real readiness (F-002) ([#774](https://github.com/glincker/levelrail/issues/774)) ([93b6044](https://github.com/glincker/levelrail/commit/93b6044f1789be493ce4ebdae182dc6a7428d4cd))
* GitHub App manifest redirect blocked by its own CSP ([#929](https://github.com/glincker/levelrail/issues/929)) ([c21480a](https://github.com/glincker/levelrail/commit/c21480a80d3a8b3b43f0ef92e93dfb19dc32e49b))
* hugging face preflight review follow-ups (docker disk, per-GPU fit, gated ollama, file lookup, cache key, UI) ([#747](https://github.com/glincker/levelrail/issues/747)) ([bed5fe6](https://github.com/glincker/levelrail/commit/bed5fe6e11140812d41bf6c2683e00d233fd7570))
* IaC env placeholders require an explicit allowlist and triage of open CodeQL alerts ([#717](https://github.com/glincker/levelrail/issues/717)) ([27b15db](https://github.com/glincker/levelrail/commit/27b15dbeda7c1bbf0f7ddb98a6fb666399a3b62d))
* IAM scoping for app routes, review findings, load balancers and pipelines overview pages, salvaged Jules tests ([#708](https://github.com/glincker/levelrail/issues/708)) ([3a242b0](https://github.com/glincker/levelrail/commit/3a242b071fd4af63a369434772d19225c05b2187))
* judge deleted-app approvals by IAM instead of hiding them ([#732](https://github.com/glincker/levelrail/issues/732)) ([6020a25](https://github.com/glincker/levelrail/commit/6020a25d49e2b830988d6033cd32730cfb75edec))
* launch wave 1 (nightly, CodeQL, agent-core MCP profile, env tools, VPS smoke) ([#759](https://github.com/glincker/levelrail/issues/759)) ([eb1b60c](https://github.com/glincker/levelrail/commit/eb1b60ccc4ee53c3ebbc8d91829e5319ddc52f38))
* load balancer page review followups (safe export commands, no default probe, retry 0, serialized saves, estimated shares) ([#723](https://github.com/glincker/levelrail/issues/723)) ([8221d18](https://github.com/glincker/levelrail/commit/8221d18257fbd981daf940d1a53b7aa4538bf15d))
* make update preflight checks respect the configured channel ([#942](https://github.com/glincker/levelrail/issues/942)) ([c93065b](https://github.com/glincker/levelrail/commit/c93065ba832e8cfed61333f462b2c4ed13d420d8))
* mesh placement bug, safe SQLite volume backups, settings sidebar ([#880](https://github.com/glincker/levelrail/issues/880)) ([c944cd1](https://github.com/glincker/levelrail/commit/c944cd1bce86db6ce28867063830dffa05cfe130))
* node provisioning follow-up fixes from post-merge review ([#779](https://github.com/glincker/levelrail/issues/779)) ([fc0d798](https://github.com/glincker/levelrail/commit/fc0d7983911ea224cb5ee87c180b27577ed8e529))
* paint the hero WebGL field's first frame unconditionally ([#833](https://github.com/glincker/levelrail/issues/833)) ([e878a2c](https://github.com/glincker/levelrail/commit/e878a2cc49f5d162dcf3bfd11d5fa1ed2bc0b74b))
* passkey login backup-eligible flag (supersedes [#941](https://github.com/glincker/levelrail/issues/941)) ([#947](https://github.com/glincker/levelrail/issues/947)) ([d1376e1](https://github.com/glincker/levelrail/commit/d1376e189f607c09882816a8dab42b32826c4747))
* pin the e2e PITR minio image and skip when the registry is unavailable ([#698](https://github.com/glincker/levelrail/issues/698)) ([344f634](https://github.com/glincker/levelrail/commit/344f634b71a70dbc2314ce2f19ce83bc885473c0))
* pipeline script injection, IAM and stream re-auth gaps, secret binding, gateway limits, MCP safety, container hardening, signed releases ([#709](https://github.com/glincker/levelrail/issues/709)) ([53c0f0e](https://github.com/glincker/levelrail/commit/53c0f0edb5b18da90810736e1c90b36ad1fbafca))
* point MinIO template at its still-public registry path ([#913](https://github.com/glincker/levelrail/issues/913)) ([ccfbc04](https://github.com/glincker/levelrail/commit/ccfbc047c0a3b7266e7b8d868c96faa4a4f694ef))
* preview hardening and agent-core profile follow-ups ([#771](https://github.com/glincker/levelrail/issues/771)) ([07e7b5a](https://github.com/glincker/levelrail/commit/07e7b5a10bd9db86beeceed74839f20131864ed4))
* preview tiers review follow-ups (card kept on failure, public-domain Host, bounded thumbs) ([#738](https://github.com/glincker/levelrail/issues/738)) ([1ec9fae](https://github.com/glincker/levelrail/commit/1ec9faecdbb8f2c450a0d3b6e51d8346eaff1142))
* read host memory on macOS and report unsupported platforms cleanly instead of a raw /proc error ([#714](https://github.com/glincker/levelrail/issues/714)) ([58e02e1](https://github.com/glincker/levelrail/commit/58e02e15eff2424f309601e7c34072e454da847d))
* recover two commits orphaned by an earlier merge-queue timing race ([#865](https://github.com/glincker/levelrail/issues/865)) ([58efe53](https://github.com/glincker/levelrail/commit/58efe53ba2a7390da32207f6bf2c4ad052c9a8a5))
* reject a deploy or rollback while one is already running ([#934](https://github.com/glincker/levelrail/issues/934)) ([64c70cd](https://github.com/glincker/levelrail/commit/64c70cd5c4246bfd99b51cb0c50e3ba395870c03))
* reject a second concurrent manual build of the same app, add deploy pipeline failure-mode tests ([#692](https://github.com/glincker/levelrail/issues/692)) ([873da2e](https://github.com/glincker/levelrail/commit/873da2ef69cde16760e1558dc5de6cde8209c59d))
* reject noncanonical upstream ids and clear admin state when a load balancer is removed ([#720](https://github.com/glincker/levelrail/issues/720)) ([bc47eb7](https://github.com/glincker/levelrail/commit/bc47eb76b17bb79ecf8120c4e077af204842959e))
* remove duplicate backup_history index migration ([#788](https://github.com/glincker/levelrail/issues/788)) ([2e18bb3](https://github.com/glincker/levelrail/commit/2e18bb33a7f40d23429ab6b005e235a9db6c3268))
* remove duplicate backup_history migration and quote colons in docs frontmatter ([#790](https://github.com/glincker/levelrail/issues/790)) ([1d8af25](https://github.com/glincker/levelrail/commit/1d8af25eebac8fac8d1376a864a0ea4ac3f79166))
* remove unresolved merge markers from main's api-reference.md ([#900](https://github.com/glincker/levelrail/issues/900)) ([a45d8d4](https://github.com/glincker/levelrail/commit/a45d8d40fa4f11d57339056122f6ebb031fdc315))
* render README badges, add logo, restore merged README structure ([#967](https://github.com/glincker/levelrail/issues/967)) ([ce73c6d](https://github.com/glincker/levelrail/commit/ce73c6d79047cfeb6af63d8e4d6138888e37fbe2))
* renumber the deploy approval options migration to 0144, it collided with the status page migration at 0142 ([#716](https://github.com/glincker/levelrail/issues/716)) ([a69d31d](https://github.com/glincker/levelrail/commit/a69d31d71327d8df81935997df290a018164df63))
* replace window.confirm with the standard delete-confirm dialog ([#800](https://github.com/glincker/levelrail/issues/800)) ([9cd8414](https://github.com/glincker/levelrail/commit/9cd8414ff0658918aa195a39cb0c25dea138d5bb))
* resolve database env vars to mesh DNS names, not container names ([#816](https://github.com/glincker/levelrail/issues/816)) ([dbb3ee5](https://github.com/glincker/levelrail/commit/dbb3ee58a8675a6da7a219eea831bed9d6b50793))
* resolve migration 0135 number collision ([#787](https://github.com/glincker/levelrail/issues/787)) ([5bad98b](https://github.com/glincker/levelrail/commit/5bad98bcbe7050e613a7e3d1d6421e37de544380))
* resolve non-default branch refs in manual build triggers ([#930](https://github.com/glincker/levelrail/issues/930)) ([dd1559b](https://github.com/glincker/levelrail/commit/dd1559ba3245561bb30c793114166f9451a6d2e8))
* reuse existing badge variant, add inferable name defaults ([#797](https://github.com/glincker/levelrail/issues/797)) ([30e4fed](https://github.com/glincker/levelrail/commit/30e4fed638223e7da67cb29e2995e9ed6fd78f46))
* reuse stored git-source token, merge ingress settings on set ([#928](https://github.com/glincker/levelrail/issues/928)) ([1d137c7](https://github.com/glincker/levelrail/commit/1d137c7b7c1bfd33b1b314e8dfb7b2e2f4a32bbe))
* review follow-ups for path filters and forge status reporting ([#748](https://github.com/glincker/levelrail/issues/748)) ([b51f62a](https://github.com/glincker/levelrail/commit/b51f62a35a45ad7954b5ad9df9c62ffb594d1ebe))
* scope cross-app list endpoints to apps the caller can read ([#734](https://github.com/glincker/levelrail/issues/734)) ([628a001](https://github.com/glincker/levelrail/commit/628a0014132a6c459f2cb8c76e2fe1a272bef1d5))
* scope failed deploys and deploy approvals lists to readable apps ([#729](https://github.com/glincker/levelrail/issues/729)) ([bbb6bf9](https://github.com/glincker/levelrail/commit/bbb6bf9df0f902ce930abc89b522b19f6172519b))
* scope lint cache per worktree, harden AI-attribution check ([#793](https://github.com/glincker/levelrail/issues/793)) ([467e1cf](https://github.com/glincker/levelrail/commit/467e1cf21020ce87757dce06cd8b015e02455349))
* security and correctness findings from review of [#711](https://github.com/glincker/levelrail/issues/711) ([#713](https://github.com/glincker/levelrail/issues/713)) ([6c6b05f](https://github.com/glincker/levelrail/commit/6c6b05fc983a99adafc793124dfa6574415a0f45))
* security hardening (log redaction, login timing, CSP) ([#885](https://github.com/glincker/levelrail/issues/885)) ([789a066](https://github.com/glincker/levelrail/commit/789a0669bf04f0866e7bec85616a67feb1f92e37))
* signal agents to close their session stream on shutdown ([#953](https://github.com/glincker/levelrail/issues/953)) ([4ce0a8d](https://github.com/glincker/levelrail/commit/4ce0a8dffebb225fe4e7f054a6eb6c4e8af9bb79))
* silence shellcheck SC2016 false positive in install.sh test ([#789](https://github.com/glincker/levelrail/issues/789)) ([607f567](https://github.com/glincker/levelrail/commit/607f56781b782a01db8c5fe85ea3b3b6c4f6b73d))
* sort beta releases by publish time, not list order ([#931](https://github.com/glincker/levelrail/issues/931)) ([b6e5f99](https://github.com/glincker/levelrail/commit/b6e5f99a0fce2632666a526415c80113ebf7a09e))
* static-site CLI gaps, framework detection, webhook URL, git import (F-017/F-018/F-020/F-021/F-022/F-023) ([#778](https://github.com/glincker/levelrail/issues/778)) ([db8c4c7](https://github.com/glincker/levelrail/commit/db8c4c71d4ee9946c59d0e5b68fc1f53d4665c67))
* stop forcing the favicon mark to look small ([#876](https://github.com/glincker/levelrail/issues/876)) ([1cf68b9](https://github.com/glincker/levelrail/commit/1cf68b95f9f53db57a0ad80e5b1e987c24aed8ec))
* stop rebuilding Docker images on every push to main ([#946](https://github.com/glincker/levelrail/issues/946)) ([bdaa149](https://github.com/glincker/levelrail/commit/bdaa14992a10912553f68ac2369b5a146246f6ee))
* stop reporting a cross-node domain app as Healthy ([#948](https://github.com/glincker/levelrail/issues/948)) ([045feaf](https://github.com/glincker/levelrail/commit/045feaf68882105143a5a146d16d35eb7694c4ed))
* stop showing a dead container's logs as live in blue-green overlaps ([#923](https://github.com/glincker/levelrail/issues/923)) ([6b4ca5f](https://github.com/glincker/levelrail/commit/6b4ca5f2525ef059ccf4f7b378df29a83d55e376))
* stop showing add-tag control on every app tab ([#920](https://github.com/glincker/levelrail/issues/920)) ([b5bfd35](https://github.com/glincker/levelrail/commit/b5bfd351299f0e7425b479563a6cba917310a68a))
* stop squeezing the template catalog into a narrow fullscreen column ([#845](https://github.com/glincker/levelrail/issues/845)) ([245e44a](https://github.com/glincker/levelrail/commit/245e44aaeb05699b5f9ba787e8a4cad9dded450f))
* supply chain gate review follow-ups ([#749](https://github.com/glincker/levelrail/issues/749)) ([72a4d75](https://github.com/glincker/levelrail/commit/72a4d75b5c348a9795e556ecabc2bf412a960dc1))
* unbounded scoped backup paging and case-insensitive cert domain ownership ([#735](https://github.com/glincker/levelrail/issues/735)) ([c53f832](https://github.com/glincker/levelrail/commit/c53f8329439afad17a7099766df70538e50b96a1))


### Performance

* batch environment lookups in GET /api/v1/apps ([#955](https://github.com/glincker/levelrail/issues/955)) ([250a526](https://github.com/glincker/levelrail/commit/250a526603e86dde811c96f252ea77d789a7f477))
* batch SQLite telemetry inserts using json_each ([#881](https://github.com/glincker/levelrail/issues/881)) ([200080e](https://github.com/glincker/levelrail/commit/200080e9a1140051f7986853844df181ba1c0da3))
* batch TLS secret lookups in GET /api/v1/databases ([#956](https://github.com/glincker/levelrail/issues/956)) ([1e6b7da](https://github.com/glincker/levelrail/commit/1e6b7da4bab4cc471e8a28fb0b4bea10dc4a5347))
* cover webhook delivery pagination with a composite index ([#957](https://github.com/glincker/levelrail/issues/957)) ([d1c80db](https://github.com/glincker/levelrail/commit/d1c80db1c7fa7117508f6ad9d59da1dd4ceac874))
* idle footprint benchmark, cached Docker disk usage, single container list per suspended reconcile ([#695](https://github.com/glincker/levelrail/issues/695)) ([a1a52fc](https://github.com/glincker/levelrail/commit/a1a52fcb48a18828078bfb45aec0146c19abd265))
* index backup_history by started_at ([#705](https://github.com/glincker/levelrail/issues/705)) ([849bbbb](https://github.com/glincker/levelrail/commit/849bbbb2c5faec5ad08c9f27de94d2bbf2e7293d))
* optimize get conditions for controllers query ([#791](https://github.com/glincker/levelrail/issues/791)) ([3d77994](https://github.com/glincker/levelrail/commit/3d77994907632b327c7089c0de69f3b2ccbebc96))
* optimize ListAppEvents and ListDeployFreezeWindows IN clauses ([#893](https://github.com/glincker/levelrail/issues/893)) ([704120e](https://github.com/glincker/levelrail/commit/704120e6e657dbb79d5f8f708cb585fe09e9e104))
* Skip weekend run ([#724](https://github.com/glincker/levelrail/issues/724)) ([e0097fd](https://github.com/glincker/levelrail/commit/e0097fd84bfbb355bf2cb5202d0bbadf5bcdfed3))
* split internal/api test shard from 3 to 4 in fast CI lane ([#795](https://github.com/glincker/levelrail/issues/795)) ([2285c44](https://github.com/glincker/levelrail/commit/2285c44cc370b7b6e4fd40f26f5035aae163b28f))
* use json_each for SQLite IN clauses ([#802](https://github.com/glincker/levelrail/issues/802)) ([f79f4cf](https://github.com/glincker/levelrail/commit/f79f4cf7a84aec4bbd7e71ada0804e1488e70e1d))


### Documentation

* add a serif pull-quote accent card to the homepage ([#836](https://github.com/glincker/levelrail/issues/836)) ([9d541c5](https://github.com/glincker/levelrail/commit/9d541c59676b6d6fcf0a694d513f0ee6f1e66a92))
* add a who-this-is-for page grounded in shipped features ([#915](https://github.com/glincker/levelrail/issues/915)) ([f310604](https://github.com/glincker/levelrail/commit/f3106041907897172fcefae8f22115f4fbf33a72))
* add credibility content to homepage ([#835](https://github.com/glincker/levelrail/issues/835)) ([a6197d4](https://github.com/glincker/levelrail/commit/a6197d47bdeb5dafdb6424ea797070ceb48f58e9))
* add feature status page with per-area evidence and labels ([#756](https://github.com/glincker/levelrail/issues/756)) ([3614774](https://github.com/glincker/levelrail/commit/36147748e577fe89c74f3e8e4317c1e201f80773))
* add full template catalog page ([#916](https://github.com/glincker/levelrail/issues/916)) ([8abfbfd](https://github.com/glincker/levelrail/commit/8abfbfdb1a89d4829e6c1e3cf5735e163407775f))
* add metallic headline gradient to homepage hero ([#829](https://github.com/glincker/levelrail/issues/829)) ([04e59aa](https://github.com/glincker/levelrail/commit/04e59aaab04ab6f872657b2e94e324207fe0f699))
* add real mermaid architecture diagrams to 16 pages ([#852](https://github.com/glincker/levelrail/issues/852)) ([886f2f6](https://github.com/glincker/levelrail/commit/886f2f62c3dbf2cd127e975768365e4d3806eacb))
* apply the pending corrections from feature-status.md's audit ([#917](https://github.com/glincker/levelrail/issues/917)) ([36f96b1](https://github.com/glincker/levelrail/commit/36f96b164cb15e8989ee0848e9c6ff7bb23e9285))
* capture and embed load balancer, app overview, and network screenshots ([#854](https://github.com/glincker/levelrail/issues/854)) ([9a59638](https://github.com/glincker/levelrail/commit/9a59638db466c8ecf242fe7f09bd6aea0acee9f5))
* clarify the dashboard port isn't always 8080 ([#927](https://github.com/glincker/levelrail/issues/927)) ([01defc5](https://github.com/glincker/levelrail/commit/01defc57c77b489be71d64f70b30c74ef02b4060))
* embed dashboard screenshots across guides ([#965](https://github.com/glincker/levelrail/issues/965)) ([348ba27](https://github.com/glincker/levelrail/commit/348ba273b9ead75d236251af2f232e333237e1c5))
* explain mesh DNS resolution for cross-node database connections ([#817](https://github.com/glincker/levelrail/issues/817)) ([afe8887](https://github.com/glincker/levelrail/commit/afe8887942d2476b6e02cce3b04466a1fdcf9cca))
* fill network topology and connections gaps, tighten onboarding ([#825](https://github.com/glincker/levelrail/issues/825)) ([7827c68](https://github.com/glincker/levelrail/commit/7827c68bfb1870cba8faaed18b4a4923fc11fca0))
* fix llms.txt domain, add sitemap lastmod/priority, per-page OG image ([#837](https://github.com/glincker/levelrail/issues/837)) ([a76ac53](https://github.com/glincker/levelrail/commit/a76ac5305e38e006bb04a7cccf3a4f43e3806190))
* lead git-integrations, templates, feature-flags, and projects pages with user tasks ([#853](https://github.com/glincker/levelrail/issues/853)) ([233b330](https://github.com/glincker/levelrail/commit/233b330731eb2ec5463eaeecc53f888eb7f4d5fd))
* lead with user tasks instead of implementation details ([#841](https://github.com/glincker/levelrail/issues/841)) ([42beee7](https://github.com/glincker/levelrail/commit/42beee76fc346341e115f67f4322343c2355e7b5))
* new Accordion/Steps/Tabs/InlineToc components, trim filler prose ([#944](https://github.com/glincker/levelrail/issues/944)) ([8268e45](https://github.com/glincker/levelrail/commit/8268e45abcdbaabf3a1a051bdb69f43c8b8fbe9b))
* note APP_AGENT_ADVERTISE_HOST requirement for real node enrollment ([#780](https://github.com/glincker/levelrail/issues/780)) ([d0f5a28](https://github.com/glincker/levelrail/commit/d0f5a285d32d3d195365ac8c0a318cbea3ee4175))
* polish homepage cohesion across tonight's content passes ([#839](https://github.com/glincker/levelrail/issues/839)) ([2b7f488](https://github.com/glincker/levelrail/commit/2b7f48801773cfe522bd37c7be6d3b80de120556))
* record the docs site's amber accent as a deliberate second brand color ([#879](https://github.com/glincker/levelrail/issues/879)) ([3b23cae](https://github.com/glincker/levelrail/commit/3b23cae68b14e58d7260512755ea5ef7e6e335f0))
* redesign homepage with bento feature grid and real visual identity ([#828](https://github.com/glincker/levelrail/issues/828)) ([444ebd4](https://github.com/glincker/levelrail/commit/444ebd48dcbc6705a7bf48d846e38e9bd8f1a025))
* refresh roadmap, feature catalog, README status and CLI reference ([#676](https://github.com/glincker/levelrail/issues/676)) ([5ff9db3](https://github.com/glincker/levelrail/commit/5ff9db3c1a0ed1cad820b1a65efad999461fffd5))
* remove GitHub star count from homepage trust strip ([#846](https://github.com/glincker/levelrail/issues/846)) ([a3b9dd2](https://github.com/glincker/levelrail/commit/a3b9dd2e28ecda9f4f2e850d63e9db7b2a815f2b))
* render mermaid diagrams, search body text, rewrite operator-facing content ([#777](https://github.com/glincker/levelrail/issues/777)) ([5b42794](https://github.com/glincker/levelrail/commit/5b42794325664e96a76308e34febaa004a346dc1))
* rewrite README, getting started, installing, architecture, docs index ([#964](https://github.com/glincker/levelrail/issues/964)) ([d3a59ab](https://github.com/glincker/levelrail/commit/d3a59ab2879eeef690cbd90564d5514287431602))
* serve install.sh from levelrail.com instead of raw GitHub URL ([#830](https://github.com/glincker/levelrail/issues/830)) ([86bab58](https://github.com/glincker/levelrail/commit/86bab580fa10e88e44764f7608fb03a2f1270ce1))
* strip inline implementation names from resilience, DR, and backups pages ([#851](https://github.com/glincker/levelrail/issues/851)) ([e6a3a12](https://github.com/glincker/levelrail/commit/e6a3a129d8cf3ec6bdf91ae59caf5677e1595f76))
* sync template catalog count to 311 everywhere ([#968](https://github.com/glincker/levelrail/issues/968)) ([36941be](https://github.com/glincker/levelrail/commit/36941be91f9a1d9854b2b1d185f53da44c917d05))

## [0.2.0-beta.14](https://github.com/glincker/levelrail/compare/v0.2.0-beta.13...v0.2.0-beta.14) (2026-09-23)


### Bug Fixes

* resolve three-way migration 0119 collision and a test fake left stale after a parallel merge ([#659](https://github.com/glincker/levelrail/issues/659)) ([25e9ea5](https://github.com/glincker/levelrail/commit/25e9ea5259178e4a69ac132eda53dea58593db85))

## [0.2.0-beta.13](https://github.com/glincker/levelrail/compare/v0.2.0-beta.12...v0.2.0-beta.13) (2026-09-23)


### Features

* branch-scoped env var overrides for preview deploys ([#632](https://github.com/glincker/levelrail/issues/632)) ([2c9930b](https://github.com/glincker/levelrail/commit/2c9930baa02b43d7afd733767c20a4bb335becf0))
* per-app integrations catalog (PostHog, Sentry, Datadog, and more) ([#647](https://github.com/glincker/levelrail/issues/647)) ([ae6ffdd](https://github.com/glincker/levelrail/commit/ae6ffddfd238a670913f21ae0c6483f25e93b3b8))
* pre-flight framework detection and live deploy step feed ([#648](https://github.com/glincker/levelrail/issues/648)) ([9f01182](https://github.com/glincker/levelrail/commit/9f011820df1559a0dbe19010a9c11168832cb87f))

## [0.2.0-beta.12](https://github.com/glincker/levelrail/compare/v0.2.0-beta.11...v0.2.0-beta.12) (2026-09-23)


### Features

* unblock Python/Django Railpack deploys ([#623](https://github.com/glincker/levelrail/issues/623)) ([caafa38](https://github.com/glincker/levelrail/commit/caafa38183d599d626da71c6f41f5991fccde09b))


### Bug Fixes

* harden Vikunja and Keycloak catalog templates toward production defaults ([#622](https://github.com/glincker/levelrail/issues/622)) ([999ab87](https://github.com/glincker/levelrail/commit/999ab87fdaf21533d7e5f10f44345ea11c0900db))

## [0.2.0-beta.11](https://github.com/glincker/levelrail/compare/v0.2.0-beta.10...v0.2.0-beta.11) (2026-09-23)


### Bug Fixes

* sort install.sh release list by created_at, not API order ([#619](https://github.com/glincker/levelrail/issues/619)) ([0a14993](https://github.com/glincker/levelrail/commit/0a149931e43e9ffd53c59b5740b3ce36fe6fa035))

## [0.2.0-beta.10](https://github.com/glincker/levelrail/compare/v0.2.0-beta.9...v0.2.0-beta.10) (2026-09-23)


### Bug Fixes

* correct Vikunja and Keycloak catalog templates so they boot ([#615](https://github.com/glincker/levelrail/issues/615)) ([faac7e2](https://github.com/glincker/levelrail/commit/faac7e2ef9dcb6f7312a135729377a33b15ff33a))

## [0.2.0-beta.9](https://github.com/glincker/levelrail/compare/v0.2.0-beta.8...v0.2.0-beta.9) (2026-09-23)


### Bug Fixes

* bundle docs/ into the web build stage of the Docker image ([#611](https://github.com/glincker/levelrail/issues/611)) ([1a1347e](https://github.com/glincker/levelrail/commit/1a1347e956cd54f7bce3a2e05e0d82dd76eda9eb))

## [0.2.0-beta.8](https://github.com/glincker/levelrail/compare/v0.2.0-beta.7...v0.2.0-beta.8) (2026-09-23)


### Features

* https, redirect, status-range and exec health probes; active checks for 71 catalog templates ([#610](https://github.com/glincker/levelrail/issues/610)) ([790496b](https://github.com/glincker/levelrail/commit/790496b6a22d2adb859fbd0c6f57ca60c4eb804e))
* rich release notes, release announcements, and an SEO changelog on the docs site ([#607](https://github.com/glincker/levelrail/issues/607)) ([a324be0](https://github.com/glincker/levelrail/commit/a324be0362e345e91aefad92c7a7eaec7ca94c4b))


### Bug Fixes

* correct install/compose docs and fix doctor port_80 false fail ([#591](https://github.com/glincker/levelrail/issues/591)) ([09c7d6d](https://github.com/glincker/levelrail/commit/09c7d6dd74d9e4da9d3326d9f28be41c1788e5ef))
* resolve high and critical CodeQL alerts (SSRF, email injection, zip slip, path injection, enrollment CA pin) ([#609](https://github.com/glincker/levelrail/issues/609)) ([cd3487c](https://github.com/glincker/levelrail/commit/cd3487cbb42f6601b21933c990e61b17cb6dae26))

## [0.2.0-beta.7](https://github.com/glincker/levelrail/compare/v0.2.0-beta.6...v0.2.0-beta.7) (2026-09-23)


### Features

* setup wizard with live server, domain, git, and first app verification ([#587](https://github.com/glincker/levelrail/issues/587)) ([1fe5d39](https://github.com/glincker/levelrail/commit/1fe5d3974d4225c5ff3ad75329a177e60ee7f426))


### Bug Fixes

* bump dependencies for security advisories ([#583](https://github.com/glincker/levelrail/issues/583)) ([3520017](https://github.com/glincker/levelrail/commit/35200177faea600fb3b831b22a4c13b13314f9a4))

## [0.2.0-beta.6](https://github.com/glincker/levelrail/compare/v0.2.0-beta.5...v0.2.0-beta.6) (2026-09-23)


### Features

* actionable CTAs on System Status, reusable docs help links ([#551](https://github.com/glincker/levelrail/issues/551)) ([fa92d67](https://github.com/glincker/levelrail/commit/fa92d67b14f7188ba6f12a3d3c1df08035b78990))
* add container restart count and build duration metrics ([#560](https://github.com/glincker/levelrail/issues/560)) ([1b278fa](https://github.com/glincker/levelrail/commit/1b278fa3aaba484695ebb97b7f66af4548d0805b))
* clone a whole environment's app set into a new environment ([#562](https://github.com/glincker/levelrail/issues/562)) ([652f31f](https://github.com/glincker/levelrail/commit/652f31f8bd97e31141949ad2a82d8a0b84dfa61a))
* configurable ingress HTTP/HTTPS listen ports ([#556](https://github.com/glincker/levelrail/issues/556)) ([695a603](https://github.com/glincker/levelrail/commit/695a603ff2d9c14b8e2681f12b60ba1348989792))
* detect and clean up orphaned named Docker volumes ([#569](https://github.com/glincker/levelrail/issues/569)) ([84d4fe1](https://github.com/glincker/levelrail/commit/84d4fe1740f2e240f4808545ddb497ad37bc0e31))
* distribute WireGuard mesh config to remote nodes over gRPC ([#564](https://github.com/glincker/levelrail/issues/564)) ([f3c3e67](https://github.com/glincker/levelrail/commit/f3c3e67ad012b9cac6a9ae6911dbb9a93a85734d))
* doctor network, resource, and multi-firewall checks ([#581](https://github.com/glincker/levelrail/issues/581)) ([6cb895a](https://github.com/glincker/levelrail/commit/6cb895a3b4fb563b2a1cbdc766af077d50375767))
* egress allowlist UI on the app network page ([#545](https://github.com/glincker/levelrail/issues/545)) ([80a1c8e](https://github.com/glincker/levelrail/commit/80a1c8e8494d8bc94b9f8581d292abc0444846aa))
* empty states with prerequisite hints and template CTA ([#579](https://github.com/glincker/levelrail/issues/579)) ([73984e2](https://github.com/glincker/levelrail/commit/73984e2079c7d2c7406496c63ea577567d68e79a))
* fleet-wide node CPU/memory/disk utilization view ([#575](https://github.com/glincker/levelrail/issues/575)) ([798b102](https://github.com/glincker/levelrail/commit/798b1024e93fad886ba10d478c6d78ee77d03cab))
* Gitea as a fourth git provider ([#553](https://github.com/glincker/levelrail/issues/553)) ([826df52](https://github.com/glincker/levelrail/commit/826df5242aa09fe2a4b62bf618f39f3e4fd64e52))
* healthchecks and memory advisories for all 129 catalog templates ([#576](https://github.com/glincker/levelrail/issues/576)) ([bbf49b6](https://github.com/glincker/levelrail/commit/bbf49b69ca6909024eb400177c71003d3cb70c1b))
* install works end to end (setup token, HTTP login, installer preflight) ([#582](https://github.com/glincker/levelrail/issues/582)) ([4fc0d1c](https://github.com/glincker/levelrail/commit/4fc0d1cd1348faaea667a206d9cea79186b26370))
* per-app exec/shell access opt-out, defaults enabled ([#542](https://github.com/glincker/levelrail/issues/542)) ([ce7e148](https://github.com/glincker/levelrail/commit/ce7e1487021bb0f6f62084b4f049d87e15c24109))
* per-app outbound network allowlist (egress gateway) ([#543](https://github.com/glincker/levelrail/issues/543)) ([77007eb](https://github.com/glincker/levelrail/commit/77007eba7a1fd85deb3fccf4095954a20d83e142))
* point-in-time restore for Postgres databases ([#566](https://github.com/glincker/levelrail/issues/566)) ([389910c](https://github.com/glincker/levelrail/commit/389910c27c9986eac71117803ea3367c8f2555b7))
* secret age tracking and rotation reminders ([#563](https://github.com/glincker/levelrail/issues/563)) ([afd4b9e](https://github.com/glincker/levelrail/commit/afd4b9e70ef2da812ada7534d5dcd03cfaedce9f))
* slow query log for Postgres/MySQL databases ([#565](https://github.com/glincker/levelrail/issues/565)) ([a27598a](https://github.com/glincker/levelrail/commit/a27598adc2900f15c925846cd83983398112b1a5))
* two-person approval gate for deploys into protected environments ([#567](https://github.com/glincker/levelrail/issues/567)) ([dd6d8dd](https://github.com/glincker/levelrail/commit/dd6d8ddc4503f969ab2bc70b66e019175f358489))
* WireGuard mesh key rotation and peer status visibility ([#561](https://github.com/glincker/levelrail/issues/561)) ([1c59abd](https://github.com/glincker/levelrail/commit/1c59abd4c64262bb03c737f49deacb3d4bf850cc))


### Bug Fixes

* app status rollup, compose service pruning, and group lookup by app name ([#552](https://github.com/glincker/levelrail/issues/552)) ([1d6315f](https://github.com/glincker/levelrail/commit/1d6315f3579fdb17a69e4a4437cf9ab8491433bb))
* confirm detach actions and surface missing success toasts ([#546](https://github.com/glincker/levelrail/issues/546)) ([53f24ea](https://github.com/glincker/levelrail/commit/53f24ea3eda8f0223a094052e9aa7e38ccb16507))
* detect frozen agent processes via heartbeat frames and gRPC keepalive ([#558](https://github.com/glincker/levelrail/issues/558)) ([718b732](https://github.com/glincker/levelrail/commit/718b73282de075b8692d1f96ed579d7bcc796fe9))
* doctor's disk space check shows raw byte counts, not human-readable ([#550](https://github.com/glincker/levelrail/issues/550)) ([7f920ab](https://github.com/glincker/levelrail/commit/7f920abdd55afdfa82413859d31b6f157e85b61f))
* live resource updates fail silently when only memory is set, no swap ([#548](https://github.com/glincker/levelrail/issues/548)) ([a58f2d9](https://github.com/glincker/levelrail/commit/a58f2d91b9dd51627f199a544fc04acd501015cc))
* rate limit the unauthenticated git webhook receiver ([#574](https://github.com/glincker/levelrail/issues/574)) ([81c7b2c](https://github.com/glincker/levelrail/commit/81c7b2c7b459575439fe4b79120a14bc918922ef))
* retry transient SMTP failures for email notification channel ([#559](https://github.com/glincker/levelrail/issues/559)) ([59e4888](https://github.com/glincker/levelrail/commit/59e488803ef68fafe3538efe86bdf7a1e78035f3))
* stop doctor's port 80/443 check from false-failing on its own ingress ([#547](https://github.com/glincker/levelrail/issues/547)) ([7d7649a](https://github.com/glincker/levelrail/commit/7d7649a66181ca722dfb92195c2a6588ef8e397e))
* stop treating unlabeled Docker networks as this instance's own ([#557](https://github.com/glincker/levelrail/issues/557)) ([59144fd](https://github.com/glincker/levelrail/commit/59144fdb55424aeee53150aa7986f83e08c6ec49))
* type errors blocking the real production build (npm run build) ([#549](https://github.com/glincker/levelrail/issues/549)) ([adbf184](https://github.com/glincker/levelrail/commit/adbf1840ed7c634068b55b261a3a6e5a2c489f53))
* wire Bitbucket App secrets manager, OAuth connect was permanently broken ([#555](https://github.com/glincker/levelrail/issues/555)) ([d4d0588](https://github.com/glincker/levelrail/commit/d4d0588ac95871263cbddd459a81079a7bb2702d))

## [0.2.0-beta.5](https://github.com/glincker/levelrail/compare/v0.2.0-beta.4...v0.2.0-beta.5) (2026-09-21)


### Features

* CLI coverage for backup download, database logs, node placement ([#529](https://github.com/glincker/levelrail/issues/529)) ([b843d7c](https://github.com/glincker/levelrail/commit/b843d7c42ed18f9bf7d975a9f8320ab5a495c128))
* CLI coverage for database attachment, manual build trigger, moves, resources, AI settings, git providers ([#536](https://github.com/glincker/levelrail/issues/536)) ([7ef06b0](https://github.com/glincker/levelrail/commit/7ef06b035f63c544662139ebe2c26de556270002))
* per-service readyTimeout override for the reconciler's readiness budget ([#539](https://github.com/glincker/levelrail/issues/539)) ([547c939](https://github.com/glincker/levelrail/commit/547c9396efd101dda43218ed4c1fca604cb7cf45))


### Bug Fixes

* accessibility gaps in form labeling and muted-text contrast ([#528](https://github.com/glincker/levelrail/issues/528)) ([d67ccee](https://github.com/glincker/levelrail/commit/d67cceedf146978306cea37f530afa29bdb4055f))
* classify a pre-port-bind crash as a crash reason, not generic ReadinessFailed ([#535](https://github.com/glincker/levelrail/issues/535)) ([570cf32](https://github.com/glincker/levelrail/commit/570cf326e11ffac55fd5f74244337ee1d4146542))
* enforce required secrets on the build-triggered deploy path, not just webhook ([#541](https://github.com/glincker/levelrail/issues/541)) ([98e963a](https://github.com/glincker/levelrail/commit/98e963a7a210cdc928df9704371155631aa95862))
* extend IAM resource scoping to 79 mutating app and database routes ([#532](https://github.com/glincker/levelrail/issues/532)) ([5775bf7](https://github.com/glincker/levelrail/commit/5775bf744351ada7285e8546f74f15a53aee0976))
* make tag CLI commands consistently take a name, not a mix of name and ID ([#533](https://github.com/glincker/levelrail/issues/533)) ([5bc61e4](https://github.com/glincker/levelrail/commit/5bc61e4889747e9139f60d921863417beeef77e7))
* manual builds tag by resolved commit, pending image never hits Docker ([#530](https://github.com/glincker/levelrail/issues/530)) ([15a9e0d](https://github.com/glincker/levelrail/commit/15a9e0d75c7816de6549819796f6c02c18788635))
* never treat a master key read failure as no key yet ([#522](https://github.com/glincker/levelrail/issues/522)) ([fc5c432](https://github.com/glincker/levelrail/commit/fc5c432673b2f3ff6c275ada319b90f3dd83b830))
* nudge reconciler after a build-triggered deploy completes ([#534](https://github.com/glincker/levelrail/issues/534)) ([74a70fb](https://github.com/glincker/levelrail/commit/74a70fbe78814d0010db36879beef60b586931fb))
* rearm crashloop auto-rollback for a second, different bad deploy ([#540](https://github.com/glincker/levelrail/issues/540)) ([3110d37](https://github.com/glincker/levelrail/commit/3110d373e6f05fd0b54742de3bf0c86682215da6))
* resolve migration number collision at 0106 ([#524](https://github.com/glincker/levelrail/issues/524)) ([5fdbeb3](https://github.com/glincker/levelrail/commit/5fdbeb34191a3d5d9b1fc6a69412620383406490))
* respect prefers-reduced-motion and avoid layout-triggering progress transition ([#531](https://github.com/glincker/levelrail/issues/531)) ([ef93f47](https://github.com/glincker/levelrail/commit/ef93f479593f055f1d0a18c56cea48685ca49c5a))
* scope container and network cleanup to this control plane's own instance ([#537](https://github.com/glincker/levelrail/issues/537)) ([fb289ea](https://github.com/glincker/levelrail/commit/fb289ea3ec6fed9d8beeae651f1f0b9c29c4c6c6))

## [0.2.0-beta.4](https://github.com/glincker/levelrail/compare/v0.2.0-beta.3...v0.2.0-beta.4) (2026-09-20)


### Features

* add curated local AI model templates to the service catalog ([#514](https://github.com/glincker/levelrail/issues/514)) ([1c10f8d](https://github.com/glincker/levelrail/commit/1c10f8d7d1ee7a0a575fa7c5fa7d762d7512663f))
* add domain-level custom error pages ([#511](https://github.com/glincker/levelrail/issues/511)) ([68bc1dd](https://github.com/glincker/levelrail/commit/68bc1dd383f066a94dd09d56abfd87063d22aef9))
* collect real host memory for the control plane's own node ([#515](https://github.com/glincker/levelrail/issues/515)) ([fc28260](https://github.com/glincker/levelrail/commit/fc282602bbb2df1ffd22302a1fca21e72117957f))
* live RAM-fit check in the AI template wizard ([#516](https://github.com/glincker/levelrail/issues/516)) ([1b2c086](https://github.com/glincker/levelrail/commit/1b2c086ca59e9ec0cc9d38bf139632755eb14acc))

## [0.2.0-beta.3](https://github.com/glincker/levelrail/compare/v0.2.0-beta.2...v0.2.0-beta.3) (2026-09-19)


### Features

* add concurrency_policy to scheduled tasks ([#495](https://github.com/glincker/levelrail/issues/495)) ([d4bd011](https://github.com/glincker/levelrail/commit/d4bd01106483595bb6937c0b9edd55ad1c2ea497))
* add deploy log download endpoint, CLI command, and UI button ([#504](https://github.com/glincker/levelrail/issues/504)) ([251d3ab](https://github.com/glincker/levelrail/commit/251d3ab5f47419ff69931e4d2c0274d5eef325f5))
* add DNS-01 provider abstraction with Route53 as a second provider ([#492](https://github.com/glincker/levelrail/issues/492)) ([dc9776f](https://github.com/glincker/levelrail/commit/dc9776fdeec73ac3e07976d03ca4101d52d7affb))
* add domain-level redirects ([#507](https://github.com/glincker/levelrail/issues/507)) ([424eef4](https://github.com/glincker/levelrail/commit/424eef44955fb31225a3b7b452d7a0712fa411f2))
* add instance-wide backup history view ([#503](https://github.com/glincker/levelrail/issues/503)) ([d026fc1](https://github.com/glincker/levelrail/commit/d026fc1a384a28c0e92ff3a6deaf25ded01d6c60))
* default published ports to a private bind address ([#496](https://github.com/glincker/levelrail/issues/496)) ([b2a0d1d](https://github.com/glincker/levelrail/commit/b2a0d1d9dc0ba14cd56c1e2729f7397905defd09))
* per-preview env var overrides on parent app ([#493](https://github.com/glincker/levelrail/issues/493)) ([6db8be5](https://github.com/glincker/levelrail/commit/6db8be524b78ec986cd473678aa604357ddf9ba2))
* per-service pull_policy support for Docker Compose imports ([#494](https://github.com/glincker/levelrail/issues/494)) ([fe40e6d](https://github.com/glincker/levelrail/commit/fe40e6d8131db9ad416600f1c09fb2fae35f0c6d))


### Bug Fixes

* lazy-load scoped sidebars, align react-dom to react 19.3.0 ([#499](https://github.com/glincker/levelrail/issues/499)) ([a3aff5f](https://github.com/glincker/levelrail/commit/a3aff5fca4ccabb97cbdebee0b4240bffc7be0a2))
* renumber colliding scheduled-task migration to 0101 ([#506](https://github.com/glincker/levelrail/issues/506)) ([cf204d2](https://github.com/glincker/levelrail/commit/cf204d2104f8a3859dcf1d0d2d6770e25e51d36b))
* resolve migration number collision at 0098 ([#505](https://github.com/glincker/levelrail/issues/505)) ([c2cf2a9](https://github.com/glincker/levelrail/commit/c2cf2a9866b8288402fc39b8bced0659fbfcf14e))
* restore explicit Control cast for BackupMissingFields props ([#500](https://github.com/glincker/levelrail/issues/500)) ([b2c1ad3](https://github.com/glincker/levelrail/commit/b2c1ad3f651a957abffc0a9c1ba13dbadc88901f))

## [0.2.0-beta.2](https://github.com/glincker/levelrail/compare/v0.2.0-beta.1...v0.2.0-beta.2) (2026-09-18)


### Features

* add apps wait and apps deploys list CLI commands ([#460](https://github.com/glincker/levelrail/issues/460)) ([3438a5a](https://github.com/glincker/levelrail/commit/3438a5ab82c629e95950955dbb9d9bf37f8e676f))
* add backup_missing alert rule kind ([#463](https://github.com/glincker/levelrail/issues/463)) ([380dc71](https://github.com/glincker/levelrail/commit/380dc71e7602c0df59b2e05125acd29d703aef06))
* add Content-Security-Policy and opt-in HSTS, fix healthz routing ([#449](https://github.com/glincker/levelrail/issues/449)) ([b193889](https://github.com/glincker/levelrail/commit/b193889413c5a4afcd17034a7622f43140c0047b))
* fail fast when a container is OOM-killed during readiness wait ([#451](https://github.com/glincker/levelrail/issues/451)) ([911d56e](https://github.com/glincker/levelrail/commit/911d56ec5f473c6b4626b2e66da41ee1e5214d01))
* first-party GitHub Action for deploying to Levelrail from CI ([#461](https://github.com/glincker/levelrail/issues/461)) ([a8c9450](https://github.com/glincker/levelrail/commit/a8c9450494d0aca441f413bc033621a9aa53405b))
* move an app to another node with its volumes ([#464](https://github.com/glincker/levelrail/issues/464)) ([11464b8](https://github.com/glincker/levelrail/commit/11464b89711c324a8424f11174ac61128868cd47))
* resolve app secrets live from an external HashiCorp Vault instance ([#465](https://github.com/glincker/levelrail/issues/465)) ([e2ae8b5](https://github.com/glincker/levelrail/commit/e2ae8b540624473594c9c5784637690b865cce15))
* selective backup archive deletion ([#462](https://github.com/glincker/levelrail/issues/462)) ([e32977e](https://github.com/glincker/levelrail/commit/e32977e6810555d72e942554fda117c17cc98da3))
* zero-config sslip.io URL for apps with no domain configured ([#447](https://github.com/glincker/levelrail/issues/447)) ([6087a06](https://github.com/glincker/levelrail/commit/6087a060388096cde95c7ba22f92a42f4fe5d43e))


### Bug Fixes

* bound live Docker inspect calls with a timeout ([#450](https://github.com/glincker/levelrail/issues/450)) ([1f98102](https://github.com/glincker/levelrail/commit/1f98102547b79de4cb30ad6d8aaf8cf79b29309f))
* cut new-code duplication in the move-with-volumes handler and CLI ([#466](https://github.com/glincker/levelrail/issues/466)) ([6bb56d7](https://github.com/glincker/levelrail/commit/6bb56d7187c356f6194321038a0076d2ead83842))
* poll deploy status live so a rollback's actual progress is visible ([#452](https://github.com/glincker/levelrail/issues/452)) ([cce8eef](https://github.com/glincker/levelrail/commit/cce8eef1d02b31a35606ff29059c2f4a631fa2ec))
* recognize every reconciler failure reason in the rollout stage ([#458](https://github.com/glincker/levelrail/issues/458)) ([3879743](https://github.com/glincker/levelrail/commit/3879743aade245b128d148c85e8b2b9512b2c5e3))
* retry transient notification delivery failures ([#454](https://github.com/glincker/levelrail/issues/454)) ([ec36d75](https://github.com/glincker/levelrail/commit/ec36d75ef7b7ce5fd92574d34b4d3555ebbe0fe1))
* revert cel-go bump that broke the build ([#459](https://github.com/glincker/levelrail/issues/459)) ([4f7c263](https://github.com/glincker/levelrail/commit/4f7c26335c0864d6948b1396c808573be7c30fe1))
* suppress duplicate lines when a log stream's EventSource reconnects ([#453](https://github.com/glincker/levelrail/issues/453)) ([65d53ce](https://github.com/glincker/levelrail/commit/65d53ce86b80407bd14e8daee9125f651f8d03dd))

## [0.2.0-beta.1](https://github.com/glincker/levelrail/compare/v0.2.0-beta...v0.2.0-beta.1) (2026-09-13)


### Features

* add bulk restart for every app in a project ([#442](https://github.com/glincker/levelrail/issues/442)) ([ce023a2](https://github.com/glincker/levelrail/commit/ce023a227434dd9c67b04d1380e59c4b0fc59f52))
* add database stop/start lifecycle, API, CLI, and dashboard ([#440](https://github.com/glincker/levelrail/issues/440)) ([6a0bba5](https://github.com/glincker/levelrail/commit/6a0bba50dc55d18496f95b819d1b6cee86b07b47))
* pause and resume an entire project ([#441](https://github.com/glincker/levelrail/issues/441)) ([577760b](https://github.com/glincker/levelrail/commit/577760b3e77271f7321db5cc283924a6a70355d0))
* production-readiness batch - reconciler responsiveness, hardening, README ([#445](https://github.com/glincker/levelrail/issues/445)) ([13fde27](https://github.com/glincker/levelrail/commit/13fde27d8e23c715bd9c85e5f0890b165bb6c444))
* rank apps by live CPU, memory, and network usage on the dashboard ([#443](https://github.com/glincker/levelrail/issues/443)) ([76d514a](https://github.com/glincker/levelrail/commit/76d514a9cdcbc3db6b98b9e873612eeb7b3bdc70))


### Bug Fixes

* recognize AlreadyRunning as a done rollout condition ([#439](https://github.com/glincker/levelrail/issues/439)) ([315ae9c](https://github.com/glincker/levelrail/commit/315ae9ce5f64b3b9721d5df1722ba2b36648f1a7))

## [0.2.0-beta](https://github.com/glincker/levelrail/compare/v0.1.0...v0.2.0-beta) (2026-09-12)


### Features

* add CLI metrics query and live log tailing ([#394](https://github.com/glincker/levelrail/issues/394)) ([41d253c](https://github.com/glincker/levelrail/commit/41d253c05f6082c32be4647dc27971f02c2bfbdb))
* add VitePress docs and landing site for GitHub Pages ([#387](https://github.com/glincker/levelrail/issues/387)) ([e2b3ee1](https://github.com/glincker/levelrail/commit/e2b3ee1b61a07941dcb0db7c1f02858937b7cbba))
* alert/channel editing, deploy-notify+promote MCP, secrets at app-create, reconciler test gaps ([#433](https://github.com/glincker/levelrail/issues/433)) ([22e6032](https://github.com/glincker/levelrail/commit/22e6032c433b270e5d666a0b85c57775b1be3681))
* close CLI feature-completeness gaps for settings, storage, and git apps ([#396](https://github.com/glincker/levelrail/issues/396)) ([ebf8362](https://github.com/glincker/levelrail/commit/ebf8362e4151b7ee602bd5ea27b7fb6328f3e597))
* compose command/bind-mounts, self-service invites, more templates/tools/channels, e2e hardening ([53846e6](https://github.com/glincker/levelrail/commit/53846e6537255552e2ab0cadda461121546a1823))
* compose entrypoint, app.yaml command/bind-mounts, external registry browsing, more templates and MCP tools ([#385](https://github.com/glincker/levelrail/issues/385)) ([753b57f](https://github.com/glincker/levelrail/commit/753b57f8b84a3f2e6f39717db264e55441f9d6a6))
* dispatch builds to a remote build node over the agent transport ([#432](https://github.com/glincker/levelrail/issues/432)) ([0a269e3](https://github.com/glincker/levelrail/commit/0a269e3939df9a9fc12cbb459c5f912d9c97a638))
* ephemeral database per preview environment ([#397](https://github.com/glincker/levelrail/issues/397)) ([fc08202](https://github.com/glincker/levelrail/commit/fc0820226eb1e326cb09487acae485b39c5b543e))
* interactive exec terminal over WebSocket ([#436](https://github.com/glincker/levelrail/issues/436)) ([27266e3](https://github.com/glincker/levelrail/commit/27266e33c9970bcbf9a3b71b8553d68a8ad18c07))
* liveness probing and automatic restart ([#434](https://github.com/glincker/levelrail/issues/434)) ([3725693](https://github.com/glincker/levelrail/commit/37256933b45db253dbf07784f729cf2b7812d41a))
* node-move teardown fix, simple spread scheduling, CLI/MCP completeness batch ([#395](https://github.com/glincker/levelrail/issues/395)) ([c8c9e5f](https://github.com/glincker/levelrail/commit/c8c9e5fa2939fbb3384fc5c628d3fd0d762324be))
* opt-in per-domain WAF and rate limiting for embedded ingress ([#398](https://github.com/glincker/levelrail/issues/398)) ([6df1bb0](https://github.com/glincker/levelrail/commit/6df1bb0e5d96f9e7b71bf8bcb9f6b400b26dc9e6))
* remote exec and Docker networking over the agent transport ([#399](https://github.com/glincker/levelrail/issues/399)) ([610afd5](https://github.com/glincker/levelrail/commit/610afd57f10ee01d71ca597dd9e0ca8d07bda465))
* replace guesswork form fields with real pickers and suggestions ([#437](https://github.com/glincker/levelrail/issues/437)) ([39f9c5d](https://github.com/glincker/levelrail/commit/39f9c5d9d40753974c3eea5eb20c087f30c381ec))
* TLS for managed Postgres and Redis connections ([#364](https://github.com/glincker/levelrail/issues/364)) ([6138335](https://github.com/glincker/levelrail/commit/613833521837c91b6635d83df7b35a9c68169b77))


### Bug Fixes

* address containerd and docs-site dependabot alerts ([#392](https://github.com/glincker/levelrail/issues/392)) ([148094b](https://github.com/glincker/levelrail/commit/148094b8e5adac6c22b16da0e2bc34745e56656a))
* chain release.yml to actually run after release-please tags a release ([#373](https://github.com/glincker/levelrail/issues/373)) ([7c8a6bb](https://github.com/glincker/levelrail/commit/7c8a6bb19ac1d6c64441b97956e0b55c3a0783c6))
* derive Select trigger label automatically from item children ([#438](https://github.com/glincker/levelrail/issues/438)) ([849f2de](https://github.com/glincker/levelrail/commit/849f2def05460a6319434b72f59b601f096c4ee5))
* make manual release.yml dispatch actually target the right tag ([#375](https://github.com/glincker/levelrail/issues/375)) ([d52596d](https://github.com/glincker/levelrail/commit/d52596da829e977ddd4cd28b5d985fed16d526b0))
* pin cel-go to v0.28.1, restoring build compatibility with caddy ([#389](https://github.com/glincker/levelrail/issues/389)) ([0b4695b](https://github.com/glincker/levelrail/commit/0b4695b64d6ca357169a310faa72838e686007dd))
* raise Docker image build timeout and add layer caching ([#378](https://github.com/glincker/levelrail/issues/378)) ([d3732f1](https://github.com/glincker/levelrail/commit/d3732f1be1a77bab94fedaf8dd34e169843d4438))
* route error components against unknown, not Error ([#431](https://github.com/glincker/levelrail/issues/431)) ([3903d1f](https://github.com/glincker/levelrail/commit/3903d1f6f6da9f23953adc8cbca1f8bc99813ed8))
* spread drained resources across nodes, warn on dropped depends_on ([#435](https://github.com/glincker/levelrail/issues/435)) ([6a418eb](https://github.com/glincker/levelrail/commit/6a418ebf8c35425a659499f5640933044bf6aa91))
* stop and remove containers when a service is deleted ([#381](https://github.com/glincker/levelrail/issues/381)) ([a608ebb](https://github.com/glincker/levelrail/commit/a608ebbab2fae7fd4a76c20642f8391b995c623d))


### Performance Improvements

* build Docker images on native per-arch runners instead of QEMU ([#380](https://github.com/glincker/levelrail/issues/380)) ([c42d372](https://github.com/glincker/levelrail/commit/c42d372648b0dfd3622b9192c7a36daaca93b6db))

## 0.1.0 (2026-09-09)


### Features

* actionable restart-required toast for health check and resource limit saves ([e21390c](https://github.com/glincker/levelrail/commit/e21390cc08af1853365433aadae12313238866be))
* add a restart action for apps ([99f4873](https://github.com/glincker/levelrail/commit/99f4873d4a914b8634e005cbdaec8ca579f52c1d))
* add age-based backup retention alongside count-based retention ([#194](https://github.com/glincker/levelrail/issues/194)) ([64db57e](https://github.com/glincker/levelrail/commit/64db57ef777745f0e7b63a2e598bece2cb3c3532))
* add backup targets settings page ([c2a0619](https://github.com/glincker/levelrail/commit/c2a061990d2464155d7f215a0c25980b0b139c64))
* add build.base_directory for monorepo subdirectory builds ([#139](https://github.com/glincker/levelrail/issues/139)) ([afb0a53](https://github.com/glincker/levelrail/commit/afb0a5327bdb1b09b06db2656eaca636a81e4265))
* add CLI support for deploying a Docker Compose file ([#109](https://github.com/glincker/levelrail/issues/109)) ([0eb9b35](https://github.com/glincker/levelrail/commit/0eb9b35ac8720312d7b4677fa911bb5df45634c7))
* add cloudflare-tunnel CLI subcommands ([#188](https://github.com/glincker/levelrail/issues/188)) ([a1cc9c6](https://github.com/glincker/levelrail/commit/a1cc9c652ab1dd3a18b31303a10e7b9033552e29))
* add CPU/memory quick-stat cards to app overview ([#163](https://github.com/glincker/levelrail/issues/163)) ([4160094](https://github.com/glincker/levelrail/commit/416009403e2feee2d7f3eac66086a7890ce2ad44))
* add dashboard home page at / ([4bd810d](https://github.com/glincker/levelrail/commit/4bd810d2a81db6b2fbe82476ad39d9402899ab60))
* add developer-view raw text editor for env vars ([4300911](https://github.com/glincker/levelrail/commit/4300911955da26a9e3be5cd2a1049d8364656da9))
* add Dokploy as a migrate CLI source ([#135](https://github.com/glincker/levelrail/issues/135)) ([dcef119](https://github.com/glincker/levelrail/commit/dcef119c511a03428f6be218ebb9459002cc6432))
* add Dragonfly and ClickHouse as managed database engines ([#145](https://github.com/glincker/levelrail/issues/145)) ([b75a7d2](https://github.com/glincker/levelrail/commit/b75a7d2708a0a88d03ded6e084c200b2c675d0ce))
* add editable port control to app overview page ([8c5bd1e](https://github.com/glincker/levelrail/commit/8c5bd1e82a6ebd1a64b387eea7fa5ffea170fd20))
* add environment-level shared env var tier between project and app ([#195](https://github.com/glincker/levelrail/issues/195)) ([0fede7b](https://github.com/glincker/levelrail/commit/0fede7b4e5f6cddb56323dd7ff320524e7cd6b6f))
* add fullscreen size variant to dialog primitive ([4b57d39](https://github.com/glincker/levelrail/commit/4b57d395fab0432462e6635475f08fb9423d44c8))
* add fullscreen toggle to the create resource wizard ([3106621](https://github.com/glincker/levelrail/commit/31066210a39b3e8ab5fa30e7676d1cd0b666889c))
* add GET .../secrets and POST .../secrets/{key}/lock endpoints ([7aa3c46](https://github.com/glincker/levelrail/commit/7aa3c46a6de97d28024399f4a038eef6c761613a))
* add interactive wizard mode to apps create ([#239](https://github.com/glincker/levelrail/issues/239)) ([0207202](https://github.com/glincker/levelrail/commit/0207202d5554c55097863cdd939c34a97761ee10))
* add interactive wizard mode to databases create ([#245](https://github.com/glincker/levelrail/issues/245)) ([106cd53](https://github.com/glincker/levelrail/commit/106cd537464e1b870ce00af0bcac9d99bc482644))
* add levelrail-cli doctor command for local preflight health checks ([#265](https://github.com/glincker/levelrail/issues/265)) ([91d20db](https://github.com/glincker/levelrail/commit/91d20dbff0ef90b5e359c69b9aba897d343cbbed))
* add list_audit_log MCP tool ([#285](https://github.com/glincker/levelrail/issues/285)) ([4eb5ca5](https://github.com/glincker/levelrail/commit/4eb5ca5faedd97dfebe41873b0c0eb1a97a529a1))
* add loading states across dashboard routes and data-fetching components ([#248](https://github.com/glincker/levelrail/issues/248)) ([a91e388](https://github.com/glincker/levelrail/commit/a91e388239a2b4fceb69d88161322c09a90ef53c))
* add MariaDB and KeyDB managed database engines ([#141](https://github.com/glincker/levelrail/issues/141)) ([01716bc](https://github.com/glincker/levelrail/commit/01716bca231d2873452d62722c397f2424ef85b6))
* add MCP server, extract shared internal/apiclient package ([#121](https://github.com/glincker/levelrail/issues/121)) ([e354a10](https://github.com/glincker/levelrail/commit/e354a10dfe750be5d8a7317f54f7f875903eb385))
* add migrate caprover CLI command ([#191](https://github.com/glincker/levelrail/issues/191)) ([910081d](https://github.com/glincker/levelrail/commit/910081dbfd869dc7fb26830c429cbf13fc39445c))
* add Network tab showing live traffic path from domain to container ([#148](https://github.com/glincker/levelrail/issues/148)) ([f29d827](https://github.com/glincker/levelrail/commit/f29d82746efc76ea659dd1c9634d95b7aa326957))
* add nodes CLI subcommands ([#192](https://github.com/glincker/levelrail/issues/192)) ([abea231](https://github.com/glincker/levelrail/commit/abea2318dbc98f7615d8917232f8a81560a791e5))
* add non-interactive exec endpoint for running commands in app containers ([c5c86f8](https://github.com/glincker/levelrail/commit/c5c86f8e21da5aa1280337ce03e4f5048b9f86a8))
* add organization-level shared env var tier above projects ([#193](https://github.com/glincker/levelrail/issues/193)) ([59d737b](https://github.com/glincker/levelrail/commit/59d737be30dc98ed807df604ca6bc91d449407ce))
* add periodic OS package-update check per node ([#220](https://github.com/glincker/levelrail/issues/220)) ([0d1a1d8](https://github.com/glincker/levelrail/commit/0d1a1d8a8e6f45050683b78db07e38fc3a99cf2e))
* add projects CRUD, project env vars, and project membership to the CLI ([#250](https://github.com/glincker/levelrail/issues/250)) ([e804735](https://github.com/glincker/levelrail/commit/e8047359c20baa765170dc53874ca135e5ac6a7d))
* add reversible per-secret lock to the store layer ([bf808e5](https://github.com/glincker/levelrail/commit/bf808e55d9cfb82905c3bb318acdec89470a25e6))
* add secret key listing and lock mutation hooks ([97136ce](https://github.com/glincker/levelrail/commit/97136ceed18d5d1634fb048ad41f46ce479643ea))
* add settings sub-sidebar and fix stale route tree ([#222](https://github.com/glincker/levelrail/issues/222)) ([428a5df](https://github.com/glincker/levelrail/commit/428a5df170ef380c4231a137c6d1150a31d04eae))
* add SetValueGuarded, ListKeys, SetLocked to secrets.Manager ([996ed50](https://github.com/glincker/levelrail/commit/996ed50d08386364b466bc57ad3f7708f03cc26f))
* add structured issue templates and type-specific PR templates ([#77](https://github.com/glincker/levelrail/issues/77)) ([729a4ea](https://github.com/glincker/levelrail/commit/729a4ea1784859284da47115939bb5a12d5a04b0))
* add System status dashboard page ([#324](https://github.com/glincker/levelrail/issues/324)) ([b20f380](https://github.com/glincker/levelrail/commit/b20f380f01ae5505ec3a8bba3521a0350f052ea9))
* add test-connection action for backup targets ([#307](https://github.com/glincker/levelrail/issues/307)) ([5d94dc0](https://github.com/glincker/levelrail/commit/5d94dc07c4c370b5cf284002df454dcf3a609f63))
* admin recovery email, general email capability, forgot-password flow ([b384f35](https://github.com/glincker/levelrail/commit/b384f3528d5b6a513cc730a70346244068080740))
* admin recovery email, general email capability, forgot-password flow (backend) ([2d8b8d0](https://github.com/glincker/levelrail/commit/2d8b8d05cb99c11ff24cc189cff196e317404222))
* alert on repeated scheduled task failures ([#290](https://github.com/glincker/levelrail/issues/290)) ([ed20b7d](https://github.com/glincker/levelrail/commit/ed20b7d5c87bbc68cc7973fbed9ecdc384d0dea7))
* allow clickhouse as an app.yaml database engine ([#186](https://github.com/glincker/levelrail/issues/186)) ([5b957b5](https://github.com/glincker/levelrail/commit/5b957b58e00c477eb25de0d0b146c7bfd99ce2c9))
* allow pinning a service's host port ([#170](https://github.com/glincker/levelrail/issues/170)) ([f861ea1](https://github.com/glincker/levelrail/commit/f861ea1e3d982910657f721a3b64038e7c3e3aa3))
* App Clone ([78cf10e](https://github.com/glincker/levelrail/commit/78cf10e547e7a581f43bdcc2b0fe306d23cf8979))
* app detail screen polish - deploy history, grouped nav, build hints, convergence ([ceddf79](https://github.com/glincker/levelrail/commit/ceddf79d04b658200e4d44331f18c3fe6e607386))
* App Overview hero+checklist, batched Apps list status ([7e10b6e](https://github.com/glincker/levelrail/commit/7e10b6eeb7c8bbb935fc873223c669919ae03a27))
* app volume backups (backend, API, CLI, and web UI) ([#311](https://github.com/glincker/levelrail/issues/311)) ([9dccec3](https://github.com/glincker/levelrail/commit/9dccec3dd123b90656c92c6488f32a0906ff91c3))
* app-detail polish - deploy columns, grouped nav, convergence badge, build-log hints ([fa81b98](https://github.com/glincker/levelrail/commit/fa81b988a4f00af2d2c210550245ebfb2fb32be5))
* app-level scheduled tasks ([#140](https://github.com/glincker/levelrail/issues/140)) ([fb66f24](https://github.com/glincker/levelrail/commit/fb66f24590afa604866d5152665c750d4aa5aee3))
* apply resource limit changes to running containers live ([#242](https://github.com/glincker/levelrail/issues/242)) ([c8f33cb](https://github.com/glincker/levelrail/commit/c8f33cba9c52d6bd23b17ee8f4debc3f59942ee3))
* apps deploy/status/logs and databases commands for the CLI ([89e0143](https://github.com/glincker/levelrail/commit/89e0143b406087f384b2ddba327cd9f60260d114))
* apps restart/rollback CLI subcommands ([6f0f6b3](https://github.com/glincker/levelrail/commit/6f0f6b349d3a8ea27bd28e4189e86b2f1a482a2c))
* apps table + read-path for multi-service app support (stage 1) ([#61](https://github.com/glincker/levelrail/issues/61)) ([5cd187f](https://github.com/glincker/levelrail/commit/5cd187f9812229f94c613f97c8f319b9d61039d3))
* attribute audit log entries to their client and add retention ([#316](https://github.com/glincker/levelrail/issues/316)) ([7bbe9c7](https://github.com/glincker/levelrail/commit/7bbe9c7139b1980e40de2e92a6deeb14a73cce49))
* audit log CSV export via API, dashboard, and CLI ([#277](https://github.com/glincker/levelrail/issues/277)) ([9dc536d](https://github.com/glincker/levelrail/commit/9dc536df25d7bf0f43bf677b5b4dd0e63c032382))
* audit log for write/deploy/root-tier requests ([#125](https://github.com/glincker/levelrail/issues/125)) ([665cb0c](https://github.com/glincker/levelrail/commit/665cb0c0ef3c7e2c2ac21d8a89c5990c8b30afda))
* auto-generate and persist master key on first boot ([#60](https://github.com/glincker/levelrail/issues/60)) ([72265b0](https://github.com/glincker/levelrail/commit/72265b0677b836128240ea4e71f1993fa20b36c7))
* auto-verify scheduled backups right after they complete ([#280](https://github.com/glincker/levelrail/issues/280)) ([51722a8](https://github.com/glincker/levelrail/commit/51722a84f0c7bd21581451b008feca823a16f6ed))
* backup file download to browser ([3d6e8e9](https://github.com/glincker/levelrail/commit/3d6e8e9a0b8e4efb10377762b90d4a762cb38422))
* backup integrity verification ([#273](https://github.com/glincker/levelrail/issues/273)) ([162dd0e](https://github.com/glincker/levelrail/commit/162dd0e38b6b8ee0d0446fdf27a6bd4159f488a8))
* backup target onboarding, connect an S3-compatible bucket ([25fab52](https://github.com/glincker/levelrail/commit/25fab5227a2201cb28ec41981b13ba75a76cbd5c))
* bounded health check and opt-in ufw setup in install.sh ([#323](https://github.com/glincker/levelrail/issues/323)) ([060408f](https://github.com/glincker/levelrail/commit/060408f55ec04df92d8233a52d27f4157a9707fd))
* breadcrumb and hierarchical navigation for org/project/environment/app ([#173](https://github.com/glincker/levelrail/issues/173)) ([145ab27](https://github.com/glincker/levelrail/commit/145ab27ba1a15822c9b15c4b0cf9da951d3eee38))
* browse and deploy from the curated service-template catalog ([#119](https://github.com/glincker/levelrail/issues/119)) ([ccecb1f](https://github.com/glincker/levelrail/commit/ccecb1f41b578b88d23b09d281b3f83dba5a4f09))
* build Docker Compose services with build: directives ([#190](https://github.com/glincker/levelrail/issues/190)) ([fbaa87e](https://github.com/glincker/levelrail/commit/fbaa87e41705fa74ddc9b862753e7b02a7dbd32c))
* build pack selector and branch picker for git app creation ([94d80c6](https://github.com/glincker/levelrail/commit/94d80c6279d5b95f50961f5b5e60468e68cc6b7f))
* build.type: image, deploy a prebuilt registry image with no build ([#124](https://github.com/glincker/levelrail/issues/124)) ([5e41b5e](https://github.com/glincker/levelrail/commit/5e41b5ead569d3683cf3819ba701e79e1ba25bcf))
* built-in container registry ([#366](https://github.com/glincker/levelrail/issues/366)) ([56dc8d6](https://github.com/glincker/levelrail/commit/56dc8d6e11b55994c2b980e07b5649c34f500989))
* BYO TLS certificate upload for domains ([#363](https://github.com/glincker/levelrail/issues/363)) ([86a1e6d](https://github.com/glincker/levelrail/commit/86a1e6d54c0387206ccec79d938abdcae17bbaf2))
* centralized Domains page with ACME settings and app-domain list ([5e6a421](https://github.com/glincker/levelrail/commit/5e6a421ec9817f3d2404a1e60733925981e62537))
* changed-line coverage gate for PRs ([#350](https://github.com/glincker/levelrail/issues/350)) ([2062874](https://github.com/glincker/levelrail/commit/2062874c8037a021665c658a88c6a10782ef55d1))
* CLI and dashboard wiring for organizations and environments ([#169](https://github.com/glincker/levelrail/issues/169)) ([5ee8706](https://github.com/glincker/levelrail/commit/5ee8706d813f44d032d16f03b8a0fc939f262a7d))
* CLI CRUD for backup targets and registry credentials ([#251](https://github.com/glincker/levelrail/issues/251)) ([1bba14d](https://github.com/glincker/levelrail/commit/1bba14d028b82b15c4962fa14c2c1d1871a16dad))
* CLI device login flow (auth login --device) ([#319](https://github.com/glincker/levelrail/issues/319)) ([97ac63a](https://github.com/glincker/levelrail/commit/97ac63a953fc05aeb6cf14ea80b6d02dc4ab8d56))
* CLI exec, auth login/whoami, tokens, domains, backups commands ([ae3c606](https://github.com/glincker/levelrail/commit/ae3c6065f4c34124eb24243a436752ca866e1293))
* CLI exec, auth, tokens, domains, and backups commands ([f2a9b48](https://github.com/glincker/levelrail/commit/f2a9b48a136287a86d60ad7ef85257a4d279808c))
* CLI output formats and JMESPath query filtering ([#318](https://github.com/glincker/levelrail/issues/318)) ([d94ea5b](https://github.com/glincker/levelrail/commit/d94ea5b8b77d99350f2e9c3fd234b3e1af2f4834))
* CLI support for app-level scheduled tasks ([#144](https://github.com/glincker/levelrail/issues/144)) ([d27f0f5](https://github.com/glincker/levelrail/commit/d27f0f51597445f98c052208cc629beb38a91063))
* ClickHouse and Dragonfly backup/restore support ([#157](https://github.com/glincker/levelrail/issues/157)) ([39689e9](https://github.com/glincker/levelrail/commit/39689e9985888631f1f0522179cc528c32d43d9c))
* close git provider capability gaps (GitLab branches, GitHub webhooks, aggregated status) ([#228](https://github.com/glincker/levelrail/issues/228)) ([f16833a](https://github.com/glincker/levelrail/commit/f16833a7f6668dc3020d5dcf14bc35b743e32bad))
* Cloudflare Tunnel integration for outbound-only ingress ([#138](https://github.com/glincker/levelrail/issues/138)) ([d235fc5](https://github.com/glincker/levelrail/commit/d235fc5673f9f400b76892f983d0534a61afc928))
* collect and surface node disk space as a real telemetry metric ([#185](https://github.com/glincker/levelrail/issues/185)) ([b2064f3](https://github.com/glincker/levelrail/commit/b2064f37ef8605cefbc861de30ad1d22440e64e4))
* connect a GitHub App for private-repo access and repo browsing ([25e3952](https://github.com/glincker/levelrail/commit/25e3952745423553a5d0c125f4b8d518abf545e7))
* containers page and master key rotation UI, feature catalog doc ([#358](https://github.com/glincker/levelrail/issues/358)) ([27a038c](https://github.com/glincker/levelrail/commit/27a038c87b02d67a9b48ebd057c626c403bceec9))
* Coolify migration CLI (levelrail-cli migrate coolify) ([#45](https://github.com/glincker/levelrail/issues/45)) ([b980659](https://github.com/glincker/levelrail/commit/b980659c42b70ab1657da7f0e402590551771521))
* copyable DNS record rows and better layout for domain check ([#63](https://github.com/glincker/levelrail/issues/63)) ([489e542](https://github.com/glincker/levelrail/commit/489e542fb7e4839f5b6bbd2ed15afd7627944321))
* curated named roles (admin/operator/viewer) over the ability model ([#240](https://github.com/glincker/levelrail/issues/240)) ([eff9f9a](https://github.com/glincker/levelrail/commit/eff9f9ac1fe01e560e8e9297c5d935976fede9bf))
* curated service-template catalog and read-only browsing API ([#117](https://github.com/glincker/levelrail/issues/117)) ([cc5581f](https://github.com/glincker/levelrail/commit/cc5581fe5b93c0317eb7a6101a7daf63e7a59435))
* custom Docker labels escape hatch on spec.Service ([6b03e8b](https://github.com/glincker/levelrail/commit/6b03e8b118f5c7423ba9af0b7a8b87bec3f95324))
* dashboard empty states for alerts, deploy history, and log search ([#238](https://github.com/glincker/levelrail/issues/238)) ([090dbde](https://github.com/glincker/levelrail/commit/090dbde19dd74aacc98566259e32f927d8b26366))
* dashboard home page at / ([73e130f](https://github.com/glincker/levelrail/commit/73e130f77f096dc4f75ee3d7504a20cf21ff15f2))
* database backups to S3-compatible storage, with restore ([c34c67e](https://github.com/glincker/levelrail/commit/c34c67e3343916f61597032a316caf2201f95329))
* database publicly-accessible toggle + host port ([78fb42f](https://github.com/glincker/levelrail/commit/78fb42f012d0d00338e909f787ad1953e1347525))
* delete pruned scheduled-backup objects from their bucket ([a76e782](https://github.com/glincker/levelrail/commit/a76e7821bf8bbf582d9d133d1fb26b8370c0576f))
* deploy comparison view ([#272](https://github.com/glincker/levelrail/issues/272)) ([144976f](https://github.com/glincker/levelrail/commit/144976f01aa0da5ec076ce55b151e2be09905883))
* deploy-outcome notifications ([6fc9cca](https://github.com/glincker/levelrail/commit/6fc9ccaf49377fee86c0bb910e74d9261998ab5e))
* deterministic resource right-sizing suggestions ([#279](https://github.com/glincker/levelrail/issues/279)) ([ab7c147](https://github.com/glincker/levelrail/commit/ab7c1476a8b0023eae35f2605809b4bb3831232d))
* dismissible dashboard nudge to enable platform-wide alert rules ([#300](https://github.com/glincker/levelrail/issues/300)) ([aa23b42](https://github.com/glincker/levelrail/commit/aa23b42dfe63a8e0d7e78ef9caf663e5c590e016))
* docker compose as a deploy target ([#97](https://github.com/glincker/levelrail/issues/97)) ([b67064b](https://github.com/glincker/levelrail/commit/b67064b5fc3bf29ce7cd22893fd6caba7587132a))
* draft autosave and guided defaults for create-resource forms ([#260](https://github.com/glincker/levelrail/issues/260)) ([005830f](https://github.com/glincker/levelrail/commit/005830feb08af3b58fabec816b6db8a38f503b1e))
* editable port control on app overview ([41b6741](https://github.com/glincker/levelrail/commit/41b674126b55b3913edeeb16687e41de1abddd9e))
* empty states and inline field guidance ([0118b1e](https://github.com/glincker/levelrail/commit/0118b1eca3f0763ba8084eb241ab2b85297ed175))
* enforce frontend bundle size budget in CI ([#299](https://github.com/glincker/levelrail/issues/299)) ([331bd52](https://github.com/glincker/levelrail/commit/331bd52d57bcfc117ea532c9f46506c763c24d0c))
* env var tier provenance and audit activity panel in EnvEditor ([#261](https://github.com/glincker/levelrail/issues/261)) ([3be751f](https://github.com/glincker/levelrail/commit/3be751fb98cb914f4a99854548a56520aaac69b1))
* env/secrets developer view (frontend) ([f771abe](https://github.com/glincker/levelrail/commit/f771abe147177431021d9969776204dc72e45ab2))
* expand MCP server tool coverage to nodes, previews, alerts, metrics, rollback ([#252](https://github.com/glincker/levelrail/issues/252)) ([85f1bda](https://github.com/glincker/levelrail/commit/85f1bdaaa0a444d15a68899ae1b00510c6d0d256))
* explicit Stop/Start action for apps ([b460919](https://github.com/glincker/levelrail/commit/b4609198aae7141fdfe7ef35cf7e78cf92f1d374))
* extend resource right-sizing recommendations to databases ([#288](https://github.com/glincker/levelrail/issues/288)) ([0c68dc3](https://github.com/glincker/levelrail/commit/0c68dc37391e3e311f8f5f8ed2a826545555b673))
* fan out git push webhook deploys to sibling app-group services ([#172](https://github.com/glincker/levelrail/issues/172)) ([b6998ff](https://github.com/glincker/levelrail/commit/b6998ff877fef744651118239e642c772a519f13))
* feature flags with live evaluation via existing API tokens ([#262](https://github.com/glincker/levelrail/issues/262)) ([6047a4b](https://github.com/glincker/levelrail/commit/6047a4b2e2ff51f54663be8037e123d1fa7dc28f))
* fill CLI gaps for app lifecycle, database delete, secrets, git-source ([#247](https://github.com/glincker/levelrail/issues/247)) ([01451be](https://github.com/glincker/levelrail/commit/01451bebd12f42fe0622820d0639824da2faa3da))
* forgot-password flow and email settings pages (frontend) ([3da9466](https://github.com/glincker/levelrail/commit/3da94666656ced3e5ed333ffc13445fbb9d56ebd))
* forward app logs to an external HTTP or syslog sink ([#137](https://github.com/glincker/levelrail/issues/137)) ([3ecc436](https://github.com/glincker/levelrail/commit/3ecc4365ad8f21a34b154fadbb909c4512935f5c))
* framework-aware guided deploy picker ([9591ee4](https://github.com/glincker/levelrail/commit/9591ee44081e80df551d21eeaaaed4fbfdd6baca))
* full-screen presentation for the create resource wizard ([b33764b](https://github.com/glincker/levelrail/commit/b33764b415543a1e157cf5ffe44c659a9752b02c))
* fullscreen log viewer toggle and finish-aware auto-scroll ([#226](https://github.com/glincker/levelrail/issues/226)) ([e5296b4](https://github.com/glincker/levelrail/commit/e5296b4f2ffb2e181a82a3120da626af57edf520))
* general per-actor rate limit on the authenticated API surface ([#284](https://github.com/glincker/levelrail/issues/284)) ([9a47287](https://github.com/glincker/levelrail/commit/9a472872bb10b8e0af4a7c0645bd2f3e5611e420))
* generic OIDC SSO as a third login provider ([#160](https://github.com/glincker/levelrail/issues/160)) ([e398b88](https://github.com/glincker/levelrail/commit/e398b886aaad7cdd93214694364436c359227238))
* GitHub Enterprise Server and Bitbucket Cloud git provider support ([#221](https://github.com/glincker/levelrail/issues/221)) ([aaa03e2](https://github.com/glincker/levelrail/commit/aaa03e2449d9e08d65542006d0ab1a8d054d70de))
* GitLab App integration ([#127](https://github.com/glincker/levelrail/issues/127)) ([91a0cc2](https://github.com/glincker/levelrail/commit/91a0cc23829babd0f20e805d9f64139a77bda215))
* global notification channels settings page ([ec520db](https://github.com/glincker/levelrail/commit/ec520db384135fce701496745f59649d5ade156b))
* guided domain add flow with inline TLS status ([9a5a818](https://github.com/glincker/levelrail/commit/9a5a818df5d1a2be15996f2d82b4b3bc505bcbe4))
* guided domain DNS check ([d03dafe](https://github.com/glincker/levelrail/commit/d03dafe84ce9fc622eb133673b2d0af03f5147a2))
* guided first-run onboarding flow for zero-app instances ([#266](https://github.com/glincker/levelrail/issues/266)) ([db8b7a1](https://github.com/glincker/levelrail/commit/db8b7a175141b36d731dc0355fe76ce3dafd8934))
* HTTP Basic Auth protection for domains, with helpful no-domain UX ([#162](https://github.com/glincker/levelrail/issues/162)) ([7c1c4ea](https://github.com/glincker/levelrail/commit/7c1c4eaa739334570193a6a1772b3693d91bbef0))
* IAM policies dashboard page ([#322](https://github.com/glincker/levelrail/issues/322)) ([e43ea76](https://github.com/glincker/levelrail/commit/e43ea763cf7c8f93beec563266e2383ddb67a313))
* IAM-style resource-scoped policy engine ([#317](https://github.com/glincker/levelrail/issues/317)) ([6be11f5](https://github.com/glincker/levelrail/commit/6be11f5dcb1443f0a52b40a4c662af73f421c7c8))
* implement database dump mechanism for backup targets ([61acbb9](https://github.com/glincker/levelrail/commit/61acbb9a6e0537310e67d7c1e6c8fcb6523c2e56))
* implement database restore from backup ([f405544](https://github.com/glincker/levelrail/commit/f405544cb7036edf3f4c1d011b45aeff433c8382))
* implement Redis backup restore ([8e6cad3](https://github.com/glincker/levelrail/commit/8e6cad3ab10f6e9fc6bb151489212bfc5df43b0e))
* implement rolling deploy strategy ([#171](https://github.com/glincker/levelrail/issues/171)) ([2b6c679](https://github.com/glincker/levelrail/commit/2b6c679ddd0c6b5941f9823bff0b091409fa3344))
* ingress settings and domains API endpoints ([189e9b3](https://github.com/glincker/levelrail/commit/189e9b3c812311823212fd19387531c213266ed8))
* ingress_settings store for ACME toggle and primary domain ([2d3e226](https://github.com/glincker/levelrail/commit/2d3e22629d5dfa628262e032537f72fb28639f2b))
* land on the live build log after triggering a build ([#67](https://github.com/glincker/levelrail/issues/67)) ([080a67e](https://github.com/glincker/levelrail/commit/080a67e0752965179a389fb7d88ff19b942f3025))
* let operators pick between CNAME, A, and AAAA for domain setup ([#189](https://github.com/glincker/levelrail/issues/189)) ([6229630](https://github.com/glincker/levelrail/commit/62296306616d42f46f59972d697bae8a136d5734))
* levelrail-cli version command and CHANGELOG ([#301](https://github.com/glincker/levelrail/issues/301)) ([947f147](https://github.com/glincker/levelrail/commit/947f1473869e305b7bef09f17c5e29c5d5e79c33))
* lightweight non-RBAC Projects grouping ([96f5c23](https://github.com/glincker/levelrail/commit/96f5c2393863602d831ede67c76664624bd9816d))
* list every container on a node, not just Levelrail-managed apps ([#326](https://github.com/glincker/levelrail/issues/326)) ([73d0f17](https://github.com/glincker/levelrail/commit/73d0f1747d0e7a0816834a798330455552c47978))
* list secret keys with reversible lock toggle in SecretsEditor ([5cf50a5](https://github.com/glincker/levelrail/commit/5cf50a54a8937b6f08b6d7bb05b55359087a8032))
* live per-node alert status for patch_status, node_disk_space, node_resource_usage ([#304](https://github.com/glincker/levelrail/issues/304)) ([94caeed](https://github.com/glincker/levelrail/commit/94caeed06a9d1a2b9f9dc3e01a85aa4370ec56b8))
* live SSE log broadcaster and stream endpoint for app containers ([ab4670f](https://github.com/glincker/levelrail/commit/ab4670fce56c0b93bd5d6e7a5acb216e56036e10))
* live-tailing terminal viewer for app container logs ([1989c77](https://github.com/glincker/levelrail/commit/1989c7715b7c732f964e0c2595813829850e4ef2))
* log export as a downloadable text file ([#276](https://github.com/glincker/levelrail/issues/276)) ([758097a](https://github.com/glincker/levelrail/commit/758097abe3ac96b911db9e7dd83f38c925a3ce79))
* make the New resource wizard friendlier to non-technical users ([#70](https://github.com/glincker/levelrail/issues/70)) ([a692ae5](https://github.com/glincker/levelrail/commit/a692ae5a649cb74541d4b297b3d9902bcb949c15))
* managed database logs and metrics ([#225](https://github.com/glincker/levelrail/issues/225)) ([2d882ab](https://github.com/glincker/levelrail/commit/2d882ab8cd2767f2b61129abf27517cc749ec5c9))
* manual Docker disk/image/volume pruning ([6577add](https://github.com/glincker/levelrail/commit/6577addda16ece81ab240c842f772b345c8afcf3))
* manual GitHub App connect flow, domain disclaimer on automated setup ([#104](https://github.com/glincker/levelrail/issues/104)) ([97e242b](https://github.com/glincker/levelrail/commit/97e242bfead5974553d2890b437beac1062081cd))
* master key rotation for envelope-encrypted secrets ([#295](https://github.com/glincker/levelrail/issues/295)) ([592b779](https://github.com/glincker/levelrail/commit/592b7792ecafec9f3b6ff6de7d97ba2e27088bbf))
* MCP tools for feature flags, doctor, webhook deliveries, backup verification, deploy compare, notification deliveries ([#274](https://github.com/glincker/levelrail/issues/274)) ([3b84bc8](https://github.com/glincker/levelrail/commit/3b84bc8f56efd8813ecb552a04948b5a4c329406))
* memory/CPU resource limits for databases ([f4a3b9f](https://github.com/glincker/levelrail/commit/f4a3b9f728db3f98087e3b82b12db61fe8cfcde8))
* MongoDB as a managed database engine ([#120](https://github.com/glincker/levelrail/issues/120)) ([f33de88](https://github.com/glincker/levelrail/commit/f33de881af0b435560cd9eb3862ed4d012ecd874))
* multi-service apps stage 2 (deploy fan-out + per-app Docker networking) ([#75](https://github.com/glincker/levelrail/issues/75)) ([db6e96e](https://github.com/glincker/levelrail/commit/db6e96eebf54e444e77cd19fd4d260cf5039768c))
* multi-service support in apps create --interactive ([#349](https://github.com/glincker/levelrail/issues/349)) ([31c78aa](https://github.com/glincker/levelrail/commit/31c78aaa37a692cc4a34ddd6c896a0574053cce2))
* multi-user sessions, OAuth sign-in (Google/GitHub), users management ([8a39531](https://github.com/glincker/levelrail/commit/8a39531eb30e51fcfa24a9ad62d8f5304998c3cb))
* multi-user sessions, OAuth sign-in, users management API ([b555e67](https://github.com/glincker/levelrail/commit/b555e6758e109414f746eca210406633c55b8c37))
* named credentials profiles (--profile / APP_PROFILE) ([#315](https://github.com/glincker/levelrail/issues/315)) ([f90903b](https://github.com/glincker/levelrail/commit/f90903bc1cce828b40d50153ea0769ce61dbcb7c))
* named-volume support for ordinary application services ([#76](https://github.com/glincker/levelrail/issues/76)) ([6ba605f](https://github.com/glincker/levelrail/commit/6ba605f062fa5f48f8bdc755cde26b27226d17c1))
* node CPU/memory alert rule (node_resource_usage) ([#297](https://github.com/glincker/levelrail/issues/297)) ([ca49158](https://github.com/glincker/levelrail/commit/ca4915875760e50df92556c30d76a80d0cde59a8))
* node-level resource dashboard ([224e8fb](https://github.com/glincker/levelrail/commit/224e8fb8a911de1e2de83ceaf38acf8bddf6483a))
* non-interactive one-off exec in app containers ([d37e3a0](https://github.com/glincker/levelrail/commit/d37e3a0d7486df7581e6694ef957b13f5c5f47b3))
* notification channel test-send delivery history and CLI/UI wiring ([#267](https://github.com/glincker/levelrail/issues/267)) ([470f2ff](https://github.com/glincker/levelrail/commit/470f2ff34dfed21df1fc80f32cfe589beccb2dcb))
* OAuth sign-in UI, OAuth and Users settings pages ([8f554c6](https://github.com/glincker/levelrail/commit/8f554c66c874ab9a5d862c8996c831e328ddb74e))
* PagerDuty and Microsoft Teams notification channels ([#151](https://github.com/glincker/levelrail/issues/151)) ([93409d1](https://github.com/glincker/levelrail/commit/93409d167b325112c5f896da0fc00177b9dd4c89))
* paginate backup execution history ([#143](https://github.com/glincker/levelrail/issues/143)) ([cb3686f](https://github.com/glincker/levelrail/commit/cb3686f82ec4d96ddbffee6faa2e227bfdb560f8))
* per-domain maintenance mode ([#360](https://github.com/glincker/levelrail/issues/360)) ([6610745](https://github.com/glincker/levelrail/commit/661074581ea2a2219bb10ad9adc1e70412e96e5f))
* per-user RBAC, extending the existing ability system to sessions ([#131](https://github.com/glincker/levelrail/issues/131)) ([6d76d9d](https://github.com/glincker/levelrail/commit/6d76d9db316e94902fda18c5bdfd99b8e3d11308))
* persisted per-app git source + multi-app GitHub webhook ([531afd4](https://github.com/glincker/levelrail/commit/531afd4e60155afbd8cd8a60a405f223d301aa31))
* persistent restart-required signal for env var changes ([#263](https://github.com/glincker/levelrail/issues/263)) ([d51f5fa](https://github.com/glincker/levelrail/commit/d51f5fa1199ebdc35fde53dffe9d5ac126f7e507))
* post GitHub PR comments and commit statuses for preview deploys ([#361](https://github.com/glincker/levelrail/issues/361)) ([2afbafb](https://github.com/glincker/levelrail/commit/2afbafb9e7a08e5c8d04b5034621310406837616))
* pre/post-deploy hook commands ([#362](https://github.com/glincker/levelrail/issues/362)) ([a296cb3](https://github.com/glincker/levelrail/commit/a296cb33fc3931fdca3c062cb8700c8175a0e018))
* preview environments per pull request ([#246](https://github.com/glincker/levelrail/issues/246)) ([0417adb](https://github.com/glincker/levelrail/commit/0417adbd6f3a499dd428d5e088b4486088d1832d))
* proactive alerting for certificate expiry ([#283](https://github.com/glincker/levelrail/issues/283)) ([c57381e](https://github.com/glincker/levelrail/commit/c57381e6ff9eb43aa67d7e9a11b09e748cc4b433))
* proactive domain_health alert rule kind ([#308](https://github.com/glincker/levelrail/issues/308)) ([6b9f241](https://github.com/glincker/levelrail/commit/6b9f241e35437fd0b742d158195ce4ebe9299bb3))
* proactive node disk space alerting ([#293](https://github.com/glincker/levelrail/issues/293)) ([11b089c](https://github.com/glincker/levelrail/commit/11b089c6d35fb67daad3b47b60c7855c493fb674))
* proactive node patch status alerting ([#289](https://github.com/glincker/levelrail/issues/289)) ([0781c20](https://github.com/glincker/levelrail/commit/0781c20db34ccc190ae2b0159dba359d8e5acf7f))
* promote an app's image across environments in the same project ([#278](https://github.com/glincker/levelrail/issues/278)) ([eb9883d](https://github.com/glincker/levelrail/commit/eb9883d9bafc3ee30a183e7bb0d40c7240516784))
* protected environments with confirm-to-deploy friction gate ([#282](https://github.com/glincker/levelrail/issues/282)) ([c91eef6](https://github.com/glincker/levelrail/commit/c91eef6aa4c147f6dc06a331d734491fec82e106))
* Pushover notification channel ([#126](https://github.com/glincker/levelrail/issues/126)) ([47cf081](https://github.com/glincker/levelrail/commit/47cf08131eafce198e1ea42b5f504b5a1b32095d))
* Railpack auto-detection for Node.js and Go builds ([ba9d15b](https://github.com/glincker/levelrail/commit/ba9d15b5ace9d4f5e6ff0f85966dd793119a03d5))
* read-only dashboard visibility for static sites ([8040079](https://github.com/glincker/levelrail/commit/8040079999e499701aa20562f77e21f260103cc7))
* read-only deploy failure and crashloop diagnosis ([#268](https://github.com/glincker/levelrail/issues/268)) ([eba61a9](https://github.com/glincker/levelrail/commit/eba61a9867fdfd92b06f0a7174ae3b68b89df262))
* real ACME issuer option in ingress config builder ([dd3e709](https://github.com/glincker/levelrail/commit/dd3e7098d609bd8ad093839b396e4746743b692e))
* real ACME issuer, platform primary domain, and centralized Domains page ([8192230](https://github.com/glincker/levelrail/commit/81922302e92b2a5a560ee250b0a0a072be6c76b3))
* real app-to-database attachment ([#146](https://github.com/glincker/levelrail/issues/146)) ([f6cee9d](https://github.com/glincker/levelrail/commit/f6cee9de5b45cd6362ac513a08b7d4c1f08d385c))
* real deploy history, rollback, and build-log persistence ([272c104](https://github.com/glincker/levelrail/commit/272c1045be687686a30b1151ff5e8e8d817ce711))
* real multi-marker deploy history on the metrics chart ([3655449](https://github.com/glincker/levelrail/commit/3655449e78e04147a2e33c38de1034e0626cb07f))
* real S3-compatible upload client for backup targets ([fef6b4b](https://github.com/glincker/levelrail/commit/fef6b4b2eae170ee7492aead973c8565ebad26fe))
* real-time deploy stage timeline and in-progress banner ([#158](https://github.com/glincker/levelrail/issues/158)) ([59f61ba](https://github.com/glincker/levelrail/commit/59f61bab5555853a1d3d468365f3bca35dd44c03))
* real-time live log streaming for app containers ([7f37281](https://github.com/glincker/levelrail/commit/7f3728115f895f6fdcbaf3dc48f8368338cec85b))
* redesign deploy detail page with metadata card and collapsible stages ([#165](https://github.com/glincker/levelrail/issues/165)) ([453b610](https://github.com/glincker/levelrail/commit/453b6101e07aac2fc56b9f4ced514c972d98bd86))
* redesign New Resource picker into a categorized, searchable modal ([#110](https://github.com/glincker/levelrail/issues/110)) ([6ae5aa6](https://github.com/glincker/levelrail/commit/6ae5aa6bf224b49fb2c07e9b5e302d4a81af5842))
* registry credentials for pulling private images ([#130](https://github.com/glincker/levelrail/issues/130)) ([fbc1bb2](https://github.com/glincker/levelrail/commit/fbc1bb213db3498fa04199de5a2ab6f45e6f9ed3))
* relabel git-source wizard card, elevate Railpack, add connect-GitHub CTA and domain field ([#68](https://github.com/glincker/levelrail/issues/68)) ([1bbf90e](https://github.com/glincker/levelrail/commit/1bbf90e31790e3be8b10f4e45fe92ba40d4146bf))
* replace one-off empty states with shared EmptyState component ([#164](https://github.com/glincker/levelrail/issues/164)) ([2a998d4](https://github.com/glincker/levelrail/commit/2a998d4e5456e87016d6dd2fe594cb9a4ef23122))
* replace single-admin store with multi-user users table ([65bda2b](https://github.com/glincker/levelrail/commit/65bda2bf5e506ded2a86ba08bae01ff4bad4f9b7))
* required-check CI gate, CodeQL path filtering, label taxonomy and auto-labeler ([#95](https://github.com/glincker/levelrail/issues/95)) ([116d50f](https://github.com/glincker/levelrail/commit/116d50f03692a84bb8c626da682ae497d90005bc))
* resolve SERVICE_FQDN_* magic vars to a service's own assigned domain ([#113](https://github.com/glincker/levelrail/issues/113)) ([8a1465a](https://github.com/glincker/levelrail/commit/8a1465addbe9fca34b1b247955004c8c3105ca52))
* resolve template SERVICE_ magic vars in compose deploys ([#108](https://github.com/glincker/levelrail/issues/108)) ([3198c84](https://github.com/glincker/levelrail/commit/3198c846a2eddac0ba59d3eabcdd4986d36d6027))
* restore a backup into a brand-new database, alongside in-place restore ([#310](https://github.com/glincker/levelrail/issues/310)) ([0ab0e33](https://github.com/glincker/levelrail/commit/0ab0e3399761e316108f73da08892340f5f7596c))
* restore app volume backups as a new, standalone volume ([#313](https://github.com/glincker/levelrail/issues/313)) ([2b5c60a](https://github.com/glincker/levelrail/commit/2b5c60a1a97dbd0c092fd5b7497b9b375c0216c8))
* reuse GitRepoSourcePicker in GitSourceCard ([#229](https://github.com/glincker/levelrail/issues/229)) ([d75549f](https://github.com/glincker/levelrail/commit/d75549fd81448567087182c847585978cfacb02d))
* scheduled database backup configuration UI and CLI ([#174](https://github.com/glincker/levelrail/issues/174)) ([cae179e](https://github.com/glincker/levelrail/commit/cae179e3a82a986a3be58858a7149866fa9a44ef))
* scheduled/cron backups ([0d5f370](https://github.com/glincker/levelrail/commit/0d5f370be40963b52d329a9d094fa15b43db9cb1))
* scope new-resource picker to the caller's intent ([#254](https://github.com/glincker/levelrail/issues/254)) ([9228977](https://github.com/glincker/levelrail/commit/9228977fa4901c3afcef1a9a05106b602c03f287))
* secret key list/lock API + scope deploy trigger card to Overview/Deploys ([35601c6](https://github.com/glincker/levelrail/commit/35601c67b15b574fdef6e69d9cfceb223dba1472))
* service templates, team invites, deploy comparison, notification channels, and MCP tools ([b71b9bd](https://github.com/glincker/levelrail/commit/b71b9bddb1afef8b85e28e42b7f1a4138db8c399))
* settings hub, global search, updates page, and ingress DNS transparency ([#111](https://github.com/glincker/levelrail/issues/111)) ([cd9c327](https://github.com/glincker/levelrail/commit/cd9c327b6d421f8f737f112f7a4170caafe73313))
* shared/group env vars at the project level ([7078159](https://github.com/glincker/levelrail/commit/7078159b5e3773e5dcd7ead9e4ccf536b00b7b0f))
* shell completion for levelrail-cli (bash, zsh, fish) ([#270](https://github.com/glincker/levelrail/issues/270)) ([cdc18f4](https://github.com/glincker/levelrail/commit/cdc18f4bdeed77dff5f1ec943bf29775dc740464))
* splice generated secrets into composite env values ([#118](https://github.com/glincker/levelrail/issues/118)) ([3120457](https://github.com/glincker/levelrail/commit/31204575b47a267c42a9e2f0fab38fc2e371b469))
* storage as an app resource (R2/S3) ([6964d72](https://github.com/glincker/levelrail/commit/6964d72c11349f6e46bdd0482ca10f60491febe2))
* surface compose restart: and networks: as non-blocking notices ([#287](https://github.com/glincker/levelrail/issues/287)) ([002bd8f](https://github.com/glincker/levelrail/commit/002bd8ff8b367bbc43c9ebbf5da8e0e649fe6a12))
* surface deploy strategy and replicas on the app screen ([2878e9b](https://github.com/glincker/levelrail/commit/2878e9b5cadb55d392eeae4abcdf7b2bc2d58e60))
* surface Docker daemon reachability as a dashboard-wide health check ([#259](https://github.com/glincker/levelrail/issues/259)) ([9276ff2](https://github.com/glincker/levelrail/commit/9276ff2aead57864ab4f4596efa37721905d0bbf))
* swap memory and CPU pinning (cpuset) resource limits ([#233](https://github.com/glincker/levelrail/issues/233)) ([2e2a09b](https://github.com/glincker/levelrail/commit/2e2a09b6742f11abf644e418739f8c47387b7d9c))
* test registry credentials before deploy relies on them ([#291](https://github.com/glincker/levelrail/issues/291)) ([f4c8721](https://github.com/glincker/levelrail/commit/f4c8721a3b53d732ed5aece234ef3516e45fe6ae))
* thread ingress settings into the ingress reconciler ([96f984d](https://github.com/glincker/levelrail/commit/96f984dfeeedfcd289399c277ba4bca8495a5373))
* TOTP two-factor authentication for admin login ([#114](https://github.com/glincker/levelrail/issues/114)) ([55ec280](https://github.com/glincker/levelrail/commit/55ec28035308c247d33b71edb83df747eef20bdb))
* track commit sha and trigger source on deploy attempts ([8894f40](https://github.com/glincker/levelrail/commit/8894f4065bed1f7da83cceaa3d24d34cbe9cc788))
* translate compose healthcheck blocks into readiness probes ([#286](https://github.com/glincker/levelrail/issues/286)) ([888c221](https://github.com/glincker/levelrail/commit/888c221218fe1d1359e7c6aac89ead3fbd7a5b9a))
* trigger and track a real database backup ([e93c88c](https://github.com/glincker/levelrail/commit/e93c88c948557fdea40c7ee5380c1e0d4ad7195f))
* trigger and track database backups from the database page ([600b294](https://github.com/glincker/levelrail/commit/600b294a53d5f9f2c88c384a08c25f1ad68d7e65))
* unify git provider connect flow, fix missing git-source and build bugs ([#227](https://github.com/glincker/levelrail/issues/227)) ([b13deaa](https://github.com/glincker/levelrail/commit/b13deaa6c5dbeae8952a50dffc4883057f183e2f))
* unify webhook-triggered and manual multi-service deploys ([#241](https://github.com/glincker/levelrail/issues/241)) ([669ede6](https://github.com/glincker/levelrail/commit/669ede6f299dd704892f75ed1e1a611dba5bd3a2))
* v1 install script, systemd unit, release build workflow ([#44](https://github.com/glincker/levelrail/issues/44)) ([567af6e](https://github.com/glincker/levelrail/commit/567af6ee08177b12b1c51f7f8df7da9267253dc2))
* webhook delivery history and replay ([#269](https://github.com/glincker/levelrail/issues/269)) ([5776a64](https://github.com/glincker/levelrail/commit/5776a647e38ea72af8abb4fee3f04c6ec34c9c65))
* wildcard domain support via Cloudflare DNS-01 ([#152](https://github.com/glincker/levelrail/issues/152)) ([afae9c7](https://github.com/glincker/levelrail/commit/afae9c7f8c46707232f09c5347a534b2e67928e8))
* wire alert rules to global notification channels ([bdc2b1d](https://github.com/glincker/levelrail/commit/bdc2b1dafbf495059a3fc337eaec30c961295125))
* wire developer-view toggle into the Environment section ([4216271](https://github.com/glincker/levelrail/commit/421627181cf58d08922737a29e1fd8124c7c5a11))
* wire Dockerfile build args through app spec, API, CLI, and UI ([#155](https://github.com/glincker/levelrail/issues/155)) ([9367d6c](https://github.com/glincker/levelrail/commit/9367d6cb7279a465f80f19f4f10d439845804443))
* wire IAM policy resource-scoped enforcement into apps/databases routes ([#321](https://github.com/glincker/levelrail/issues/321)) ([f0482a3](https://github.com/glincker/levelrail/commit/f0482a39893446e334ea3663097f1d8d388735cd))
* wire mesh DNS server into container creation ([73b5377](https://github.com/glincker/levelrail/commit/73b53774ffba8f1f7c03f82d276e92cba888ec03))
* wire OAuth secrets, update recover-admin for multi-user store ([6e171d7](https://github.com/glincker/levelrail/commit/6e171d7be3eb0e8cc7ac183229570b6fade516b9))
* wire prebuilt-image build type into CLI, UI, and git-source validation ([#129](https://github.com/glincker/levelrail/issues/129)) ([9903572](https://github.com/glincker/levelrail/commit/99035722a83e286a053305421cf9750a13165ba3))


### Bug Fixes

* accessibility gaps in git picker, log terminal, and nav sidebars ([#232](https://github.com/glincker/levelrail/issues/232)) ([5f206a8](https://github.com/glincker/levelrail/commit/5f206a83df2b469e0c13ac109364c09931d54749))
* accessible names for placeholder-only domain/env form inputs ([0888368](https://github.com/glincker/levelrail/commit/0888368458dc4663d18356a72e01c7ca6b03e00e))
* adapt notification_channel.go to the email.Sender interface ([efc055c](https://github.com/glincker/levelrail/commit/efc055c91a9d35e9b2c1161a922f4c5b4301cd25))
* add accessible names to per-row feature flag toggle and rollout input ([#275](https://github.com/glincker/levelrail/issues/275)) ([a0edb7f](https://github.com/glincker/levelrail/commit/a0edb7f79c6f1cab0cfe19cee704075dbed2a67a))
* add missing --json support to three CLI clear commands ([#271](https://github.com/glincker/levelrail/issues/271)) ([50bac91](https://github.com/glincker/levelrail/commit/50bac91fc112eff5d2e5bc377cf19c3c29c788f7))
* add TTL fallback sweep for preview environments across all git providers ([#281](https://github.com/glincker/levelrail/issues/281)) ([e0db26e](https://github.com/glincker/levelrail/commit/e0db26ea31fc6f2bf7e7fd450bc7cc974c722605))
* allow railpack build type through apps create ([#147](https://github.com/glincker/levelrail/issues/147)) ([c53543d](https://github.com/glincker/levelrail/commit/c53543de6749c3b415f282481c5467460f052fd4))
* async build trigger, private repo auth, and ability-gated token minting ([#64](https://github.com/glincker/levelrail/issues/64)) ([f6ca950](https://github.com/glincker/levelrail/commit/f6ca950dadb4e6456c2eb324f44cd6142acf7adc))
* avoid BuildKit MergeOp deadlock in Railpack deploy image assembly ([#149](https://github.com/glincker/levelrail/issues/149)) ([f9d3158](https://github.com/glincker/levelrail/commit/f9d315854a0b2918c318de553d179ea50fe6a4f8))
* clear stored secrets when disconnecting a GitHub App ([4055351](https://github.com/glincker/levelrail/commit/40553519eb3f3bc0f44628eb464f5747e6ec28cd))
* close forgot-password rate-limit bypass, remove dead admin-email frontend code ([fe52150](https://github.com/glincker/levelrail/commit/fe521507e35cc720eb7086e963e22182ba72dbe2))
* close no-auth confirmation gap for KeyDB/Dragonfly, polish secrets CLI help ([#303](https://github.com/glincker/levelrail/issues/303)) ([3d7d129](https://github.com/glincker/levelrail/commit/3d7d12994fd638ac6be88b7278c02759e20355fc))
* close pre-existing AppDetail test-fixture typecheck gaps ([#264](https://github.com/glincker/levelrail/issues/264)) ([0c9e76a](https://github.com/glincker/levelrail/commit/0c9e76ae2b42e9df79d79cb1b5b9b648de2306f6))
* correct misleading test name/comment on a secrets test ([49191f0](https://github.com/glincker/levelrail/commit/49191f0ff1ab60a9034fd15e8113810e0af7c2a3))
* crashloop alert's view-logs link goes to a dead same-page anchor ([#218](https://github.com/glincker/levelrail/issues/218)) ([3ed2889](https://github.com/glincker/levelrail/commit/3ed2889c74496fb73f107643bfced1d5c3c4e2f4))
* don't show a redundant inline error while the overwrite-confirm dialog is open ([6dbad34](https://github.com/glincker/levelrail/commit/6dbad34a294dfd16108ce1428a68f446da5aa5bc))
* drop stale preview-envs docs claim, skip live Docker tests in short mode ([#314](https://github.com/glincker/levelrail/issues/314)) ([f0a052e](https://github.com/glincker/levelrail/commit/f0a052e74c4fe9c20b3b9af21ed5a2291cbb430a))
* eliminate race in TestHandleTriggerBuild_RecordsDeployAttempt_Succeeded ([#298](https://github.com/glincker/levelrail/issues/298)) ([6094a5b](https://github.com/glincker/levelrail/commit/6094a5b248e958cf2c79d78369fbfe549db9b288))
* explain why the live logs tail is empty, don't just wait forever ([#161](https://github.com/glincker/levelrail/issues/161)) ([d90a2ea](https://github.com/glincker/levelrail/commit/d90a2eab497bab75998e7f52b70027212db6959a))
* feed persisted build logs to diagnose for build-phase failures ([#292](https://github.com/glincker/levelrail/issues/292)) ([b1a98b6](https://github.com/glincker/levelrail/commit/b1a98b6518ce9127ffbf0d9bf1f22095378dfcf2))
* fix overflowing create-resource picker, add category filter ([#255](https://github.com/glincker/levelrail/issues/255)) ([b73c49d](https://github.com/glincker/levelrail/commit/b73c49d6d87e3f7614c8b7ed7ca511e818555e14))
* force 0.1.0 as release-please's first proposed version ([#372](https://github.com/glincker/levelrail/issues/372)) ([bf5ad96](https://github.com/glincker/levelrail/commit/bf5ad960d6388b904608bde54e11f73616b0b502))
* gate one-off container exec at AbilityRoot, not AbilityDeploy ([c2cb301](https://github.com/glincker/levelrail/commit/c2cb301b13b06d20f15e9e7d689741c32d4f71d4))
* generate routeTree.gen.ts before web lint, trim test duplication ([#116](https://github.com/glincker/levelrail/issues/116)) ([5bc54e9](https://github.com/glincker/levelrail/commit/5bc54e9aa674f21f478a056a394de8f3535b2b2e))
* get the main frontend bundle under the 500kB warning threshold ([fe49363](https://github.com/glincker/levelrail/commit/fe49363bff90ba603d485b354d99ae474407abe8))
* guard ClickHouse restore live test against entrypoint's temp-server handoff ([#312](https://github.com/glincker/levelrail/issues/312)) ([807a297](https://github.com/glincker/levelrail/commit/807a2978ab2b4bba1c86a00041ff390a78b91e26))
* image-sourced deploys show a clear no-build-output message ([914a5ee](https://github.com/glincker/levelrail/commit/914a5ee3f48c476734b79dc7b225a249dcadc041))
* image-sourced deploys show a clear no-build-output message instead of hanging on 'Waiting for log output...' ([0ac7e1f](https://github.com/glincker/levelrail/commit/0ac7e1f9dcbb49a53ce8244817438ed753a19119))
* land signed-in users on the dashboard, not /apps ([#66](https://github.com/glincker/levelrail/issues/66)) ([9820068](https://github.com/glincker/levelrail/commit/98200688dc94b8375e6d39a4095f4b4677759eb7))
* live deploy log stream stuck on zero output ([f365ad7](https://github.com/glincker/levelrail/commit/f365ad7fe01a43f44becec5ad6d52b2fd13929b2))
* make password-reset token single-use atomic, tidy go.mod, trim comments ([df72b84](https://github.com/glincker/levelrail/commit/df72b84916b27e0bae201b7f7aa7c7b7038c5470))
* mark orphaned deploy attempts as failed on startup ([#159](https://github.com/glincker/levelrail/issues/159)) ([af04e62](https://github.com/glincker/levelrail/commit/af04e62e341e47903b4e9ff95433539f0f5263c4))
* move showDeployTrigger's useRouterState above the early-return ([faaf90e](https://github.com/glincker/levelrail/commit/faaf90ee65c823fb0cdddc1c201ff5611221ba31))
* pin cel-go back to 0.28.1, incompatible with pinned Caddy version ([#134](https://github.com/glincker/levelrail/issues/134)) ([be72bc2](https://github.com/glincker/levelrail/commit/be72bc24a6a08946fdd3a0163df1f53d5212316c))
* pin golangci-lint-action to a commit SHA, suppress a false-positive Sonar finding ([#352](https://github.com/glincker/levelrail/issues/352)) ([fd6aeb0](https://github.com/glincker/levelrail/commit/fd6aeb057ae14c1db5fb50adbf1dc7e0c904d99a))
* point install.sh at the real first-run registration path ([#325](https://github.com/glincker/levelrail/issues/325)) ([d4840af](https://github.com/glincker/levelrail/commit/d4840af2983a8bff894e12935ce0ba872641e7d7))
* poll for post-stop/remove state on CI's daemon ([4847f8a](https://github.com/glincker/levelrail/commit/4847f8aee0bbea0f4645fd0b417a2e943e22c4df))
* poll for stopped state in Stop/Remove live test ([2a4ae1b](https://github.com/glincker/levelrail/commit/2a4ae1b2e07ce985fdacb1aeb6fa2ef0792120f3))
* poll for stopped state in Stop/Remove live test instead of asserting immediately ([7824a79](https://github.com/glincker/levelrail/commit/7824a79ca25d0e320b6fe2493af36a3ca15ffe2b))
* pre-fill and suggest commands in the exec panel ([#327](https://github.com/glincker/levelrail/issues/327)) ([a3fc79d](https://github.com/glincker/levelrail/commit/a3fc79da0e38348c5f13df10821eb9aff53cad9f))
* raise internal/api CI test timeout to fix false-failure panics on main ([908bea4](https://github.com/glincker/levelrail/commit/908bea46e1daffd3d7df94ae0db6e494bec4ce87))
* raise internal/api's CI test timeout to 25m ([2670e8f](https://github.com/glincker/levelrail/commit/2670e8f9dfd6709c89d3d7e5ce303533751a9fdb))
* re-ensure a container's network before restarting it ([#150](https://github.com/glincker/levelrail/issues/150)) ([180bf63](https://github.com/glincker/levelrail/commit/180bf639ad754b1206cadc535fed4e27d61b56f7))
* record a deploy attempt when an app is created with a real image ([#154](https://github.com/glincker/levelrail/issues/154)) ([189ae19](https://github.com/glincker/levelrail/commit/189ae19aadb09164ff78d74a009e9c999d2c4aa1))
* record deploy attempts for compose deploys and image-changing updates ([#256](https://github.com/glincker/levelrail/issues/256)) ([67065ee](https://github.com/glincker/levelrail/commit/67065ee8cd6110cd11396380e671711036441499))
* recreate a container whose Start fails even after EnsureNetwork ([#153](https://github.com/glincker/levelrail/issues/153)) ([30af32a](https://github.com/glincker/levelrail/commit/30af32a9e667e1df9be110881cc8b0f47d732447))
* reduce SonarCloud duplication flagged after [#228](https://github.com/glincker/levelrail/issues/228) merged ([#231](https://github.com/glincker/levelrail/issues/231)) ([ae21dbd](https://github.com/glincker/levelrail/commit/ae21dbd37b87a8a693a044d7c255b2ec20fba830))
* reject ACME contact emails with a display name ([f55714f](https://github.com/glincker/levelrail/commit/f55714f5efe01e49aa8df1d41416971d90e71b90))
* renumber cloudflare-tunnel migration to 0049, collided with 0047 ([#142](https://github.com/glincker/levelrail/issues/142)) ([20bbaf2](https://github.com/glincker/levelrail/commit/20bbaf250aa2c9db813cfcb0c516266f36320284))
* renumber deploy_attempts_commit_source migration to 0025 ([84a30a0](https://github.com/glincker/levelrail/commit/84a30a0c08dcfa6e47728a5e6aae59a306d388f7))
* renumber domain-basic-auth migration to 0053, collided with 0052 ([#166](https://github.com/glincker/levelrail/issues/166)) ([3107714](https://github.com/glincker/levelrail/commit/31077143210ace7f7da730be66e38d318ff4bfbb))
* renumber github app connection migration to 0029 ([da478e0](https://github.com/glincker/levelrail/commit/da478e09e0557a0c55355eae43d230a1d3cab684))
* renumber ingress_settings migration to 0024 ([df671a9](https://github.com/glincker/levelrail/commit/df671a90266496959d39a71d3b680e4ed480783b))
* renumber migration to 0028 (0027 claimed by service_labels) ([a48c436](https://github.com/glincker/levelrail/commit/a48c4368d060de4128fadcfc5698a89e323a3c20))
* renumber migration to 0030 (0029 claimed by service_git_sources) ([f93c3c6](https://github.com/glincker/levelrail/commit/f93c3c6bb3e98d347aa63bd187d8ec0426fee8d9))
* renumber migrations past 0030_service_storage_target.sql ([89b2f0e](https://github.com/glincker/levelrail/commit/89b2f0ebee520377f61be37309a6296fdb157e9b))
* renumber oidc-provider migration to 0054, collided with 0053 ([#168](https://github.com/glincker/levelrail/issues/168)) ([448d960](https://github.com/glincker/levelrail/commit/448d96031b3f41f0dcd60e401708252b9336fb0f))
* renumber secret-lock migration to 0038 (0037 collision with PR [#56](https://github.com/glincker/levelrail/issues/56)) ([27c275a](https://github.com/glincker/levelrail/commit/27c275add0d99be6edcda5ffd0b1e303265ebc8b))
* renumber users migration to 0035, dedupe nullableString helper ([3ca070a](https://github.com/glincker/levelrail/commit/3ca070afd9ce2040c8ffbc3a5228da3f8e13e796))
* require MySQL readiness probe to hold twice before proceeding ([96442a9](https://github.com/glincker/levelrail/commit/96442a9322a99b80ced58c5a1c82cf9ebbcd6b0c))
* resolve duplicate migration version 0052 ([#167](https://github.com/glincker/levelrail/issues/167)) ([1bf10f1](https://github.com/glincker/levelrail/commit/1bf10f1918b31ed2338f4a8ff8417e6e8a6e00a4))
* resolve migration 0030 number collision (github-app vs storage-target) ([8b11236](https://github.com/glincker/levelrail/commit/8b11236a4b52223c1fd7045fd14da18c5172465a))
* resolve migration 0030 number collision between github-app and storage-target ([47ecc8c](https://github.com/glincker/levelrail/commit/47ecc8c4790841fd370337ce08172f05c259c29e))
* restore docker/docker + go-connections to versions internal/build/build.go's ImageLoadWithQuiet call needs ([#100](https://github.com/glincker/levelrail/issues/100)) ([4d36c69](https://github.com/glincker/levelrail/commit/4d36c6963f195ca0eccf52d3a50088ee023e5ab6))
* restore frontend checks in the pre-commit hook ([#72](https://github.com/glincker/levelrail/issues/72)) ([e5e3887](https://github.com/glincker/levelrail/commit/e5e388727949f1b5045722defa1c26d9126ef8d4))
* restore main build and resolve SonarCloud findings on multi-service apps ([#99](https://github.com/glincker/levelrail/issues/99)) ([3416514](https://github.com/glincker/levelrail/commit/3416514abafd1d28b7253fe2bd93ba7452549df2))
* restrict git branch listing to http/https schemes ([0436b01](https://github.com/glincker/levelrail/commit/0436b01310068263b0aa98bfbe0675c2e2474731))
* revert docker/docker, docker/go-connections, cel-go bumps ([#98](https://github.com/glincker/levelrail/issues/98)) ([e4a0dc2](https://github.com/glincker/levelrail/commit/e4a0dc27037d145103010addf716f55479cadf82))
* revert typescript to 6.0.x, main is broken for npm ci ([#96](https://github.com/glincker/levelrail/issues/96)) ([aedf340](https://github.com/glincker/levelrail/commit/aedf340b9b954cb0e93dd9f4e0ca690c5c2c3700))
* rework forgot-password and admin-email for the multi-user model ([159e068](https://github.com/glincker/levelrail/commit/159e0683e36a406ad6257c7315834a56c1505b33))
* satisfy golangci-lint (revive, unparam) and fix dangling doc refs ([a54dcd1](https://github.com/glincker/levelrail/commit/a54dcd1c5ea15800155d0fbc5938b81736480c51))
* scope deploy trigger card to Overview and Deploys sections ([1f79a92](https://github.com/glincker/levelrail/commit/1f79a92fd004f0aa3631c9d9c2b3ee29799f012c))
* scope MongoDB restore to drop non-system databases first ([#309](https://github.com/glincker/levelrail/issues/309)) ([19d0323](https://github.com/glincker/levelrail/commit/19d0323058db52f9256e9d19961331234a168a68))
* set explicit Content-Type on remaining webhook-derived response bodies ([#249](https://github.com/glincker/levelrail/issues/249)) ([1bd2238](https://github.com/glincker/levelrail/commit/1bd22389e898ed74d40d240cff29317f2c16dac1))
* small UX polish bundle (git-source validation, stale doc comment, database status dots) ([#223](https://github.com/glincker/levelrail/issues/223)) ([a86503b](https://github.com/glincker/levelrail/commit/a86503b0259751eb0ce57543f38f24a20ce3abb1))
* stop bundling zod into the eager main chunk via reset-password validateSearch ([#230](https://github.com/glincker/levelrail/issues/230)) ([4a5cc80](https://github.com/glincker/levelrail/commit/4a5cc80eac1fca34dece64c2bac658b5b9ce1455))
* stop clipping browse-templates category headers in a nested scroll box ([#257](https://github.com/glincker/levelrail/issues/257)) ([c29ecf9](https://github.com/glincker/levelrail/commit/c29ecf9da92a641ab1b99673130061d816ef71b3))
* subscribe GitLab and Bitbucket webhooks to pull request events ([#253](https://github.com/glincker/levelrail/issues/253)) ([2eacc2f](https://github.com/glincker/levelrail/commit/2eacc2f4712e22d58721299d2f5a9703b816db35))
* suppress SonarCloud false-positive on the intentional unconditional backfill UPDATE ([#132](https://github.com/glincker/levelrail/issues/132)) ([4e45748](https://github.com/glincker/levelrail/commit/4e4574805b6737ad9121ec5430c281a076a86bbd))
* surface swap and CPU pinning limits on the app overview ([#234](https://github.com/glincker/levelrail/issues/234)) ([ecfcae5](https://github.com/glincker/levelrail/commit/ecfcae5036477113a14a7c7586c1e53f35852f99))
* TestValidateDatabaseResource's unknown-engine case used mongodb, now a real engine ([#122](https://github.com/glincker/levelrail/issues/122)) ([52492b9](https://github.com/glincker/levelrail/commit/52492b997c59c3793431ef1ec75534a1e9577dce))
* unlock build fields after a failed build trigger in git app wizard ([#224](https://github.com/glincker/levelrail/issues/224)) ([491e47c](https://github.com/glincker/levelrail/commit/491e47c84fe472395d8174979e9f9ee9b8f799e9))
* unstick finished-attempt deploy log SSE connection status ([ef97298](https://github.com/glincker/levelrail/commit/ef97298ba8cd34c6cfb639324b2d25c8d9ba8006))
* update Docker client call sites deprecated by the docker/docker 28.x bump ([#103](https://github.com/glincker/levelrail/issues/103)) ([0933d50](https://github.com/glincker/levelrail/commit/0933d5001647b1b9e6976acd452a8737ec42e548))
* use localeCompare when sorting env var keys in dev view ([#351](https://github.com/glincker/levelrail/issues/351)) ([534393d](https://github.com/glincker/levelrail/commit/534393d7572583e058d12a06fc26f1b01201ec44))
* verify github app installation status live against github, not just the local row ([#294](https://github.com/glincker/levelrail/issues/294)) ([d54e05d](https://github.com/glincker/levelrail/commit/d54e05da061ab401864609fe01864f7d5d822d35))
* warn on missing secrets master key before database creation ([3a113f8](https://github.com/glincker/levelrail/commit/3a113f83b397b5cec0fb571daddb5a373de98237))
* widen TestCertStorage_TouchLock_KeepsItFresh's timing margin ([#356](https://github.com/glincker/levelrail/issues/356)) ([dc55f2d](https://github.com/glincker/levelrail/commit/dc55f2d292666565b5a8458d56915ebd9080850d))
* wire Dragonfly into app.yaml spec and database URL resolution ([#187](https://github.com/glincker/levelrail/issues/187)) ([d5d6e58](https://github.com/glincker/levelrail/commit/d5d6e589a0a22a89e73a5253ebb618d5756201f2))


### Performance Improvements

* scan only new log lines for build-log hints ([36453f7](https://github.com/glincker/levelrail/commit/36453f7497771074d5c67e6a3974d10de2e8531f))

## Changelog

All notable changes to Levelrail are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
No tagged release exists yet, so everything below is unreleased. Once the
first version is tagged, `.github/workflows/release.yml` injects that tag
into `internal/version.Version`, and this file gains its first dated
version heading.

## Unreleased

### Added

- Version surface: the running build version (`internal/version.Version`,
  injected via `-ldflags` at release build time) is now checkable through
  `GET /api/v1/updates`, the Settings > Updates dashboard page, and
  `levelrail-cli version`.
- Migration and integration tooling: guided migration from Coolify,
  Dokploy, and CapRover, plus first-class Bitbucket Cloud and GitHub
  Enterprise Server support alongside GitHub.com.
- Operational safety nets: proactive alerting for certificate expiry,
  node disk space, node patch status, node CPU/memory usage, and repeated
  scheduled task failures; deploy failure and crashloop diagnosis; backup
  integrity verification with auto-verify after scheduled backups.
- Delivery workflow features: protected environments with a
  confirm-to-deploy gate, deploy comparison view, image promotion across
  environments, webhook delivery history with replay, audit log CSV
  export, and downloadable log export.
- Resource guidance: deterministic right-sizing recommendations for both
  apps and databases.
- Feature flags with live evaluation via existing API tokens, wired into
  the CLI, dashboard, and MCP tools.
- General per-actor API rate limiting.
- Guided first-run onboarding flow for zero-app instances.
- Expanded `levelrail-cli`: shell completion (bash, zsh, fish), a
  `doctor` preflight command, and CSV/JSON support across more commands.
- Additional MCP tools covering feature flags, doctor, webhook
  deliveries, backup verification, deploy comparison, and notification
  deliveries.

### Fixed

- A TTL fallback sweep now catches preview environments left behind by a
  missed pull-request-closed webhook, across all supported git providers.
- Persisted build logs now feed the crashloop/deploy diagnose flow for
  build-phase failures, not just runtime failures.
- GitHub App installation status is now verified live against GitHub
  rather than trusted from a possibly stale local row.

This list summarizes recent work rather than enumerating every merged
PR; see `git log` for the full, authoritative history.
