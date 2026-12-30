---
title: "Environment variables and secrets"
icon: "/assets/icons/key.svg"
sidebarTitle: "Set variables and secrets"
description: "How Levelrail masks, reveals and protects app environment variables and secrets, including audit logging and Vault references."
"og:image": "https://docs.levelrail.com/public/og/environment-and-secrets.png"
"twitter:image": "https://docs.levelrail.com/public/og/environment-and-secrets.png"
"og:url": "https://docs.levelrail.com/environment-and-secrets"
---

An app's Environment tab is one editor for every variable the app reads at start: plain values, encrypted secrets, and Vault references. Values that look like credentials are masked everywhere they are read, and reading one back needs a fresh confirmation that is written to the audit log.

## What counts as sensitive

The control plane classifies every plain variable when it is read, not when it is saved, so older values are covered too.

| Rule | Examples |
| --- | --- |
| The name contains a credential word | `API_KEY`, `API_SECRET`, `GITHUB_TOKEN`, `DB_PASSWORD`, `SMTP_PASSWD`, `PRIVATE_KEY_PATH`, `GOOGLE_APPLICATION_CREDENTIALS`, `SENTRY_DSN`, `DATABASE_URL`, `BASIC_AUTH`, `JWT_SIGNING_KEY`, `QUARTER_ENCRYPTION_KEY_V1` |
| The value looks like key material | a PEM block, a JWT, a URL with a password in it (`redis://user:pass@host`), a long hex or mixed case base64 string, a known token prefix such as `sk_live_`, `ghp_` or `glpat-` |
| Browser public prefixes stay visible | `NEXT_PUBLIC_*`, `VITE_*`, `REACT_APP_*`, `PUBLIC_*`, `NUXT_PUBLIC_*`, `EXPO_PUBLIC_*`, `GATSBY_*`: these are compiled into the browser bundle, so they are public anyway |
| Ordinary settings stay visible | `PORT`, `NODE_ENV`, `NEXT_PUBLIC_API_URL`, UUIDs, commit SHAs in `*_SHA` or `*_COMMIT` variables |

You can override the automatic choice per variable from the row menu: **Mark as sensitive**, **Show value to readers**, or **Use automatic detection**. Marking a value sensitive takes effect at once. Making a sensitive value visible again is treated like a reveal, so it asks you to confirm it's you.

Secrets (saved with **Type: Secret**) are always sensitive. Their values are envelope encrypted at rest (see [Security overview](/security)).

## What is masked

A sensitive value is never returned by a read. In its place the API returns `••••••••` plus metadata:

```json
{
  "env": { "PORT": "3000", "QUARTER_ENCRYPTION_KEY_V1": "••••••••" },
  "env_meta": {
    "QUARTER_ENCRYPTION_KEY_V1": {
      "sensitive": true,
      "set": true,
      "preview": "ubah...fmc=",
      "value_redacted": true,
      "reason": "name"
    }
  }
}
```

The preview shows at most four characters from each end, and nothing for values shorter than sixteen characters.

Masked surfaces: `GET /api/v1/apps/{name}`, the app list, the responses of create, update and clone, organization, project and environment variables, preview and branch overrides, environment and deploy comparisons, the compose preview, the masked export, the audit log and app events (keys only, never values), every MCP tool, and CLI output. The deploy pipeline, the reconciler and the app importer still read the real values on the server.

### Sending a masked value back

A client that reads an app, changes one field and writes the whole app back sends `••••••••` for the values it never saw. The server keeps the stored value for every existing key that comes back masked. A masked value for a key that has nothing stored is rejected with `400`, so a pasted file can never write the placeholder as a real value. The same rule applies to organization, project and environment variables.

## Revealing a value

Reveal is a separate, audited action:

| Request | Who may call it |
| --- | --- |
| `POST /api/v1/auth/step-up` | a signed-in dashboard session only |
| `POST /api/v1/apps/{name}/env/reveal` with `{"key": "API_SECRET"}` | `read:sensitive`, plus a step-up |
| `POST /api/v1/apps/{name}/secrets/{key}/reveal` | `read:sensitive`, plus a step-up |
| `POST /api/v1/apps/{name}/env/export` with `{"format": "dotenv"}` or `"json"` | `read:sensitive`, plus an export step-up. The password and URL of a linked database are included only when you also have `root` on that database; otherwise they stay masked and the file names the database. They always need a step-up, whatever the reveal setting, and count toward the per minute database reveal limit (`APP_DB_REVEAL_PER_MINUTE`). The access keys of a bound bucket need `write:sensitive` on every app that uses the bucket and, for a bucket on a storage destination, membership of the default team |
| `GET /api/v1/apps/{name}/env/export?values=masked` or `values=none` | `read`, no step-up, values masked or dropped |

