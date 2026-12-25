---
title: "Docker Compose and Dokku migration details"
sidebarTitle: "Compose and Dokku"
description: "Compose file mapping, the Dokku env dump route, a Dokku to Levelrail command map and datastore coverage."
"og:url": "https://docs.levelrail.com/migration-reference-docker"
---

Details for the [Docker Compose](/migrate-from-docker-compose), [Portainer](/migrate-from-portainer) and [Dokku](/migrate-from-dokku) guides.

## Docker Compose

| Route | Use it when | Command |
| --- | --- | --- |
| Import the file | You want separate apps and managed databases, with backups and per-app settings | `levelrail-cli import apps --from compose --snapshot docker-compose.yml --plan` |
| Deploy as a compose app | You want the stack to stay one unit, as it runs today | `levelrail-cli apps deploy-compose NAME --file docker-compose.yml`, see [compose apps](/compose-apps) |
| Snapshot the running containers | The file is out of date or the images were built locally | `docker inspect $(docker ps -aq) > inspect.json`, then `--from docker --snapshot inspect.json` |

What the file import reads:

| Item | Result |
| --- | --- |
| Services with an `image` | One app each: image, first container port, one replica |
| Database images | Listed as databases. `import apps` does not create them: use `databases create`, then copy |
| Environment | Variables from the service. Secret-looking names are stored as secrets |
| Volumes | Named volumes and bind mounts, listed on the app |
| Domains | Where the file's metadata names one |

## Dokku routes

| Route | What it reads | Result |
| --- | --- | --- |
| Live SSH (`--from docker-ssh`) | The running containers through the Docker socket | Apps from containers: image, env, ports, volumes and mounts, limits, health check. Host built images and named volumes can be streamed through the same tunnel. Database containers are recognized by image. When containers carry Dokku's app-name and process-type labels, they are grouped into one app named after the Dokku app, with one app per process type (the web process takes the Dokku app name, others are named app-process, and scaled containers become replicas). Domains and per-app config are not readable over the socket, so the report flags them for you to copy |
| Env dump (`--from dokku`) | `dokku config:export APP`, one app per run | One app with the variables. `DOKKU_*` and `GIT_REV` are dropped. Secret-looking names are masked in the plan and stored as secrets |
| Docker snapshot (`--from docker`) | `docker inspect` output you save yourself | Same mapping as the SSH route, from a file |

## Dokku env dump

Use this when you have no SSH login to give, or only want the variables. It brings in the environment and nothing else: set the image or repository, port and domains on the app yourself.

**Dump the env on the Dokku host**

```bash
dokku config:export blog > dokku-env.txt
```

The file holds secrets. Delete it once the import is staged.

**Plan and stage the app**

```bash
levelrail-cli import apps --from dokku --app-name blog --snapshot dokku-env.txt --plan
levelrail-cli import apps --from dokku --app-name blog --snapshot dokku-env.txt --apply
```

Dashboard: Migrate, then Dokku. The content stays in memory for the session and secret-looking values stay masked.

**Set the image or repository, port and domains**

Connect the repository (or a registry image) and set the port and domains on the app, then deploy. Or let Levelrail infer it: `levelrail-cli up` from a checkout of the repo. See [Getting started](/getting-started).

## Dokku command map

The commands you used every day, and where they went. Levelrail commands are written without the `levelrail-cli` prefix. There is no `dokku` alias in the CLI on purpose: Levelrail calls an API with permissions and approvals, and a Dokku-shaped alias would hide that.

