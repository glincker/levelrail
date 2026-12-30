---
title: "Template status"
description: Measured pass rate of the one-click template catalog from the local smoke run
"og:url": "https://docs.levelrail.com/templates-status"
---

Measured by the catalog smoke script (scripts/catalog-smoke.sh): each template's compose file is brought up with `docker compose up --wait`, checked for running and healthy containers, then torn down with its volumes. Host ports are dropped so runs never collide. Regenerate with `scripts/catalog-smoke.sh -r` (all of the top 50) or pass `-i id1,id2` for a subset. A fail with an unhealthy container means the template's own healthcheck never passed on this host, so check that healthcheck and the image first.

Per-template Arm support is on the [Arm64 compatibility](/arm-compatibility) page.

Last run: 2026-12-15 on an amd64 host with 2 vCPU. **99 of 109 passed (91%).** Templates that need operator configuration are skipped and listed in the run output, not counted.

| Template | Result | Seconds | Note |
| --- | --- | --- | --- |
| `2fauth` | pass | 12 |  |
| `actual-budget` | pass | 19 |  |
| `adminer` | pass | 35 |  |
| `alertmanager` | pass | 13 |  |
| `apprise-api` | pass | 15 |  |
| `appsmith` | pass | 126 |  |
| `archivebox` | pass | 67 |  |
| `authelia` | pass | 8 |  |
| `authentik` | pass | 199 |  |
| `backrest` | pass | 10 |  |
| `bentopdf` | pass | 14 |  |
| `bookstack` | pass | 35 |  |
| `bytestash` | pass | 13 |  |
| `changedetection` | pass | 21 |  |
| `consul` | pass | 11 |  |
| `couchdb` | pass | 13 |  |
| `crawl4ai` | pass | 98 |  |
| `cyberchef` | pass | 10 |  |
| `dashy` | pass | 56 |  |
| `directus` | pass | 138 |  |
| `docker-registry` | pass | 13 |  |
| `etcd` | pass | 27 |  |
| `excalidraw` | pass | 39 |  |
| `filebrowser` | pass | 7 |  |
| `filebrowser-quantum` | pass | 19 |  |
| `firefly-iii` | pass | 55 |  |
| `flame` | pass | 35 |  |
| `flatnotes` | pass | 37 |  |
| `forgejo` | pass | 16 |  |
| `ghost` | pass | 66 |  |
| `gitea` | pass | 55 |  |
| `glance` | pass | 44 |  |
| `goatcounter` | pass | 26 |  |
| `gotenberg` | pass | 89 |  |
| `gotify` | pass | 34 |  |
| `grafana` | pass | 129 |  |
| `headscale` | pass | 26 |  |
| `heimdall` | pass | 99 |  |
| `homepage` | pass | 32 |  |
| `homer` | pass | 17 |  |
| `immich` | pass | 159 |  |
| `influxdb` | pass | 38 |  |
| `it-tools` | pass | 54 |  |
| `jellyfin` | pass | 80 |  |
| `kavita` | pass | 112 |  |
| `keycloak` | pass | 27 |  |
| `kopia` | pass | 31 |  |
| `librespeed` | pass | 29 |  |
| `linkding` | pass | 82 |  |
| `listmonk` | pass | 60 |  |
| `lldap` | pass | 30 |  |
| `loki` | pass | 23 |  |
| `mailhog` | pass | 28 |  |
| `mailpit` | pass | 19 |  |
| `mattermost` | pass | 41 | amd64 run 2026-12-15 |
| `mealie` | pass | 39 |  |
| `meilisearch` | pass | 36 |  |
| `memcached` | pass | 56 |  |
| `memos` | pass | 21 |  |
| `metabase` | pass | 104 |  |
| `metube` | pass | 55 |  |
| `minio` | pass | 43 |  |
| `mosquitto` | pass | 7 |  |
| `n8n` | pass | 86 |  |
| `nats` | pass | 9 |  |
| `navidrome` | pass | 44 |  |
| `nextcloud` | pass | 119 |  |
| `nocodb` | pass | 72 |  |
| `ntfy` | pass | 39 |  |
| `open-notebook` | pass | 89 |  |
| `open-webui` | pass | 253 |  |
| `outline` | pass | 236 |  |
| `pairdrop` | pass | 33 |  |
| `paperless-ngx` | pass | 144 |  |
| `penpot` | pass | 212 |  |
| `pgadmin` | pass | 153 |  |
| `phpmyadmin` | pass | 64 |  |
| `plausible` | pass | 154 |  |
| `pocket-id` | pass | 45 |  |
| `pocketbase` | pass | 27 |  |
| `portainer` | pass | 37 |  |
| `privatebin` | pass | 37 |  |
| `prometheus` | pass | 52 |  |
| `rabbitmq` | pass | 64 |  |
| `radicale` | pass | 26 |  |
| `readeck` | pass | 38 |  |
| `redlib` | pass | 24 |  |
| `rocketchat` | pass | 219 |  |
| `rsshub` | pass | 54 |  |
| `rustfs` | pass | 27 |  |
| `searxng` | pass | 56 |  |
| `shiori` | pass | 11 |  |
| `silverbullet` | pass | 26 |  |
| `snapdrop` | pull_failed | 2 | Error response from daemon: no matching manifest for linux/amd64/v4 |
| `sonarqube` | pass | 146 |  |
| `strapi` | pass | 163 |  |
| `syncthing` | pass | 77 |  |
| `tautulli` | pass | 81 |  |
| `triliumnext` | pass | 47 |  |
| `typesense` | pass | 31 |  |
| `umami` | pass | 152 |  |
| `valkey` | pass | 29 |  |
| `vaultwarden` | pass | 56 |  |
| `verdaccio` | pass | 61 |  |
| `vikunja` | fail | 145 | harness counted the one-shot volume-owner container (exit 0) as a failure; harness fixed |
| `wakapi` | pass | 64 |  |
| `wallos` | pass | 130 |  |
| `woodpecker` | fail | 44 | container lrsmoke-woodpecker-woodpecker-agent-1 exited (1) |
| `wordpress` | pass | 178 |  |

## Known failures

| Template | Cause | Status |
| --- | --- | --- |
| `woodpecker` | The agent needs a container backend, which means mounting the Docker socket into the agent. The template does not mount it, so the agent exits with "can't detect an available backend engine". The server starts and passes its own check. | Left as is: a CI runner with socket access is host-level exec, so adding it needs an explicit owner decision. |
| `snapdrop` | The pinned image has no manifest that matches this host platform, so the pull fails. | Pin a multi-platform tag. |
| `mattermost`, `cyberchef`, `flame`, `mailhog`, `snapdrop` on arm64 | The pinned images publish only linux/amd64, so they fail on Apple silicon and arm64 nodes. `cyberchef`, `flame` and `mailhog` pass on amd64. | Image limit, not a template bug. |
| `redlib` | Passed on this run. On the previous host its startup OAuth handshake with Reddit returned 401. | Depends on the network the host is on. |