Step-up proves it is still you at the keyboard:

- **Password**: your current password. When the account has an authenticator app enabled, the authenticator code (or a recovery code) is required as well.
- **Passkey**: a passkey assertion for the signed-in account (`POST /api/v1/auth/step-up/passkey/begin`, then `.../finish`).

A successful step-up issues a grant that is bound to the browser session and to one action on one app (`reveal`, `export` or `manage` for `web`, for example). It lasts five minutes by default (`APP_SECRET_STEP_UP_TTL`, at most 15 minutes) and is useless from any other session, for any other app, or for any other action. Failed attempts are rate limited per account and per client address and lock out with growing back-off. Every reveal and export writes an audit row with the actor, app, key and method, never the value.

In the dashboard a revealed value shows for 30 seconds (`APP_SECRET_REVEAL_HIDE_AFTER`), hides when the tab is hidden, and is gone when you leave the page. Copy is only offered after a reveal. All export responses carry `Cache-Control: no-store`.

### API tokens

API tokens cannot use step-up grants. A token can reveal only when all of these hold:

1. it carries the `secrets:reveal` ability (only grantable from a signed-in session that holds `read:sensitive`; `root` does not imply it),
2. it also holds `read:sensitive`,
3. the server runs with `APP_SECRET_REVEAL_TOKENS=on` (off by default),
4. the request includes the token owner's password, plus the authenticator code when the owner has one, as `step_up`.

The CLI asks for the password and code at the prompt and never reads them from flags or the environment:

```sh
levelrail-cli apps env get web API_SECRET              # prints ••••••••
levelrail-cli apps env get web API_SECRET --reveal     # prompts, then prints the value
levelrail-cli apps env export web --reveal --out .env  # prompts, writes every value
levelrail-cli apps env export web                      # sensitive keys written empty
```

## Reveal policy

`APP_SECRET_REVEAL` sets the platform policy:

| Value | Behaviour |
| --- | --- |
| `step_up` (default) | reveal and full export need a step-up |
| `disabled` | values are write-only forever; the dashboard explains why |
| `allow` | no step-up for holders of `read:sensitive`; for single admin labs only |

An unknown value turns reveal off and the doctor reports it. Moving the live setting to a weaker mode, also by resetting it, needs a signed-in person who confirms with a password, code or passkey; an API token cannot do it. `allow` raises a warning in `levelrail-cli doctor` (`secret_reveal_policy`) and a high severity row in the [Security center](/security-center) (`secret_reveal_allow`).

An app owner can also make one app's secrets write-only from **Protection** on the Environment tab (`PUT /api/v1/apps/{name}/env/settings` with `{"secrets_write_only": true}`). That blocks every reveal and full export for the app. Turning it back off needs a step-up.

## The editor

<img src="/assets/screenshots/app-env-overrides-light.png" alt="Levelrail Environment tab with preview and branch overrides and the keep out of previews control" className="block dark:hidden" />
<img src="/assets/screenshots/app-env-overrides.png" alt="Levelrail Environment tab with preview and branch overrides and the keep out of previews control" className="hidden dark:block" />

- **Table**: Key, Value, Type (Plain, Secret, Vault) and Scope (own value, or inherited from the organization, project or environment, with an **Override** action).
- **Add variable** suggests Secret when the name looks sensitive. Pasting one `KEY=value` line into the name field fills both fields, and pasting several lines imports them all.
- **Convert to secret** moves an existing plain value into encrypted storage on the server. The value never passes through the browser. The running app keeps the old variable until you restart or redeploy.
- **Add note** in a variable's menu says what it is and where to get it (up to 280 characters). The note shows under the name and in `apps env list`, and a cloned app keeps it. Set it from the CLI with `levelrail-cli apps env note <name> <KEY> "<text>"`, an empty text removes it. Everyone who can read the app can read its notes, so a note that contains the variable's masked plain value is refused.
- **Edit as .env** switches the same rows to text. Masked lines keep what is stored, deleting a line removes the variable, and Vault rows stay in the table.
- **Import .env file** merges a file into the table; a masked or empty value for a masked key keeps the stored value.
- **Review changes** lists added, changed and removed keys before anything is saved, with sensitive values hidden. It also names changed keys that are baked into the build and need a rebuild, not only a restart.
- After a save, a **Redeploy needed** banner offers a restart.

