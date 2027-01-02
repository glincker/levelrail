---
name: levelrail
description: Entry point for working with a self-hosted Levelrail instance through levelrail-cli or the levelrail-mcp server. Use for first-time setup, logging in, connecting an agent over MCP, or finding the right command. For deploying, diagnosing and rolling back, or env vars and secrets, use the focused levelrail-deploy, levelrail-diagnose and levelrail-config skills.
---

# Levelrail

Levelrail is a self-hosted deployment platform. You drive it with the CLI (`levelrail-cli`) or the MCP server (`levelrail-mcp`). Both read the API token from `APP_API_TOKEN` and the instance URL from `APP_API_URL`. Never write a token into a file, a commit, or a chat message.

## Sign in: reuse first

1. Run `levelrail-cli whoami --json`. Exit 0 and `"verified": true` means a saved login works: use it and carry on. Do not log in again and do not ask the human to.
2. Only when it reports no usable credential, tell the human the exact `next_command` it printed (a person runs it once at a terminal; it can need a password and a new-device approval). Never run `login`, `auth approve` or `auth code` yourself to get past it, and never approve your own sign-in.
3. Which login is used: `--profile`, then `APP_PROFILE`, then `.levelrail/profile` (profile name and URL, never a secret, found by walking up from the current directory), then `default`. `levelrail-cli profile list --verify` shows all of them.
4. A warning that a login expires soon means the human should renew it before it fails.

## Set up

1. Install the CLI: `sh install-cli.sh` (download and verify it first, see [Installing](../../docs/installing.md)) (macOS and Linux, installs to `~/.local/bin`). Or with Node: `npx levelrail-cli <command>` / `npm install --global levelrail-cli` (client only, never the server).
2. Point it at the instance and log in: `export APP_API_URL=https://console.example.com`, then `levelrail-cli auth login --device`. The user approves the code in the dashboard. In CI, use an API token instead. A second `auth login` on a machine with a working login does nothing (it reuses it); `--force` signs in again.
3. In a project, run `levelrail-cli init`. It writes `app.yaml`, an `AGENTS.md` with this project's deploy instructions, an `.mcp.json` entry for `levelrail-mcp`, and with `--profile` a `.levelrail/profile` pointer. Add `--dry-run` to preview.
4. To see what a project is before deploying, run `levelrail-cli apps detect --json`. It reads the directory offline.

For MCP, pick the smallest mode that does the job: `agent-core` (default), `read-only`, `standard`, or `full`.

## Task to command

Replace `<...>` with real names. Add `--json` to parse output, `-h` for every flag.

### Deploy

| Task | Command |
| --- | --- |
| Inspect a project offline | `levelrail-cli apps detect --json` |
| Create an app from a repo or image | `levelrail-cli apps create --repo <url>` or `levelrail-cli apps create --name <app> --image <image>` |
| Deploy, then block on the result | `levelrail-cli apps deploy <app>`, `levelrail-cli apps deploys wait <app>` |
| Explain a failed deploy | `levelrail-cli apps diagnose <app>` |
| Roll back | `levelrail-cli apps rollback <app>` |
| Promote to another environment | `levelrail-cli apps promote <app> --to <environment-id> --preview` |
| Auto-promote after a healthy soak | `levelrail-cli apps auto-promote <app> on` |
| Automatic repair, probe history | `levelrail-cli apps self-heal <app> status`, `levelrail-cli apps deploys probes <app> <deploy-id>` |
| Edit files in a running container | `levelrail-cli apps container-files put <app> <path> --from <file>` (also `mkdir`, `rm`) |
| Import a compose file, databases become managed | `levelrail-cli import compose --file <file> --project <project> --dry-run` |
| Move a project to another team | `levelrail-cli apps organizations set-project <project-id> <team-id> --dry-run` |

### Domains and TLS

| Task | Command |
| --- | --- |
| Add a domain and get the DNS records | `levelrail-cli domains add <app> <domain>` |
| Fix a domain that does not work | `levelrail-cli domains doctor <app> <domain>` |
| Issue a certificate | `levelrail-cli domains cert <domain> --wait` |
| Upload your own certificate | `levelrail-cli domains tls-cert set <app> <domain> --cert-file <file> --key-file <file>` |
| Inspect the served chain | `levelrail-cli domains tls-check <domain>` |