Fixed 2026-12-15: `grafana` ships `curl` but no `wget` (probe now uses `curl`, plus a 60s `start_period`); `pgadmin` ships neither, so it probes with the bundled Python; `kavita`, `pocket-id`, `wallos` and `wordpress` pass on a fresh run (first boot is slow on a small host), `pocket-id` gained a `start_period`. `mattermost` ships no shell, `curl` or `wget`, so it uses the image's own `mmctl system status --local` probe with local mode on and waits for a healthy Postgres; it passes on amd64. These fixes now live in the Go catalog, which is the source the platform deploys.

Fixed in the last pass (template, not harness): `gotify`, `vaultwarden`, `pgadmin`, `jellyfin`, `nextcloud`, `open-webui`, `immich` and `penpot` probed with a binary their image does not ship, so each healthcheck now tries `curl` and falls back to `wget` (the platform still turns it into an HTTP probe); `actual-budget` and `authentik` use the image's own health tool; `changedetection` probes with Python; `memos` tries `wget` first; `umami`, `directus` and `outline` start their database first (healthcheck plus `depends_on`); `directus` gained the missing `DB_PORT`; `outline` sets `PGSSLMODE=disable` for its bundled Postgres; `penpot` frontend points at the real `backend` and `exporter` service names. The harness now resolves `SERVICE_FQDN_*` to a full URL like the platform does (it broke `ghost`).

Fixed in the wave N pass: `valkey` interpolated its password from the host shell (blank), so the command and healthcheck now use the generated token directly; `2fauth` had an `APP_KEY` of the wrong length (500 on every request); `wakapi` lacked `WAKAPI_DB_PORT` and waited on a database that was not ready; `kopia` set a `command` that the image entrypoint swallowed, so it now overrides `entrypoint`, and its healthcheck authenticates; `glance` exited without a config file, so it writes a minimal one on first start; `privatebin`, `rabbitmq` and `navidrome` probed with `curl`, which the image lacks, so they fall back to `wget`; `triliumnext` probes with Node. `shiori`, `vikunja` and `loki` ship no shell, so like `portainer` the harness only checks that they stay running.

`portainer` (distroless, no shell), `keycloak` and `typesense` (no curl or wget) cannot run an in-container check under plain `docker compose`. The platform probes them over HTTP from outside, so their templates keep the HTTP healthcheck, and the harness only verifies that they stay running.

`paperless-ngx` failed once on a first cold start and passed on every rerun; treat it as slow to first boot, not broken.

{/* BEGIN GENERATED ARM64 TABLE */}
## Arm64 support

Generated from the registry scan in `internal/catalog/platforms.json` (`scripts/scan-catalog-platforms`), not from the smoke run. A template is `yes` only when every image it uses lists `linux/arm64` in its manifest. `not checked` means unknown, not unsupported: the scan could not read a manifest or the image tag is set at install time.

Last scan: 2026-12-10T03:16:46Z. **467 yes, 15 amd64 only, 284 not checked** of 766 templates.