| Dokku | Levelrail | Notes |
| --- | --- | --- |
| `apps:create`, `apps:destroy` | `apps create`, `apps delete` | `up` creates the app for you on first run |
| `apps:clone` | `apps clone NAME NEW` | |
| `apps:rename` | Not available yet | Clone the app, then delete the old one |
| `apps:report`, `ps:report` | `apps get`, `apps status` | |
| `config:set` | `env set APP KEY=VALUE --apply` | Different on purpose: without `--apply` the change stays pending, so you can batch several. Use `apps secrets set` for secret values |
| `config:unset` | `env unset APP KEY` | |
| `config:get`, `config:show`, `config:export` | `apps env get`, `apps env export` | Secret values stay masked unless you ask with `--reveal` |
| `config:import` | `apps env import APP --file .env` | |
| `domains:add`, `domains:remove`, `domains:report` | `apps domains add`, `apps domains remove`, `apps domains list` | `--replace` swaps the whole list. DNS records can be created for you |
| `certs:add` | `domains tls-cert set APP DOMAIN --cert-file F --key-file F` | |
| `letsencrypt:enable`, auto-renew | Nothing to run | Certificates are issued on first use and renewed. `domains tls-cert renew` forces it |
| `ps:restart`, `ps:stop`, `ps:start` | `apps restart`, `apps stop`, `apps start` | One command acts on the whole app |
| `ps:rebuild` | `apps builds trigger APP --repo URL --ref REF` | Or push again |
| `ps:scale web=2 worker=1` | `apps scale APP web=2 worker=1` or `apps scale APP --replicas N` | The `service=count` pairs set one count per service of a multi-service app, can not be combined with `--replicas`, and a failed update sets the earlier services back. |
| `run APP cmd` | `apps run APP -- cmd` or `jobs run APP --command "cmd" --wait` | Runs once in a fresh container with the app's env and waits. `--service` picks a service. |
| A one-time container of any image | `jobs run --image IMAGE --project P -- cmd` | No app needed. See [Run an image without an app](/jobs#run-an-image-without-an-app) |
| `enter APP`, `ps:exec` | `apps exec APP -- cmd`, `apps console APP` | |
| `logs APP -t` | `apps logs APP --follow` | `--tail N` and `--since 1h` also work. |
| `storage:mount` | `apps volumes attach APP --name N --path P` | Named volumes. A host path needs root approval and a spec file |
| `docker-options:add` | `apps runtime set APP --ulimit nofile=65536 --tmpfs /tmp:size=64m --init --dns IP` | Runtime options: tmpfs, ulimits, init, stop timeout, extra hosts, DNS, sysctls and pids limit. A change recreates the container. See [Runtime options](/runtime-options). Not available: `cap_add`, `privileged`, devices, `security_opt`, host namespaces and host bind mounts, which are refused with the key named |
| `nginx:set client-max-body-size`, `proxy-read-timeout` | `domains limits set APP DOMAIN --max-body 100MiB --read-timeout 120 --write-timeout 120` | Per domain, bounded by instance ceilings. See [Domain traffic controls](/domain-traffic-controls) |
| `network:*` | `apps connect APP DATABASE` and private networks | Different on purpose: services reach each other by name on a private network |
| `maintenance:on`, `maintenance:off` | `domains maintenance set`, `domains maintenance clear` | Per domain, and the container keeps running |
| `apps:lock` | `apps freeze set` | A freeze window with a reason, instead of a permanent lock |
| `git:from-image` | `deploy APP --image IMAGE` | |
| `git push dokku` | `git remote add APP --apply`, then a normal push | `--apply` sets the remote in your local repository. Beta, see [Deploy with git push](/git-push-deploy) |
| `postgres:create` | `databases create --name N --engine postgres --version V` | Same for the other engines in the catalog |
| `postgres:link`, `postgres:unlink` | `apps connect APP DATABASE`, `apps disconnect APP ENV_VAR` | Injects the connection value as an env var |
| `postgres:info`, `postgres:logs` | `databases get`, `databases logs` | |
| `postgres:backup`, `postgres:backup-schedule` | `backups trigger DB`, `backups schedule set DB --target ID --cron EXPR` | |
| `postgres:export`, `postgres:import` | `backups download`, `backups restore`, `databases import-hosted` | Different on purpose: backups go through a backup target. There is no stdin and stdout dump yet |
| `postgres:clone` | `databases branch create SRC NEW --from-backup ID` | `databases clone SRC NEW` also works |
| `postgres:expose`, `postgres:unexpose` | `databases public-access set`, `databases public-access clear` | |
| `postgres:connect` | `databases query NAME --sql "..."` | No interactive shell yet |
| `plugin:install` | [Plugins](/plugins) (experimental) | Templates, the API and MCP are the other extension points |
| `events`, `report` | The audit log and the app timeline | |

## Datastore coverage

Each Dokku datastore plugin maps to a managed database engine, a catalog template you run as an app, or nothing. A managed engine gets generated credentials, backups, restore and the database copy step. A catalog template is an ordinary app with its own volume: move its data with the volume copy in [Migrate over SSH](/migration-reference-hosts#images-and-volumes) and back it up as app storage.

| Datastore | Offered as | Name |
| --- | --- | --- |
| Postgres, MySQL, MariaDB, MongoDB, Redis | Managed engine | `postgres`, `mysql`, `mariadb`, `mongodb`, `redis` |
| Memcached, ClickHouse, Meilisearch, Typesense | Managed engine | `memcached`, `clickhouse`, `meilisearch`, `typesense` |
| CouchDB, Elasticsearch, OpenSearch, Solr | Catalog template | `couchdb`, `elasticsearch`, `opensearch`, `solr` |
| RabbitMQ, NATS | Catalog template | `rabbitmq`, `nats` |
| InfluxDB, Neo4j | Catalog template | `influxdb`, `neo4j` |
| RethinkDB, OrientDB, Graphite, Pushpin | Not offered | none |

The database copy step handles managed engines only. Catalog templates have no dump and restore step, so stop the source service before copying its volume. `GET /api/v1/database-engines` is the live source for engines.