## Local .env files

```bash
levelrail-cli env pull your-app            # writes ./.env (owner-only permissions)
levelrail-cli env push your-app --dry-run  # preview what ./.env would change
levelrail-cli env push your-app
```

`env pull` asks for your password (and authenticator code) once so secret values are written too. Add `--masked` to skip that and write secrets as empty keys. Database and storage links inject their connection env at container start, so they are not part of the file. `env push` merges plain variables only: keys already stored as secrets are skipped. Both accept `--file` and the usual `--api-url` and `--token` flags.

To change a few values without keeping a local file, edit them in place:

```bash
levelrail-cli apps env edit your-app
```

It opens the plain variables in `$VISUAL` or `$EDITOR`, lists the names you added, changed or removed, and asks before saving (`--yes` skips the question, `--apply` restarts the app). Sensitive values show as `••••••••` and are not written back unless you replace them. Secrets and linked variables appear as comments and cannot be changed here. The temporary file is readable only by you and is removed when the editor closes.

## Run a command with the app's variables

```bash
levelrail-cli env run your-app -- npm run dev
```

`env run` starts a local command with the app's variables in its environment. Nothing is written to disk, no value appears on the command line, and the command is run directly, not through a shell. The exit code of your command is returned as is (a command killed by a signal returns 128 plus the signal number). `--json` is not supported because the command owns standard output.

By default only plain variables are passed. Secret and masked variables are withheld. To pass them too, turn the setting on once with `levelrail-cli env run --enable-secrets` (undo with `--disable-secrets`), then add `--include-secrets`; it asks for your password like `env pull`. On a protected context `env run` always asks for the typed context name.

The command gets a small part of your environment (PATH, HOME, USER, LANG, LC_*, TERM, TMPDIR, SHELL and the Windows system variables), never the CLI's own LEVELRAIL_* and APP_* variables, so it cannot read your CLI token. Variable names must be letters, digits and underscores; invalid names, values with NUL bytes and loader variables (PATH, LD_*, DYLD_*) from the server are skipped. `--verbose` prints variable names and counts, never values. `--keep-env` passes your whole shell environment instead, so every other credential in your shell becomes readable by the command; use it only for commands you trust.

### Use the app's databases too

```bash
levelrail-cli env run your-app --with-databases -- npm run dev
levelrail-cli env run your-app --branch main-dev -- npm run dev   # a database branch instead of the original
```

On the server the app's variables name hosts such as `db-main` that your computer cannot reach. `--with-databases` opens a port on `127.0.0.1` for each managed database the app uses, points URLs, `host:port` values and host and port variables at those ports, runs your command and closes the ports when it ends. It needs the same access as `databases tunnel`, and each tunnel is written to the audit log.

- Without `--include-secrets` the linked host, port, user and database name are set, and the password and URL are withheld and named.
- `--branch NAME` uses that database branch, with its own login. Repeat it when the app uses several databases. With `--include-secrets` it asks for your password again to read the branch's password.
- If the app or a database is in a protected or production environment, the command names it and asks before it opens anything or reads secret values. It also asks when an environment is not visible to you. A database that only a secret value names is found after the secrets are read, and is asked about then. In a script, pass `--yes`.
- A database that serves TLS uses its own certificate. Clients that only require encryption work; a client that checks the certificate must trust it first, because the address is now `127.0.0.1`. Certificate checks are never turned off for you.
- Tunnels reach databases on the control plane server. External databases keep their own address.
- PostgreSQL read copies are not opened: read variables point at the main database.

## Credential scan on save

Before new or changed plain values are saved, the editor's **Review changes** step (and `env push`) checks them for credentials such as cloud keys, tokens and URLs with embedded passwords. A match shows a warning naming the variable only, never the value, with a **Store as secrets** button that converts those rows to Secrets. The scan needs secret scanning enabled on the control plane and is skipped silently when it is not.