| Template | arm64 | Verified platforms |
| --- | --- | --- |
| `2fauth` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `ackee` | yes | linux/amd64, linux/arm64 |
| `activemq` | not checked | - |
| `activepieces` | yes | linux/amd64, linux/arm64 |
| `actual-budget` | yes | linux/amd64, linux/arm64 |
| `actualbudget` | yes | linux/amd64, linux/arm64 |
| `adguard-home` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `adminer` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `affine` | yes | linux/amd64, linux/arm64 |
| `agent-zero` | not checked | - |
| `agentgateway` | not checked | - |
| `airflow` | not checked | - |
| `airsonic-advanced` | yes | linux/amd64, linux/arm64 |
| `alertmanager` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `alist` | not checked | - |
| `ampache` | not checked | - |
| `answer` | yes | linux/amd64, linux/arm64 |
| `anubis` | not checked | - |
| `anycable` | not checked | - |
| `anythingllm` | yes | linux/amd64, linux/arm64 |
| `appflowy` | yes | linux/amd64, linux/arm64 |
| `apprise-api` | yes | linux/amd64, linux/arm64 |
| `appsmith` | yes | linux/amd64, linux/arm64 |
| `appwrite` | yes | linux/amd64, linux/arm64 |
| `arangodb` | not checked | - |
| `archivebox` | yes | linux/amd64, linux/arm64 |
| `argilla` | not checked | - |
| `athens` | not checked | - |
| `atuin` | not checked | - |
| `audiobookshelf` | yes | linux/amd64, linux/arm64 |
| `aurral` | not checked | - |
| `authelia` | yes | linux/amd64, linux/arm, linux/arm64 |
| `authentik` | yes | linux/amd64, linux/arm64 |
| `autobrr` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x, windows/amd64 |
| `automatisch` | not checked | - |
| `babybuddy` | yes | linux/amd64, linux/arm64 |
| `backrest` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `bagetter` | not checked | - |
| `baikal` | not checked | - |
| `baserow` | yes | linux/amd64, linux/arm64 |
| `bazarr` | yes | linux/amd64, linux/arm64 |
| `bentopdf` | yes | linux/amd64, linux/arm64 |
| `beszel` | yes | linux/amd64, linux/arm, linux/arm64 |
| `bichon` | yes | linux/amd64, linux/arm64 |
| `bifrost` | not checked | - |
| `big-agi` | not checked | - |
| `blackbox-exporter` | not checked | - |
| `blinko` | not checked | - |
| `blocky` | not checked | - |
| `bluesky-pds` | not checked | - |
| `bolt-diy` | not checked | - |
| `bookstack` | yes | linux/amd64, linux/arm64 |
| `browserless` | yes | linux/amd64, linux/arm64 |
| `budge` | yes | linux/amd64, linux/arm64 |
| `budget-board` | not checked | - |
| `budibase` | yes | linux/arm64 |
| `bugsink` | yes | linux/amd64, linux/arm64 |
| `bytebase` | yes | linux/amd64, linux/arm64 |
| `bytestash` | yes | linux/amd64, linux/arm, linux/arm64 |
| `caddy` | not checked | - |
| `calcom` | amd64 only | linux/amd64 |
| `calibre` | not checked | - |
| `calibre-web` | yes | linux/amd64, linux/arm64 |
| `calibre-web-automated` | not checked | - |
| `campfire` | yes | linux/amd64, linux/arm64 |
| `cap-captcha` | yes | linux/amd64, linux/arm64 |
| `casdoor` | yes | linux/amd64, linux/arm64 |
| `cassandra` | not checked | - |
| `castopod` | yes | linux/amd64, linux/arm64 |
| `cerbos` | not checked | - |
| `changedetection` | yes | linux/amd64, linux/arm, linux/arm64 |
| `chartdb` | not checked | - |
| `chatwoot` | yes | linux/amd64, linux/arm64 |
| `checkmate` | yes | linux/amd64, linux/arm64 |
| `chhoto-url` | yes | linux/amd64, linux/arm64 |
| `chibisafe` | yes | linux/amd64, linux/arm64 |
| `chisel` | not checked | - |
| `chroma` | yes | linux/amd64, linux/arm64 |
| `chromium` | not checked | - |
| `chronograf` | not checked | - |
| `cinny` | yes | linux/amd64, linux/arm64 |
| `cleanuparr` | yes | linux/amd64, linux/arm64 |
| `clickhouse` | yes | linux/amd64, linux/arm64 |
| `cloudbeaver` | yes | linux/amd64, linux/arm64 |
| `cloudflare-ddns` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `cloudreve` | yes | linux/amd64, linux/arm64 |
| `cobalt` | yes | linux/amd64, linux/arm64 |
| `cockpit-cms` | yes | linux/amd64, linux/arm64 |
| `cockroachdb` | not checked | - |
| `code-server` | yes | linux/amd64, linux/arm64 |
| `coder` | not checked | - |
| `comfyui` | amd64 only | linux/amd64 |
| `commafeed` | not checked | - |
| `consul` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `continuwuity` | not checked | - |
| `convertigo` | not checked | - |
| `convertx` | yes | linux/amd64, linux/arm64 |
| `convertx-app` | yes | linux/amd64, linux/arm64 |
| `copyparty` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `coredns` | not checked | - |
| `couchdb` | yes | linux/amd64, linux/arm64, linux/s390x |
| `crawl4ai` | yes | linux/amd64, linux/arm64 |
| `cronicle` | yes | linux/amd64, linux/arm64 |
| `crowdsec` | not checked | - |
| `cryptgeon` | yes | linux/amd64, linux/arm64 |
| `cyberchef` | amd64 only | linux/amd64 |
| `dagster` | yes | linux/amd64, linux/arm64 |
| `dagu` | not checked | - |
| `dashdot` | not checked | - |
| `dashy` | yes | linux/amd64, linux/arm64 |
| `databasus` | yes | linux/amd64, linux/arm64 |
| `dbgate` | not checked | - |
| `ddns-updater` | not checked | - |
| `degoog` | not checked | - |
| `deluge` | yes | linux/amd64, linux/arm64 |
| `dependency-track` | not checked | - |
| `dex` | not checked | - |
| `dgraph` | yes | linux/amd64, linux/arm64 |
| `dillinger` | not checked | - |
| `directus` | yes | linux/amd64, linux/arm64 |
| `dispatcharr` | not checked | - |
| `diun` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `dnote` | not checked | - |
| `docker-registry` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `docker-registry-auth` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `docker-registry-ui` | not checked | - |
| `docling-serve` | yes | linux/amd64, linux/arm64 |
| `docmost` | yes | linux/amd64, linux/arm64 |
| `documenso` | yes | linux/amd64, linux/arm64 |
| `docuseal` | yes | linux/amd64, linux/arm64 |
| `dokuwiki` | yes | linux/amd64, linux/arm64 |
| `dolibarr` | yes | linux/amd64, linux/arm64 |
| `dolt` | yes | linux/amd64, linux/arm64 |
| `domoticz` | not checked | - |
| `donetick` | yes | linux/amd64, linux/arm64 |
| `dozzle` | yes | linux/amd64, linux/arm64 |
| `dragonfly` | yes | linux/amd64, linux/arm64 |
| `drawio` | yes | linux/amd64, linux/arm64 |
| `drupal` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `dufs` | not checked | - |
| `dumbpad` | not checked | - |
| `duplicati` | yes | linux/amd64, linux/arm64 |
| `easyappointments` | yes | linux/amd64, linux/arm64 |
| `ejabberd` | not checked | - |
| `elasticsearch` | yes | linux/amd64, linux/arm64 |
| `elasticsearch-kibana` | yes | linux/amd64, linux/arm64 |
| `electric` | not checked | - |
| `element-web` | yes | linux/amd64, linux/arm64 |
| `emby` | yes | linux/amd64, linux/arm64 |
| `embystat` | yes | linux/amd64, linux/arm64 |
| `emqx` | not checked | - |
| `endurain` | not checked | - |
| `envoy` | not checked | - |
| `error-pages` | not checked | - |
| `esphome` | not checked | - |
| `espocrm` | yes | linux/amd64, linux/arm64 |
| `etcd` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `etherpad` | yes | linux/amd64, linux/arm64 |
| `evcc` | not checked | - |
| `evershop` | not checked | - |
| `evolution-api` | not checked | - |
| `excalidraw` | yes | linux/amd64, linux/arm, linux/arm64 |
| `ezbookkeeping` | not checked | - |
| `factorio` | yes | linux/amd64, linux/arm64 |
| `falkordb` | not checked | - |
| `fastapi-postgres-starter` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `feishin` | yes | linux/amd64, linux/arm64 |
| `fenrus` | not checked | - |
| `ferretdb` | not checked | - |
| `fider` | yes | linux/amd64, linux/arm64 |
| `filebrowser` | yes | linux/amd64, linux/arm, linux/arm64 |
| `filebrowser-quantum` | yes | linux/amd64, linux/arm64 |
| `filegator` | not checked | - |
| `filerise` | not checked | - |
| `firefly-iii` | yes | linux/amd64, linux/arm64 |
| `firefox-browser` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `flagsmith` | yes | linux/amd64, linux/arm64 |
| `flame` | amd64 only | linux/amd64 |
| `flaresolverr` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `flarum` | yes | linux/amd64, linux/arm64 |
| `flatnotes` | yes | linux/amd64, linux/arm64 |
| `flipt` | yes | linux/amd64, linux/arm64 |
| `flood` | not checked | - |
| `flowise` | yes | linux/amd64, linux/arm64 |
| `flowise-postgres` | yes | linux/amd64, linux/arm64 |
| `fluent-bit` | not checked | - |
| `focalboard` | amd64 only | linux/amd64 |
| `forgejo` | yes | linux/amd64, linux/arm64 |
| `forgejo-postgres` | yes | linux/amd64, linux/arm64 |
| `formbricks` | yes | linux/amd64, linux/arm64 |
| `freescout` | yes | linux/amd64, linux/arm64 |
| `freshrss` | yes | linux/amd64, linux/arm64 |
| `frigate` | not checked | - |
| `gancio` | yes | linux/amd64, linux/arm64 |
| `garage` | not checked | - |
| `garnet` | not checked | - |
| `gatus` | yes | linux/amd64, linux/arm, linux/arm64 |
| `ghost` | yes | linux/amd64, linux/arm64 |
| `ghostfolio` | yes | linux/amd64, linux/arm, linux/arm64 |
| `gitbucket` | not checked | - |
| `gitea` | yes | linux/amd64, linux/arm64 |
| `gitea-mirror` | not checked | - |
| `gitea-postgres` | yes | linux/amd64, linux/arm64 |
| `gitlab` | amd64 only | linux/amd64 |
| `gitlab-ce` | yes | linux/amd64, linux/arm64 |
| `gitness` | yes | linux/amd64, linux/arm64 |
| `glance` | yes | linux/amd64, linux/arm, linux/arm64 |
| `glances` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `glitchtip` | yes | linux/amd64, linux/arm64 |
| `glpi` | yes | linux/amd64, linux/arm64 |
| `go-httpbin` | not checked | - |
| `go2rtc` | not checked | - |
| `goatcounter` | yes | linux/amd64, linux/arm64 |
| `gocd` | not checked | - |
| `gogs` | yes | linux/amd64, linux/arm, linux/arm64 |
| `gokapi` | yes | linux/amd64, linux/arm64 |
| `gonic` | not checked | - |
| `gotenberg` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `gotify` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/riscv64 |
| `gotosocial` | yes | linux/amd64, linux/arm64 |
| `grafana` | yes | linux/amd64, linux/arm, linux/arm64 |
| `grafana-alloy` | not checked | - |
| `grafana-postgres` | yes | linux/amd64, linux/arm, linux/arm64 |
| `gramps-web` | yes | linux/amd64, linux/arm, linux/arm64 |
| `graphite` | yes | linux/amd64, linux/arm64 |
| `grav` | not checked | - |
| `greptimedb` | not checked | - |
| `grimmory` | yes | linux/amd64, linux/arm64 |
| `grist` | yes | linux/amd64, linux/arm64 |
| `grocy` | yes | linux/amd64, linux/arm64 |
| `hammond` | yes | linux/amd64, linux/arm64 |
| `haproxy` | not checked | - |
| `hasura` | yes | linux/amd64, linux/arm64 |
| `hatchet` | not checked | - |
| `headscale` | yes | linux/amd64, linux/arm64 |
| `healthchecks` | yes | linux/amd64, linux/arm, linux/arm64 |
| `hedgedoc` | yes | linux/amd64, linux/arm64 |
| `heimdall` | yes | linux/amd64, linux/arm64 |
| `hermes-agent` | not checked | - |
| `hertzbeat` | not checked | - |
| `heyform` | yes | linux/amd64, linux/arm64 |
| `hivemq-ce` | not checked | - |
| `hollama` | not checked | - |
| `homarr` | yes | linux/amd64, linux/arm, linux/arm64 |
| `home-assistant` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `homebox` | yes | linux/amd64, linux/arm, linux/arm64 |
| `homebridge` | not checked | - |
| `homepage` | yes | linux/amd64, linux/arm, linux/arm64 |
| `homer` | yes | linux/amd64, linux/arm, linux/arm64 |
| `hoppscotch` | yes | linux/amd64, linux/arm64 |
| `hortusfox` | not checked | - |
| `hoverfly` | not checked | - |
| `httpd` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `huginn` | not checked | - |
| `hyperdx` | yes | linux/amd64, linux/arm64 |
| `ihatemoney` | not checked | - |
| `imgcompress` | yes | linux/amd64, linux/arm64 |
| `imgproxy` | yes | linux/amd64, linux/arm64 |
| `immich` | yes | linux/amd64, linux/arm64 |
| `immudb` | not checked | - |
| `inbucket` | not checked | - |
| `infisical` | yes | linux/amd64, linux/arm64 |
| `influxdb` | yes | linux/amd64, linux/arm64 |
| `inngest` | yes | linux/amd64, linux/arm64 |
| `inventree` | not checked | - |
| `invoice-ninja` | yes | linux/amd64, linux/arm64 |
| `invoiceshelf` | not checked | - |
| `isso` | not checked | - |
| `it-tools` | yes | linux/amd64, linux/arm64 |
| `jackett` | yes | linux/amd64, linux/arm64 |
| `jaeger` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `jdownloader` | yes | linux/amd64, linux/arm64 |
| `jellyfin` | yes | linux/amd64, linux/arm64 |
| `jellyseerr` | yes | linux/amd64, linux/arm64 |
| `jellystat` | yes | linux/amd64, linux/arm64 |
| `jenkins` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `joomla` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `joplin` | yes | linux/amd64, linux/arm64 |
| `joplin-server` | yes | linux/amd64, linux/arm64 |
| `jotty` | yes | linux/amd64, linux/arm64 |
| `jupyter-gpu` | amd64 only | linux/amd64 |
| `jupyter-notebook` | yes | linux/amd64, linux/arm64 |
| `jupyter-notebook-python` | yes | linux/amd64, linux/arm64 |
| `jupyterhub` | not checked | - |
| `kafka` | not checked | - |
| `kafka-cluster` | not checked | - |
| `kafka-ui` | yes | linux/amd64, linux/arm64 |
| `kanboard` | yes | linux/amd64, linux/arm, linux/arm64 |
| `kaneo` | not checked | - |
| `kapowarr` | not checked | - |
| `karakeep` | yes | linux/amd64, linux/arm64 |
| `karma` | not checked | - |
| `kavita` | yes | linux/amd64, linux/arm, linux/arm64 |
| `keila` | not checked | - |
| `kellnr` | not checked | - |
| `kener` | not checked | - |
| `kestra` | yes | linux/amd64, linux/arm64 |
| `ketesa` | not checked | - |
| `keycloak` | yes | linux/amd64, linux/arm64 |
| `keycloak-postgres` | yes | linux/amd64, linux/arm64 |
| `kimai` | yes | linux/amd64, linux/arm64 |
| `kitchenowl` | not checked | - |
| `kiwix` | not checked | - |
| `kokoro-fastapi` | yes | linux/amd64, linux/arm64 |
| `komga` | yes | linux/amd64, linux/arm, linux/arm64 |
| `kong` | not checked | - |
| `kopia` | yes | linux/amd64, linux/arm, linux/arm64 |
| `krakend` | not checked | - |
| `kroki` | not checked | - |
| `kubo` | yes | linux/amd64, linux/arm64 |
| `kutt` | yes | linux/amd64, linux/arm64 |
| `label-studio` | yes | linux/amd64, linux/arm64 |
| `lago` | not checked | - |
| `lakekeeper` | yes | linux/amd64, linux/arm64 |
| `langflow` | yes | linux/amd64, linux/arm64 |
| `langfuse` | yes | linux/amd64, linux/arm64 |
| `languagetool` | yes | linux/amd64, linux/arm64 |
| `lavinmq` | not checked | - |
| `lazylibrarian` | yes | linux/amd64, linux/arm64 |
| `leantime` | yes | linux/amd64, linux/arm64 |
| `librechat` | yes | linux/amd64, linux/arm64 |
| `libredb-studio` | yes | linux/amd64, linux/arm64 |
| `libredesk` | not checked | - |
| `libreoffice` | yes | linux/amd64, linux/arm64 |
| `librespeed` | yes | linux/amd64, linux/arm, linux/arm64 |
| `libretranslate` | yes | linux/amd64, linux/arm64 |
| `libsql` | not checked | - |
| `lidarr` | yes | linux/amd64, linux/arm64 |
| `lightrag` | not checked | - |
| `limesurvey` | yes | linux/amd64, linux/arm64 |
| `linkace` | yes | linux/amd64, linux/arm, linux/arm64 |
| `linkding` | yes | linux/amd64, linux/arm, linux/arm64 |
| `linkding-plus` | yes | linux/amd64, linux/arm, linux/arm64 |
| `linkstack` | not checked | - |
| `linkwarden` | yes | linux/amd64, linux/arm64 |
| `listmonk` | yes | linux/amd64, linux/arm, linux/arm64 |
| `litellm` | yes | linux/amd64, linux/arm64 |
| `livebook` | not checked | - |
| `livekit` | not checked | - |
| `liwan` | not checked | - |
| `llama-cpp` | yes | linux/amd64, linux/arm64, linux/s390x |
| `lldap` | yes | linux/amd64, linux/arm, linux/arm64 |
| `lms` | not checked | - |
| `lobe-chat` | yes | linux/amd64, linux/arm64 |
| `localai` | yes | linux/amd64, linux/arm64 |
| `logto` | yes | linux/amd64, linux/arm64 |
| `loki` | yes | linux/amd64, linux/arm, linux/arm64 |
| `lowcoder` | yes | linux/amd64, linux/arm64 |
| `lubelogger` | yes | linux/amd64, linux/arm64 |
| `lychee` | yes | linux/amd64, linux/arm64 |
| `lyrion` | not checked | - |
| `mafl` | not checked | - |
| `mage-ai` | yes | linux/amd64, linux/arm64 |
| `mail-mox` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `mailcatcher` | not checked | - |
| `maildev` | not checked | - |
| `mailhog` | amd64 only | linux/amd64 |
| `mailpit` | yes | linux/386, linux/amd64, linux/arm64 |
| `maintainerr` | yes | linux/amd64, linux/arm64 |
| `manticore` | yes | linux/amd64, linux/arm64 |
| `manyfold` | not checked | - |
| `mariadb` | not checked | - |
| `mariadb-adminer` | not checked | - |
| `marimo` | yes | linux/amd64, linux/arm64 |
| `martin` | not checked | - |
| `matomo` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `matrix-synapse` | yes | linux/amd64, linux/arm64 |
| `matrix-synapse-postgres` | yes | linux/amd64, linux/arm64 |
| `matterbridge` | not checked | - |
| `mattermost` | amd64 only | linux/amd64 |
| `mazanoke` | not checked | - |
| `mcp-inspector` | not checked | - |
| `mealie` | yes | linux/amd64, linux/arm64 |
| `medama` | not checked | - |
| `media-bundle` | not checked | - |
| `mediamtx` | yes | linux/amd64, linux/arm64 |
| `mediawiki` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `medusa` | yes | linux/amd64, linux/arm64 |
| `meilisearch` | yes | linux/amd64, linux/arm64 |
| `memcached` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `memgraph` | yes | linux/amd64, linux/arm64 |
| `memos` | yes | linux/amd64, linux/arm, linux/arm64 |
| `mercure` | not checked | - |
| `meshcentral` | yes | linux/amd64, linux/arm, linux/arm64 |
| `metabase` | amd64 only | linux/amd64 |
| `metabase-postgres` | not checked | - |
| `metamcp` | yes | linux/amd64, linux/arm64 |
| `metube` | yes | linux/amd64, linux/arm64 |
| `microbin` | yes | linux/amd64, linux/arm64 |
| `milvus` | yes | linux/amd64, linux/arm64 |
| `mimir` | not checked | - |
| `mindsdb` | not checked | - |
| `minecraft` | yes | linux/amd64, linux/arm64 |
| `minecraft-bedrock` | yes | linux/amd64, linux/arm64 |
| `mini-qr` | not checked | - |
| `miniflux` | yes | linux/amd64, linux/arm, linux/arm64 |
| `minio` | yes | linux/amd64, linux/arm64 |
| `miniserve` | not checked | - |
| `mkdocs-material` | not checked | - |
| `mlflow` | yes | linux/amd64, linux/arm64 |
| `mongo-express` | yes | linux/amd64, linux/arm64 |
| `mongodb` | not checked | - |
| `monica` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `moodle` | yes | linux/amd64, linux/arm64 |
| `mosquitto` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `movary` | not checked | - |
| `mstream` | not checked | - |
| `multi-scrobbler` | yes | linux/amd64, linux/arm64 |
| `mumble` | yes | linux/amd64, linux/arm64 |
| `my-links` | not checked | - |
| `myip` | not checked | - |
| `mylar3` | yes | linux/amd64, linux/arm64 |
| `mysql` | not checked | - |
| `mysql-phpmyadmin` | not checked | - |
| `n8n` | yes | linux/amd64, linux/arm64 |
| `n8n-ai-starter` | yes | linux/amd64, linux/arm64 |
| `n8n-mcp` | not checked | - |
| `n8n-postgres` | yes | linux/amd64, linux/arm64 |
| `n8n-queue` | not checked | - |
| `nakama` | not checked | - |
| `nats` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `nats-nui` | not checked | - |
| `navidrome` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `neo4j` | yes | linux/amd64, linux/arm64 |
| `netbootxyz` | not checked | - |
| `netbox` | yes | linux/amd64, linux/arm64 |
| `netdata` | yes | linux/amd64, linux/arm, linux/arm64 |
| `netronome` | not checked | - |
| `new-api` | yes | linux/amd64, linux/arm64 |
| `nextcloud` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/mips64le, linux/ppc64le, linux/s390x |
| `nextcloud-postgres` | not checked | - |
| `nextjs-postgres-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `nexus` | yes | linux/amd64, linux/arm64 |
| `nginx` | not checked | - |
| `nginx-multi-backend-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `nginx-proxy-manager` | yes | linux/amd64, linux/arm, linux/arm64 |
| `nginx-ui` | not checked | - |
| `ngircd` | yes | linux/amd64, linux/arm64 |
| `nocobase` | yes | linux/amd64, linux/arm64 |
| `nocodb` | yes | linux/amd64, linux/arm, linux/arm64 |
| `node-exporter` | not checked | - |
| `node-postgres-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `node-red` | yes | linux/amd64, linux/arm, linux/arm64 |
| `nodebb` | yes | linux/amd64, linux/arm64 |
| `notifiarr` | not checked | - |
| `novu` | not checked | - |
| `nsq` | not checked | - |
| `ntfy` | yes | linux/amd64, linux/arm, linux/arm64 |
| `nzbget` | not checked | - |
| `nzbhydra2` | yes | linux/amd64, linux/arm64 |
| `oauth2-proxy` | not checked | - |
| `obsidian-livesync` | yes | linux/amd64, linux/arm64 |
| `ocis` | not checked | - |
| `octoprint` | not checked | - |
| `odoo` | yes | linux/amd64, linux/arm64, linux/ppc64le |
| `ollama` | yes | linux/amd64, linux/arm64 |
| `ollama-deepseek` | yes | linux/amd64, linux/arm64 |
| `ollama-llama3` | yes | linux/amd64, linux/arm64 |
| `ollama-mistral` | yes | linux/amd64, linux/arm64 |
| `ollama-open-webui` | yes | linux/amd64, linux/arm64 |
| `ollama-phi` | yes | linux/amd64, linux/arm64 |
| `ollama-qwen` | yes | linux/amd64, linux/arm64 |
| `ombi` | yes | linux/amd64, linux/arm64 |
| `omni-tools` | not checked | - |
| `once-campfire` | yes | linux/amd64, linux/arm64 |
| `onedev` | yes | linux/amd64, linux/arm64 |
| `onetimesecret` | yes | linux/amd64, linux/arm64 |
| `ontime` | not checked | - |
| `open-notebook` | yes | linux/amd64, linux/arm64 |
| `open-webui` | yes | linux/amd64, linux/arm64 |
| `openbao` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `openclaw` | yes | linux/amd64, linux/arm64 |
| `openfga` | not checked | - |
| `opengist` | yes | linux/amd64, linux/arm64 |
| `opengym` | yes | linux/amd64, linux/arm64 |
| `openhab` | not checked | - |
| `openhands` | not checked | - |
| `openlist` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/loong64, linux/ppc64le, linux/riscv64 |
| `openobserve` | yes | linux/amd64, linux/arm64 |
| `openproject` | yes | linux/amd64, linux/arm64 |
| `openresty` | not checked | - |
| `opensearch` | not checked | - |
| `openspeedtest` | not checked | - |
| `openvscode-server` | yes | linux/amd64, linux/arm64 |
| `orangehrm` | amd64 only | linux/amd64 |
| `organizr` | yes | linux/amd64, linux/arm, linux/arm64 |
| `orientdb` | not checked | - |
| `osticket` | not checked | - |
| `otel-collector` | not checked | - |
| `otel-lgtm` | not checked | - |
| `otterwiki` | not checked | - |
| `outline` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `overseerr` | yes | linux/amd64, linux/arm, linux/arm64 |
| `owncast` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `owncloud` | yes | linux/amd64, linux/arm64 |
| `owntracks-recorder` | not checked | - |
| `pairdrop` | yes | linux/amd64, linux/arm64 |
| `palmr` | not checked | - |
| `palworld` | yes | linux/amd64, linux/arm64 |
| `paperless-ai` | not checked | - |
| `paperless-ngx` | yes | linux/amd64, linux/arm64 |
| `papra` | not checked | - |
| `paradedb` | yes | linux/amd64, linux/arm64 |
| `parca` | not checked | - |
| `parseable` | yes | linux/amd64, linux/arm64 |
| `passbolt` | yes | linux/amd64, linux/arm64 |
| `password-pusher` | not checked | - |
| `paymenter` | yes | linux/amd64, linux/arm64 |
| `penpot` | yes | linux/amd64, linux/arm64 |
| `perplexica` | yes | linux/amd64, linux/arm64 |
| `pgadmin` | yes | linux/amd64, linux/arm64 |
| `pgbackweb` | yes | linux/amd64, linux/arm64 |
| `pgvector` | yes | linux/amd64, linux/arm64 |
| `pgweb` | yes | linux/amd64, linux/arm, linux/arm64 |
| `photoprism` | yes | linux/amd64, linux/arm64 |
| `photoview` | yes | linux/amd64, linux/arm64 |
| `phpipam` | not checked | - |
| `phpmyadmin` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `pi-hole` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `picoshare` | not checked | - |
| `picsur` | not checked | - |
| `pigallery2` | not checked | - |
| `pinchflat` | amd64 only | linux/amd64 |
| `pingvin-share` | yes | linux/amd64, linux/arm64 |
| `pinry` | yes | linux/amd64, linux/arm64 |
| `piwigo` | yes | linux/amd64, linux/arm64 |
| `plane` | yes | linux/amd64, linux/arm64 |
| `planka` | yes | linux/amd64, linux/arm64 |
| `plantuml-server` | not checked | - |
| `plausible` | yes | linux/amd64, linux/arm64 |
| `plex` | yes | linux/amd64, linux/arm64 |
| `plik` | yes | linux/amd64, linux/arm64 |
| `plunk` | yes | linux/amd64, linux/arm64 |
| `pocket-id` | yes | linux/amd64, linux/arm64 |
| `pocketbase` | yes | linux/amd64, linux/arm, linux/arm64 |
| `podfetch` | not checked | - |
| `podinfo` | not checked | - |
| `portabase` | not checked | - |
| `portainer` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, windows/amd64 |
| `portkey-gateway` | yes | linux/amd64, linux/arm64 |
| `postgres` | not checked | - |
| `postgrest` | yes | linux/amd64, linux/arm64 |
| `postiz` | yes | linux/amd64, linux/arm64 |
| `poznote` | yes | linux/amd64, linux/arm64 |
| `prefect` | yes | linux/amd64, linux/arm64 |
| `privatebin` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `profilarr` | yes | linux/amd64, linux/arm64 |
| `projectsend` | yes | linux/amd64, linux/arm64 |
| `prometheus` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `promptfoo` | not checked | - |
| `prowlarr` | yes | linux/amd64, linux/arm64 |
| `proxyscotch` | yes | linux/amd64, linux/arm64 |
| `pulse` | not checked | - |
| `pulse-analytics` | not checked | - |
| `pushgateway` | not checked | - |
| `pyroscope` | not checked | - |
| `qbittorrent` | yes | linux/amd64, linux/arm64 |
| `qdrant` | yes | linux/amd64, linux/arm64 |
| `questdb` | not checked | - |
| `qui` | not checked | - |
| `quickwit` | yes | linux/amd64, linux/arm64 |
| `rabbitmq` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `radarr` | yes | linux/amd64, linux/arm64 |
| `radicale` | yes | linux/amd64, linux/arm, linux/arm64 |
| `rallly` | yes | linux/amd64, linux/arm64 |
| `raneto` | not checked | - |
| `rclone` | not checked | - |
| `reactive-resume` | yes | linux/amd64, linux/arm64 |
| `readeck` | yes | linux/amd64, linux/arm64 |
| `redis` | not checked | - |
| `redis-cache-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `redis-commander` | not checked | - |
| `redis-insight` | yes | linux/amd64, linux/arm64 |
| `redis-stack` | yes | linux/amd64, linux/arm64 |
| `redisinsight` | yes | linux/amd64, linux/arm64 |
| `redlib` | yes | linux/amd64, linux/arm, linux/arm64 |
| `redmine` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `redoc` | not checked | - |
| `registry` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `remark42` | not checked | - |
| `reposilite` | not checked | - |
| `reproxy` | not checked | - |
| `rethinkdb` | not checked | - |
| `rocketchat` | yes | linux/amd64, linux/arm64 |
| `romm` | yes | linux/amd64, linux/arm64 |
| `roundcube` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `rqlite` | yes | linux/amd64, linux/arm64 |
| `rss-bridge` | yes | linux/amd64, linux/arm, linux/arm64 |
| `rsshub` | yes | linux/amd64, linux/arm64 |
| `rustdesk-server` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `rustfs` | yes | linux/amd64, linux/arm64 |
| `rybbit` | not checked | - |
| `ryot` | yes | linux/amd64, linux/arm64 |
| `sabnzbd` | yes | linux/amd64, linux/arm64 |
| `screego` | yes | linux/amd64, linux/arm64 |
| `scrutiny` | not checked | - |
| `scylladb` | not checked | - |
| `seafile` | yes | linux/amd64, linux/arm64 |
| `searxng` | yes | linux/amd64, linux/arm, linux/arm64 |
| `seaweedfs` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `seerr` | yes | linux/amd64, linux/arm64 |
| `semaphore` | yes | linux/amd64, linux/arm64 |
| `sftpgo` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `shaarli` | yes | linux/amd64, linux/arm, linux/arm64 |
| `shelfmark` | not checked | - |
| `shiori` | yes | linux/amd64, linux/arm, linux/arm64 |
| `shlink` | yes | linux/amd64, linux/arm64 |
| `shlink-web-client` | not checked | - |
| `sickchill` | not checked | - |
| `sickgear` | yes | linux/amd64, linux/arm64 |
| `sillytavern` | not checked | - |
| `silverbullet` | yes | linux/amd64, linux/arm, linux/arm64 |
| `sitewatcher` | yes | linux/amd64, linux/arm64 |
| `siyuan` | yes | linux/amd64, linux/arm, linux/arm64 |
| `slash` | yes | linux/amd64, linux/arm64 |
| `slskd` | not checked | - |
| `smart-home-bundle` | not checked | - |
| `smokeping` | yes | linux/amd64, linux/arm64 |
| `smtp4dev` | not checked | - |
| `snapdrop` | not checked | - |
| `snappymail` | not checked | - |
| `snipe-it` | yes | linux/amd64, linux/arm64 |
| `soketi` | yes | linux/amd64, linux/arm, linux/arm64 |
| `solr` | not checked | - |
| `sonarqube` | yes | linux/amd64, linux/arm64 |
| `sonarr` | yes | linux/amd64, linux/arm64 |
| `sonic` | not checked | - |
| `spark-local` | yes | linux/amd64, linux/arm64 |
| `spark-notebook` | yes | linux/amd64, linux/arm64 |
| `sparkyfitness` | yes | linux/amd64, linux/arm64 |
| `speaches` | yes | linux/amd64, linux/arm64 |
| `speedtest-tracker` | yes | linux/amd64, linux/arm64 |
| `spliit` | yes | linux/amd64, linux/arm64 |
| `spoolman` | yes | linux/amd64, linux/arm, linux/arm64 |
| `sqlpad` | not checked | - |
| `sshwifty` | yes | linux/amd64, linux/arm64 |
| `stable-diffusion-webui` | amd64 only | linux/amd64 |
| `stalwart` | yes | linux/amd64, linux/arm, linux/arm64 |
| `stash` | not checked | - |
| `static-site-api-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `static-web-server` | not checked | - |
| `statping-ng` | not checked | - |
| `statusnook` | yes | linux/amd64, linux/arm64 |
| `step-ca` | not checked | - |
| `stirling-pdf` | yes | linux/amd64, linux/arm64 |
| `strapi` | yes | linux/amd64, linux/arm64 |
| `stump` | not checked | - |
| `subtrackr` | not checked | - |
| `super-productivity` | yes | linux/amd64, linux/arm64 |
| `superset` | yes | linux/amd64, linux/arm64 |
| `supertokens` | yes | linux/amd64, linux/arm64 |
| `sure` | yes | linux/amd64, linux/arm64 |
| `surrealdb` | not checked | - |
| `suwayomi` | not checked | - |
| `svix` | not checked | - |
| `swagger-editor` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/s390x |
| `swagger-ui` | not checked | - |
| `swetrix` | not checked | - |
| `syncthing` | yes | linux/amd64, linux/arm64 |
| `syncthing-discovery` | not checked | - |
| `syncthing-relay` | not checked | - |
| `tandoor-recipes` | yes | linux/amd64, linux/arm64 |
| `tasmoadmin` | not checked | - |
| `tautulli` | yes | linux/amd64, linux/arm64 |
| `tdarr` | yes | linux/amd64, linux/arm64 |
| `teable` | yes | linux/amd64, linux/arm64 |
| `technitium-dns` | yes | linux/amd64, linux/arm, linux/arm64 |
| `telegraf` | not checked | - |
| `tempo` | not checked | - |
| `temporal` | yes | linux/amd64, linux/arm64 |
| `termix` | yes | linux/amd64, linux/arm64 |
| `terraria` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `text-embeddings-inference` | amd64 only | linux/amd64 |
| `text-generation-inference` | amd64 only | linux/amd64 |
| `thelounge` | not checked | - |
| `thingsboard` | not checked | - |
| `tianji` | yes | linux/amd64, linux/arm64 |
| `tidb` | not checked | - |
| `tika` | not checked | - |
| `timescaledb` | not checked | - |
| `timetagger` | yes | linux/amd64, linux/arm64 |
| `tinyauth` | yes | linux/amd64, linux/arm64 |
| `tolgee` | yes | linux/amd64, linux/arm64 |
| `traccar` | yes | linux/amd64, linux/arm64 |
| `traefik` | not checked | - |
| `traggo` | not checked | - |
| `trailbase` | yes | linux/amd64, linux/arm64 |
| `transfer-sh` | not checked | - |
| `transmission` | yes | linux/amd64, linux/arm64 |
| `trilium` | yes | linux/amd64, linux/arm, linux/arm64 |
| `triliumnext` | yes | linux/amd64, linux/arm, linux/arm64 |
| `ttyd` | not checked | - |
| `tubesync` | not checked | - |
| `tududi` | yes | linux/amd64, linux/arm64 |
| `turborepo-remote-cache` | not checked | - |
| `tusd` | not checked | - |
| `tuwunel` | yes | linux/amd64, linux/arm64 |
| `tvheadend` | yes | linux/amd64, linux/arm64 |
| `twenty` | yes | linux/amd64, linux/arm64 |
| `typebot` | not checked | - |
| `typesense` | yes | linux/amd64, linux/arm64 |
| `ubooquity` | not checked | - |
| `umami` | yes | linux/amd64, linux/arm64 |
| `unleash` | not checked | - |
| `unleash-postgres` | yes | linux/amd64, linux/arm64 |
| `unmanic` | yes | linux/amd64, linux/arm64 |
| `unpoller` | not checked | - |
| `unstructured` | yes | linux/amd64, linux/arm64 |
| `upsnap` | not checked | - |
| `uptime-kuma` | not checked | - |
| `valkey` | yes | linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `vane` | not checked | - |
| `vault` | yes | linux/386, linux/amd64, linux/arm64 |
| `vaultwarden` | yes | linux/amd64, linux/arm, linux/arm64 |
| `vector` | not checked | - |
| `verdaccio` | yes | linux/amd64, linux/arm64 |
| `vernemq` | not checked | - |
| `versitygw` | not checked | - |
| `vert` | yes | linux/amd64, linux/arm64 |
| `victorialogs` | not checked | - |
| `victoriametrics` | yes | linux/386, linux/amd64, linux/arm, linux/arm64, linux/ppc64le |
| `vikunja` | yes | linux/amd64, linux/arm, linux/arm64 |
| `vllm` | yes | linux/amd64, linux/arm64 |
| `voidauth` | not checked | - |
| `vvveb` | yes | linux/386, linux/amd64, linux/arm, linux/arm64 |
| `wakapi` | yes | linux/amd64, linux/arm, linux/arm64 |
| `wallabag` | yes | linux/amd64, linux/arm, linux/arm64 |
| `wallabag-postgres` | not checked | - |
| `wallos` | yes | linux/amd64, linux/arm, linux/arm64 |
| `wbo` | yes | linux/amd64, linux/arm64 |
| `weaviate` | yes | linux/amd64, linux/arm64 |
| `web-check` | yes | linux/amd64, linux/arm64 |
| `webdav` | not checked | - |
| `webhook-tester` | yes | linux/amd64, linux/arm64 |
| `weblate` | yes | linux/amd64, linux/arm64 |
| `webtop` | not checked | - |
| `wekan` | yes | linux/amd64, linux/arm64 |
| `wg-easy` | yes | linux/amd64, linux/arm64 |
| `whoami` | not checked | - |
| `whodb` | not checked | - |
| `whoogle` | yes | linux/amd64, linux/arm, linux/arm64 |
| `wikijs` | yes | linux/amd64, linux/arm64 |
| `windmill` | yes | linux/amd64, linux/arm64 |
| `wiremock` | not checked | - |
| `wishlist` | not checked | - |
| `wizarr` | yes | linux/amd64, linux/arm64 |
| `woodpecker` | yes | freebsd/amd64, linux/amd64, linux/arm, linux/arm64, linux/ppc64le, linux/riscv64 |
| `wordpress` | yes | linux/amd64, linux/arm64 |
| `worker-redis-queue-starter` | yes | linux/amd64, linux/arm, linux/arm64, linux/s390x |
| `writefreely` | not checked | - |
| `wyoming-openwakeword` | not checked | - |
| `wyoming-piper` | not checked | - |
| `xwiki` | not checked | - |
| `yamtrack` | yes | linux/amd64, linux/arm64 |
| `yarr` | not checked | - |
| `yopass` | yes | linux/amd64, linux/arm64 |
| `yourls` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `zabbix` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/riscv64, linux/s390x |
| `zigbee2mqtt` | not checked | - |
| `zipkin` | not checked | - |
| `zipline` | yes | linux/amd64, linux/arm64 |
| `zitadel` | yes | linux/amd64, linux/arm64 |
| `znc` | yes | linux/amd64, linux/arm64 |
| `zookeeper` | yes | linux/amd64, linux/arm64, linux/ppc64le, linux/s390x |
| `zot` | not checked | - |
| `zwave-js-ui` | not checked | - |
{/* END GENERATED ARM64 TABLE */}

## Upgrade paths, top 20

Applies to all of them: the platform keeps the previous image pinned, so a bad upgrade rolls back, but a database migration run by the new version does not roll back with the image. Take the backup first, then move the tag.

- **ghost**: back up the `ghost_db_data` MySQL volume and `ghost_data` (themes, images). Move the `ghost:5` tag within 5.x freely; Ghost runs its own migrations on boot. Stay on MySQL 8.x, Ghost does not support other databases.
- **wordpress**: back up `wordpress_db_data` and `wordpress_data` (plugins, uploads, wp-config). Bump the `6.6-apache` tag one minor at a time, update plugins afterwards, and run the database upgrade prompt at `/wp-admin/upgrade.php` if shown.
- **nextcloud**: back up `nextcloud_data`. Nextcloud only upgrades one major version at a time (29 to 30, never 29 to 31), and `occ upgrade` runs on boot. Check that your apps support the next major before moving the tag.
- **grafana**: back up `grafana_data` (dashboards, users, SQLite database). Minor bumps are safe; read the breaking changes list before a major, and expect the database to migrate forward on first boot.
- **n8n**: back up `n8n_data`, which holds the encryption key as well as the database. Losing that key makes stored credentials unreadable. Read the release notes between versions for removed nodes before moving the tag.
- **plausible**: back up both `plausible_db_data` (Postgres) and `plausible_clickhouse_data` (events). Move the `community-edition` tag one release at a time and keep the ClickHouse version unless the release notes ask for a bump.
- **metabase**: back up `metabase_data` (the embedded H2 application database). Metabase migrates it forward only, and older versions cannot open it again, so copy the volume before a tag change. Move to Postgres for production use.
- **vaultwarden**: back up `vaultwarden_data` (database, attachments, RSA keys) and keep that copy offline. Tag bumps are safe and frequent, since the web vault must match the server.
- **gitea**: back up `gitea_db_data` and `gitea_data` (repositories, config). Gitea migrates its database on boot and does not support downgrades. Move one minor version at a time and read the breaking changes list. The template now pins 28.4.0 and closes open sign-up (the first administrator is created on the install page); existing installs created from the older template keep their old image, so their owners should back up and move the tag to 28.4.0 or later, and set `GITEA__service__DISABLE_REGISTRATION` to `true` if they do not want public sign-up.
- **minio**: back up the `minio_data` bucket volume. Pin to a specific release tag, never `latest`, and note the image moved to the AIStor distribution, so check its license terms before the next bump.
- **portainer**: back up `portainer_data`. Move the tag within the same major; Portainer updates its BoltDB schema on boot, which is one way, so keep the copy.
- **nocodb**: back up `nocodb_data` (SQLite metadata and attachments). Tags follow a year and month scheme, and metadata migrates forward on boot, so step through releases instead of jumping many at once.
- **directus**: back up `directus_db_data` (Postgres) and `directus_uploads`. Run the schema migration step that Directus performs on boot, keep to the 11.x line, and snapshot the schema before a minor bump.
- **strapi**: back up `strapi_db_data` and `strapi_uploads`. This image is a third-party production build, so confirm the Strapi major it ships matches your content types before moving the tag.
- **adminer**: stateless, nothing to back up. Bump the `5` tag any time.
- **pgadmin**: back up `pgadmin_data` (saved servers, users). Move the `8.x` tag within the major; pgAdmin migrates its SQLite config on boot.
- **umami**: back up `umami_db_data` (Postgres). Umami applies Prisma migrations on boot, forward only. Keep the `postgresql-` variant of the tag and bump one release at a time.
- **penpot**: back up `penpot_db_data` and `penpot_assets`. The frontend, backend and exporter tags must move together to the same version, and Penpot migrates files lazily after the database migration.
- **jellyfin**: back up `jellyfin_config` (library database, users). Media in `jellyfin_media` is not touched. Move one minor at a time; the database migrates forward on boot and older servers cannot read it.