### Databases

| Task | Command |
| --- | --- |
| Create a managed database | `levelrail-cli databases create --name <db> --engine <engine>` |
| Connect it to an app | `levelrail-cli databases link <db> <app>` |

### Pipelines

| Task | Command |
| --- | --- |
| Check a file, then save it to an app | `levelrail-cli pipelines validate <file>`, `levelrail-cli pipelines save <app> <file>` |
| Run and follow | `levelrail-cli pipelines run <app> <name> --follow` |
| Project or instance pipeline (no app) | `levelrail-cli pipelines scoped save <file> --project <id>` (or `--instance`) |
| Its runs, logs, cancel, retry, approve | `levelrail-cli pipelines scoped runs --project <id>` (also `logs`, `cancel`, `retry`, `approve`) |

Triggers (another pipeline, an alert, cron), notify steps and project variables are set in the pipeline YAML, see https://docs.levelrail.com/pipelines. The dashboard designer edits the same YAML.

### Secrets

| Task | Command |
| --- | --- |
| Import a `.env` file, preview first | `levelrail-cli apps env import <app> --file <file> --dry-run` |
| Set secrets without shell history | `levelrail-cli apps secrets set <app> --env-file <file>` |
| Read secrets live from a cloud secret manager | `levelrail-cli secrets provider add <name> --type aws_parameter_store` (also `aws_secrets_manager`, `azure_key_vault`, `gcp_secret_manager`, `scaleway_secret_manager`, `phase`), then set a value to `awsps://`, `awssm://`, `azkv://`, `gcpsm://`, `scwsm://` or `phase://` |

### Nodes

| Task | Command |
| --- | --- |
| Add a server | `levelrail-cli nodes add --name <node> --preflight` |
| Check or empty one | `levelrail-cli nodes doctor <node>`, `levelrail-cli nodes drain <node> --wait` |
| Block repeated SSH login failures | `levelrail-cli nodes ssh-guard <node> on` |

### Observability

| Task | Command |
| --- | --- |
| Search or follow logs | `levelrail-cli apps logs <app> --follow`, `levelrail-cli logs search <app> --q <text>` |
| Export logs or metrics (OpenSearch and others) | `levelrail-cli observability presets`, `levelrail-cli observability add <preset> --name <name> --field <key=value>` |
| Send notifications | `levelrail-cli channels create --name <name> --kind <kind>`, `levelrail-cli channels test <id>` |

### Backups

| Task | Command |
| --- | --- |
| Back up now or on a schedule | `levelrail-cli backups trigger <db> --target <id>`, `levelrail-cli backups schedule set <db> --target <id> --cron <expr>` |
| Verify, then restore (destructive) | `levelrail-cli backups verify <db> --backup <id>`, `levelrail-cli backups restore <db> --backup <id> --confirm <db>` |

## Which skill

- Ship or redeploy an app: `levelrail-deploy`.
- A deploy failed, an app is unhealthy, or production is down: `levelrail-diagnose`.
- Env vars and secrets: `levelrail-config`.

## Run unattended

- Set `LEVELRAIL_NON_INTERACTIVE=1` so nothing prompts, pages or prints color. A command that needs input exits non-zero and names the flag to set. Do not run `login` to get past it (see Sign in).
- `levelrail-cli commands --json` lists every command with its summary and usage. Use it to discover commands instead of guessing.
- With `--json`, a failure prints an error object on stdout. Read `code`, `why` and `next` (commands to run) before retrying.
- Exit codes: 0 success, 1 usage or failed check, 2 invalid request, 3 server unreachable, 4 server error, 5 deploy failed, 6 timeout. The `exit-codes` help topic lists the rest.

## Find a command

Every command and its help text is in [the generated command index](references/commands/INDEX.md). It is produced by `levelrail-cli docs`, so it matches the installed CLI.

## Rules

- Use `--dry-run` or `plan_change` before anything destructive.
- Stay inside the app you were asked about. Do not delete apps, databases, or backups unless asked.
- If a command is denied, the token lacks that ability. Report it instead of working around it.

## More

Full documentation for models: https://docs.levelrail.com/llms.txt (index) and https://docs.levelrail.com/llms-full.txt (full text). Agent setup details: https://docs.levelrail.com/agents.