## Variable health and history

The Environment tab shows a Variable health card. It flags empty values, plain values hidden by a secret or database binding of the same name, names that differ only by case, required secrets with no value, and bindings to databases that no longer exist. Problems that can be fixed safely have a Fix button; the rest say what to do. From the CLI: `apps env check <name>` (add `--fix` to apply the safe fixes).

Every edit also records which variables were added, changed or removed, by whom and when, shown under Recent changes and by `apps env history <name>`. Values are never recorded, only names, so the history is safe to share. It keeps the newest 1000 changes per app.

Earlier versions of the plain variables are listed under the history, each with a Restore button that first shows which names will change.

<img src="/assets/screenshots/app-env-versions-light.png" alt="Levelrail Variable health card with earlier variable versions and their Restore buttons" className="block dark:hidden" />
<img src="/assets/screenshots/app-env-versions.png" alt="Levelrail Variable health card with earlier variable versions and their Restore buttons" className="hidden dark:block" />

## Output masking

The control plane also hides stored secret values in what it writes out. Each known value is replaced with `[redacted]` in app and container logs (when stored and when read back), deploy and build output, audit log rows, alert history and notification delivery errors, and the control plane's own logs.

A value is registered for masking when:

- a secret is saved (`apps secrets set`) or read from the store,
- the control plane boots and decrypts every stored secret it can open, so lines written after startup are covered,
- a Vault value is read at deploy time,
- a pipeline job secret, a GitHub App installation token or a DDNS provider token is used.

Rules that follow from that:

- Values shorter than 8 characters are never masked, so ordinary text such as `true` or `1234` is not shredded.
- The same value is also masked in base64 (standard, unpadded and URL-safe), URL-escaped and JSON-escaped forms, and with LF line endings where the source had CRLF.
- Each line of a multi-line value (a PEM key or a JSON credential) of at least 8 characters is masked on its own too. PEM `BEGIN` and `END` lines are not.
- `APP_SECRETMASK_MAX_VALUES_PER_OWNER` (default `2000`) caps the values tracked for one app or other secret owner. Past it, that owner's oldest value stops being masked, the control plane logs `secretmask: owner quota reached, its oldest value is no longer masked`, and other owners are not affected.
- `APP_SECRETMASK_MAX_VALUES` (default `20000`) caps the values that have no owner, such as short lived provider tokens. Past it, new ones are not masked and the control plane logs one warning, `secretmask: registry full, new unowned secrets are not masked`.
- The registry is in memory in the control plane process and is rebuilt at each boot from the stored secrets.

## Secrets seen in logs

Masking hides a secret in stored logs, but the app still printed it: the container's own log file and anything outside Levelrail that reads it may hold the value. Levelrail counts each masked hit on the app log path and raises one inbox alert per app and secret per window. The finding keeps the app, the secret name as that app knows it, times and a line count, never the value, a hash or a log excerpt. Key shapes (cloud, git host, payment and private keys that are not stored secrets) are reported by shape name; they are detected only and are not masked.

