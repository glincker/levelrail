---
title: "Env contract"
description: Declare the env keys an app needs once, and have a deploy warn or stop before any container changes when one is missing, empty or malformed.
"og:url": "https://docs.levelrail.com/env-contract"
---

An env contract lists the keys an app must have, and optionally the shape of each value. Before a deploy builds or starts anything, Levelrail checks the app's env against the contract. It reports key names and reasons only, never values.

## What a rule says

- **required**: the key must be set and not empty. An optional key is only checked when it is set.
- **format**: `nonempty`, `url`, `port` (1 to 65535), `int`, `bool` or `enum:a,b,c`.
- **secret**: the key must be stored as a secret. A plain value for it is reported.

## What is reported

| Kind | Meaning |
| --- | --- |
| `missing` | A required key is not set. |
| `empty` | A required key has an empty value. |
| `malformed` | The value does not match its format. |
| `not_secret_but_sensitive` | The rule says secret, but the key is plain env. |

## Where the contract is checked

The contract is checked before an operator starts a deploy. In `block` mode the request answers 409 `env_contract_blocked`; in `warn` mode it goes on, records an app event and sets an `Env-Contract-Warning` header (merged across apps when one request deploys several), which the CLI prints.

Gated entry points:

- Image deploys, the registry push webhook, advisory redeploys and manual builds (`POST /apps/{name}/builds`, including the cached-source and imported-repo builds that call it).
- Multi-service deploys (`deploy-spec`, where a secret sent inline with the request counts as set), compose deploys (pasted, template installs onto an existing app, and git-sourced compose) and compose redeploys, for the member apps that already exist.
- Bulk redeploy: each app is skipped (block) or deployed with an event (warn), since one response covers many apps.
- Scheduled image deploys, checked when they run, and held image deploys, checked when the freeze releases them. Both fail the run in block mode and record an event in warn mode.
- Git push builds (webhook, built-in git push, scheduled and held git deploys): checked before the source is fetched. A webhook has no one waiting, so in `block` mode the build does not run, the deploy attempt is recorded as failed with `env_contract_blocked` and the key names, an app event is recorded, and the forge deployment status reports the failure. In `warn` mode the build goes on and the build pipeline records the event. Queued and replayed builds are checked again when they run.
- Promote, canary promote and split-test promote.
- Deploy approvals, checked when the deploy or promote is requested and again when it is approved. A blocked approval stays pending.

Not gated, on purpose: rollbacks (an env change a restore would make is still checked by the env write rules), restarts, automatic rollbacks, reconciler redeploys, image auto-update, the health-driven canary promote. Env writes are guarded when they remove or empty a required key. The mode is one global setting, not per app. Run `apps env contract check` or `env check` at any time to see the current result.

## Warn or block

The setting `env.contract.mode` decides what a deploy does. The default is `warn`.

- `off`: the contract is not checked before deploy.
- `warn`: the violation is recorded as an app event and the deploy goes on.
- `block`: the deploy fails before any container changes, and the message lists the key names and reasons.

Change it in Settings, or with the CLI settings commands. It applies at once.

If the contract cannot be read during a deploy, `block` mode stops the deploy with a message to try again, and `warn` mode lets it go on. A secret rule counts as met only when a value is stored for that key.

Editing the contract needs the `write:sensitive` ability. A caller without `read:sensitive` can still run a check, but it only gets `missing` and `empty` results. Other kinds are left out, and key names are returned only for keys the caller listed in the request.

## Use it

```bash
levelrail-cli apps env contract set web --rule DATABASE_URL=url --rule PORT=port --rule '?LOG_LEVEL=enum:debug,info' --secret DATABASE_URL
levelrail-cli apps env contract show web
levelrail-cli apps env contract check web -o json
```

`check` exits with a non-zero code when a rule is broken, so a CI job can gate on it. The API is `GET` and `PUT /api/v1/apps/{name}/env/contract` and `POST /api/v1/apps/{name}/env/contract/check`. The MCP tool `get_app_env` also returns `contract_violations` with names and kinds.

A contract belongs to one app. If you delete an app and create another with the same name, the new app starts with no contract.

## Check from CI

`env check` compares the keys your repo files declare with the app's env, plus the app's own contract. It sends key names only.

```bash
levelrail-cli env check web --file .env.example --compose docker-compose.yml --format github
```

- `--file` reads `KEY=value` lines, `--schema` reads the `properties` of a JSON schema (`required` narrows which must exist), `--compose` reads keys written as `${VAR:?message}`.
- Exit 0 means clean, 1 means a key is missing or broken, 2 means a file could not be read.
- `--format github` prints one error annotation per problem, naming the file that declared the key.

The repository ships a composite action, `actions/env-check`, that installs the CLI and runs this check.

## Check a file offline

`env lint` checks dotenv style files on your machine and sends nothing anywhere. It reports key names, duplicate keys, values the server would refuse, and values that look like credentials, by key and line and never by value.

```bash
levelrail-cli env lint .env.example --format github
```

Exit 0 means clean, 1 means a finding was reported, 2 means a file could not be read. The formats are `text`, `json` and `github`.

## Seeded from templates and compose files

When a template or compose file is installed, every environment key whose value uses `${VAR:?message}` is added to the member service's contract as required. Rules you already set are never changed. The mode stays `warn` unless you change it.

## Failure code

A deploy stopped by the contract fails with the code `env_contract_blocked`, which the dashboard and CLI use instead of reading the message text.