Review findings in the app banner, under the app's environment page, or with `apps secrets leaks <name>`. For one of the app's own secrets, **Replace** on the finding (or `--replace <id>`) stores a new value, restarts the app and closes the finding ([details](secret-rotation.md#replace-a-secret-that-leaked-into-the-logs)). Dismiss one with `--dismiss <id>`; it stays quiet for one window and returns if the app prints it again later.

| Setting | Default | Meaning |
| --- | --- | --- |
| `security.log_leak_alerts` | on | Off stops all detection on the log path |
| `security.log_leak_shapes` | on | Also look for well known key shapes |
| `security.log_leak_window` | 24h | One alert per app and secret per window, at least 1 minute |
| `security.log_leak_flush_interval` | 15s | How often counted findings are written, by one worker |
| `security.log_leak_max_per_app` | 100 | Most findings one app holds between writes |
| `security.log_leak_scan_bytes` | 16384 | Bytes of each line searched for shapes |
| `security.log_leak_max_pending` | 1000 | Distinct findings counted between writes |

Limits: only runtime logs of apps are checked, not build, deploy or database logs. A value reported by an external secret reference is named only after the app's container has been created since the last control plane restart.

## Managing secrets from the CLI

```bash
levelrail-cli apps secrets list my-app                           # keys and locked state, never values
levelrail-cli apps secrets set my-app --env-file ./secrets.env   # one secret per KEY=value line
levelrail-cli apps secrets lock my-app DATABASE_PASSWORD --locked=true
levelrail-cli apps secrets build-time my-app NPM_TOKEN --enabled=true
levelrail-cli apps secrets delete my-app OLD_TOKEN --force
levelrail-cli apps secrets set my-app APP_KEY --generate laravel --apply
```

`--generate laravel|hex|base64` creates a random value, stores it and never prints it. It does not replace an existing key unless you add `--force`.

A value typed on the command line can end up in shell history, so prefer `--env-file` for real credentials. `build-time` is off by default, and an enabled secret can be read by anyone who can change the Dockerfile.

### One key, one place

A key lives either as a plain variable or as a secret, never both. If you run `apps secrets set` for a key that already exists as a plain variable, the plain copy is removed in the same call and the API answers `replaced_plain_env: true`. The secret is saved first, so a failure never loses the old value; retry the request. Creating or updating an app with a key in both `env` and `secret_env` is refused with a message naming the key.

`apps env set` refuses a key that is already a secret and points at `apps secrets set`. `apps env unset` refuses a secret-only key and points at `apps secrets delete`. If a key is both (data from before this rule), `apps env unset my-app KEY` removes only the plain copy and keeps the secret. `levelrail-cli doctor` lists every such key under "Plain and secret variables", with the exact command.

Rotation has its own commands. Both need `--yes`:

```bash
levelrail-cli apps secrets rotation replace my-app API_TOKEN --value-file ./new-token --yes   # keeps the old value for the grace window; add --apply to restart now
levelrail-cli apps secrets rotation rotate my-app SESSION_KEY --yes                          # generates a value and restarts the app
```

See [Secret rotation policies](/secret-rotation) for schedules and status. Scan a directory or an app's plain values with `levelrail-cli secrets scan --path ./repo` and `levelrail-cli secrets scan my-app --policy-show`, described in [Secret scanning](/secret-scanning). Per-app data keys and the master key are covered by `levelrail-cli secrets key-status`, `secrets rotate-dek <app>` and `secrets key-policy --max-age-days 90 --remind-every-days 7`, in [Master key rotation](/master-key-rotation).

## Secrets delivered as files

By default a secret reaches the app as an environment variable, which `docker inspect` on the host shows. You can ask for a single secret variable to arrive as a file instead. Apps and keys you do not change behave as before.

```bash
levelrail-cli apps secrets delivery my-app DATABASE_PASSWORD             # as a file
levelrail-cli apps secrets delivery my-app DATABASE_PASSWORD --file=false # back to env
levelrail-cli apps secrets delivery my-app                               # list, names only
```

The API is `PUT /api/v1/apps/{name}/secrets/{key}/delivery` with `{"file": true}` (needs `write:sensitive`), and `GET /api/v1/apps/{name}/secret-files`. The change applies from the next deploy or restart.

Only a secret or Vault variable of the app can be delivered this way, not a shared project or environment variable.

With it on:

- `DATABASE_PASSWORD` is not in the container's environment. The value is in `/run/secrets/DATABASE_PASSWORD`, read only, mode `0400`, owned by the user the app's image runs as.
- `DATABASE_PASSWORD_FILE` holds that path, unless you set the variable yourself. The app has to read the file.
- Jobs, scheduled tasks, init containers, sidecars and the release command get the same. Commands that expect `$DATABASE_PASSWORD` in the environment must read the file.
- The setting stays through redeploys, rollbacks, renames of the variable and clones of the app or environment. Project export, platform import and `app.yaml` do not carry it, so set it again after an import.

### Host setup

The files must live in memory. Mount a `tmpfs` once on the host, at `/var/lib/levelrail-secrets` or at the path in `APP_SECRET_FILES_DIR`:

```bash
sudo mkdir -p /var/lib/levelrail-secrets
echo 'tmpfs /var/lib/levelrail-secrets tmpfs rw,nosuid,nodev,noexec,mode=0700,size=16m 0 0' | sudo tee -a /etc/fstab
sudo mount /var/lib/levelrail-secrets
```

Keep the control plane running as root, so that it can give each file to the app's user. After a host reboot the files are gone and the app containers are created again. A `tmpfs` can be written to swap, so turn swap off or encrypt it if that matters to you.

A deploy fails, and never falls back to an environment variable, when the directory is not a `tmpfs` or cannot be written, when the file cannot be handed to the app's user, when the app runs on a remote node, when Docker is rootless or uses user namespaces, when the host is not Linux, or when the control plane runs in a container that does not share the directory with the host at the same path.

## One value in several apps

When the same key is pasted into several apps, a change means editing every one of them. The project page has a card called **Used more than once**. Press **Check for copies** to list secrets that hold the same value in several apps of the project.

**Make it shared** keeps one [shared secret](/projects-and-organizations#shared-env-var-layering) on the project or environment and removes the copies. You see the plan first. Every app keeps the value it has, and nothing restarts. Apps that do not have the secret today but would receive it are listed, and you confirm them. Later previews that take over the variables of these apps receive it too.

**Replace everywhere** gives every copy one new value, for copies that should stay separate or have different names. It is saved like a normal secret edit and takes effect after a restart. In a protected environment it waits for the next release, and until then the app starts with the old value. The old value also stays sealed with the settings of each app's last release until its next one. A shared secret with the same value is listed too: it keeps the old value until you rotate it.

The dashboard is the easiest way: it needs no token and asks for your password. A normal CLI login is refused, because these commands follow the same rules as a [reveal with an API token](#api-tokens). To use them:

1. Sign in to the dashboard and create a token with `read:sensitive`, `write:sensitive` and `secrets:reveal`.
2. Set `APP_SECRET_REVEAL_TOKENS=on` in the server's environment and restart it. It is off by default.
3. Pass the token with `--token`. The CLI then asks for the password of the token's owner.

```bash
levelrail-cli secrets reuse --project shop
levelrail-cli secrets reuse share <group> --to project:<id>          # shows the plan
levelrail-cli secrets reuse share <group> --to project:<id> --yes
levelrail-cli secrets reuse replace <group> --value-stdin --yes < ./new-key
```

What to know:

- You confirm it's you first, like for a reveal. A project is compared only when you may reveal the secrets of every app in it. API tokens need the `secrets:reveal` ability and `APP_SECRET_REVEAL_TOKENS=on` as well, and agent tokens cannot use it.
- Values are compared on the server. The answer has names only, and each check is written to the audit log.
- Only secrets are compared. Plain variables, previews, common default values and values shorter than the setting `secrets.reuse_min_length` are left out.
- A copy stays in its app when moving it would lose something: a locked secret, one that builds use, its own expiry date or rotation rule, a preview value, or an app that is protected or managed by a compose file. The plan names the reason.
- If a run stops halfway, the remaining copies still work. Check again and run it once more.

## Not yet

- Plain variables that are sensitive by name or value are masked in API and CLI reads, but they are not registered with the output masker. A log line that prints one is not redacted. Store the value as a secret to get log masking.
- A value the app transforms in another way (a hash, a truncated copy, a different encoding) is not recognized.
- There is no per-app setting for output masking. `APP_SECRETMASK_MAX_VALUES` and `APP_SECRETMASK_MAX_VALUES_PER_OWNER` are the only tunables.

## Threat model

This protects against:

- **Shoulder surfing and shared screens**: values are masked by default, a reveal hides itself after 30 seconds and when the tab is hidden.
- **Screen recordings and screenshots** of the Environment tab, the deploy comparison or a support session.
- **A leaked read token or a read-only teammate**: `read` and `read:sensitive` tokens never see values on any read surface.
- **A stolen browser session**: a reveal still needs the password (and authenticator code) or a passkey, and every attempt is audited and rate limited.
- **Browser history and caches**: reveal and export responses are `POST` or `no-store`, and values never appear in URLs.
- **Accidental overwrite from a pasted file**: masked placeholders keep stored values.

It does not protect against:

- an attacker with root on the host, who can read the database, the master key in memory, or the running container's environment,
- an attacker who holds a root API token and the account password,
- a user with `write` who changes the app's image or command to print its own environment: deploying code is equivalent to reading the values that code receives.
