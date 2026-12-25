---
title: "Dashboard screenshots"
description: Regenerate real dashboard screenshots from a live control plane with metrics and logs.
"og:url": "https://docs.levelrail.com/screenshots"
---

The PNG files in `docs/assets/screenshots/` are captured from a real, running control plane. They show real deployed containers, real metrics, and real log lines, with no mocking or hand-editing.

Screenshots are produced by `scripts/screenshots/capture.sh`, a manual maintainer tool (not a CI job). Deploying real containers and accumulating metrics takes a couple of minutes, too slow for every PR. Re-run it by hand whenever the dashboard changes significantly and existing screenshots look stale.

<Accordion title="Prerequisites">
- Docker, running locally (`docker info` should succeed)
- Go and Node.js/npm (to build the control plane, CLI, and frontend)
- Python 3 with Playwright installed, and [shot-scraper](https://shot-scraper.datasette.io/):
  ```
  pip install playwright shot-scraper
  playwright install chromium
  ```
</Accordion>

## Running it

```
scripts/screenshots/capture.sh
```

The web bundle is built with demo disk-pressure thresholds (`VITE_DISK_*`), and each shot waits up to 90 seconds for its page to load. Pages that never reach the load event are left out of `shots.yml` rather than failing the run.

Before any shot is taken, `scripts/screenshots/leak_check.py` loads every page in the config and fails the run if it shows a public IP, an email, a sslip.io host, this machine's hostname, or an app error page. Private and loopback addresses are allowed. The pipeline pins demo addresses (documentation ranges) for the public host, advertise host, mesh, and app network pool so no real address reaches a shot.

Each run writes every entry in `shots.yml` twice: the OLED theme under the listed filename, the light theme with a `-light` suffix, and the regular dark theme with `-dark` for any shot listed in `darkAlso` (none today) (for example `app-overview-light.png`). Only the pages it can reach are captured, and output is optimized to stay under about 400 KB per image.
The script runs the whole pipeline, from building binaries to capturing screenshots:

```mermaid
flowchart LR
  A["Build binaries"] --> B["Start control plane"]
  B --> C["Deploy two real apps<br/>+ a managed database"]
  C --> D["Trigger redeploys"]
  D --> E["Send HTTP traffic"]
  E --> F["Wait 75 seconds<br/>for metrics"]
  F --> G["Log in<br/>via browser"]
  G --> H["Capture screenshots"]
  H --> I["Clean up<br/>scratch dir"]
```

<Accordion title="Full pipeline details">
1. Build fresh binaries into a scratch directory
2. Start a control plane against a separate scratch data directory
3. Deploy two real apps from public images, plus a real managed Postgres database
4. Trigger real redeploys to build deploy history
5. Send real HTTP traffic to the apps
6. Set an example secret, a domain, and a [load balancer](/load-balancing) so the environment, domains, and load balancer pages aren't empty. Also seed a pipeline with one run, an export destination, and an archive so the pipeline, storage, and archive pages have content
7. Wait about 75 seconds for metrics to accumulate at 15-second resolution
8. Log in through the real `/login` form
9. Capture screenshots with `shot-scraper`

It cleans up after itself on exit (including on failure): the deployed apps and database are deleted, the control plane process is stopped, and the scratch directory is removed. It's safe to re-run any time; each run picks a free local port rather than assuming one is available, and overwrites the configured PNGs in place.

Set `KEEP_SCRATCH=1` to leave the scratch directory (binaries, data dir, server log, session state) in place after a run, useful for debugging a failed capture.
</Accordion>

<Accordion title="Why not dev-mode's fixed tokens?">

The control plane binary builds with `-tags embedweb` to serve the real built frontend (same as a user would run). This also compiles out the `APP_DEV_MODE` bypass, so dev-mode's fixed tokens aren't available.

Instead, the script:

1. Bootstraps a real admin account using `APP_ADMIN_USERNAME`/`APP_ADMIN_PASSWORD`
2. Logs into the browser through the actual login form
3. Authenticates the CLI using the real device-login flow (`levelrail-cli auth login --device`)
4. Approves the login through the browser

All credentials are freshly created for each run and never leave the scratch data directory.
</Accordion>

## Demo mode captures

`capture.sh` deploys two real apps minutes before shooting, so charts are thin and the dashboard is sparse. For populated hero pages (dashboard home, apps list, metrics, deploy history, deployments, nodes, alerts, status pages) use `scripts/screenshots/capture-demo.sh` instead. It seeds 14 days of fictional history with `levelrail demo seed`, serves it with `levelrail demo serve` on a free loopback port from 8095 up, and logs in as the read-only demo account (`demo` / `demo-readonly`). No Docker is needed. It also applies `scripts/screenshots/demo-extra-seed.sql` (needs `sqlite3`) and serves with `APP_RELEASE_BINDINGS=shadow` so the app overview shows release records.

```
scripts/screenshots/capture-demo.sh
```

Prerequisites are Go, Node/npm, Python 3 with Playwright, and shot-scraper. Set `OUT_DIR` to write somewhere other than `docs/assets/screenshots`. It writes the same file names as `capture.sh` (dark, plus `-light`), so it refreshes those images in place. The demo banner, guided tour, blocked-write toast and floating help bubble are hidden per shot, with the tour marked done in the saved browser state.

Speed: the web bundle and binary are cached under `${XDG_CACHE_HOME:-$HOME/.cache}/levelrail-screenshots` and rebuilt only when the git HEAD or the `web/`, `cmd/`, `internal/` changes differ (`FORCE_BUILD=1` rebuilds). Dark and light run in parallel, each split into `SHOT_WORKERS` (default 4) `shot-scraper` processes, and every shot waits for the page to be ready (main mounted, no skeleton or `aria-busy`) with only a short floor (`WAIT_FLOOR_MS`, default 800). Subset runs: `ONLY="dashboard-home,apps-list"` (output names without `.png` or `-light`) and `THEMES=dark`. A timing summary prints at the end.

`demo serve` refuses to start on a host that has a Docker socket. There, run it in an isolated Linux root without the socket (a container or VM chroot) and pass `DEMO_URL=http://127.0.0.1:<port>` to `capture-demo.sh` or `refresh.sh`.

Use `capture.sh` for settings, setup and anything that needs real containers (logs, load balancer, database detail). The page list for the demo run lives in `scripts/screenshots/shots-demo.yml`.

`capture.sh` starts a control plane on the local Docker daemon, which then also reconciles and cleans up there. On a machine with other containers, run the control plane inside its own Docker-in-Docker container instead, seed it by hand, and capture the pages in `shots-isolated.yml` with `scripts/screenshots/capture_isolated.py`. It takes a base URL and a saved session and writes the same file names.

## Targeted refresh

### Themes and file names

Screens are captured in the OLED theme by default (`levelrail-theme` = `oled`, root classes `dark oled`). Names: `name.png` is OLED, `name-light.png` is light, `name-dark.png` is the regular dark theme. Existing light names are unchanged. `manifest.json` holds `defaultThemes` (oled, light) and `darkAlso`, the ids that also get `-dark` (empty today); a shot can override with its own `themes` list. Each manifest shot has a `usedIn` list of the docs, README or site files that show it. A shot with an empty `usedIn` is skipped by default: add `--all` to `refresh.sh` or set `ALL_SHOTS=1` for `capture.sh` and `capture-demo.sh` (an explicit `ONLY` or `--ids` always captures). `THEMES=oled` limits a run to one theme. To capture only the used shots in OLED: `THEMES=oled scripts/screenshots/refresh.sh --changed --force`, or `THEMES=oled scripts/screenshots/capture-demo.sh`.

`scripts/screenshots/refresh.sh` recaptures only the demo screens a change affects, instead of the whole set. `scripts/screenshots/manifest.json` maps each screenshot id to its route, viewport, scenario, output path and the source globs that affect it (plus a `shared` list such as global CSS). `manifest.hashes.json` stores a hash of each id's inputs from its last capture, so an unchanged screen costs nothing.

```
scripts/screenshots/refresh.sh --list
scripts/screenshots/refresh.sh --changed --dry-run          # base: merge base with origin/main
scripts/screenshots/refresh.sh --changed origin/release/x   # explicit base
scripts/screenshots/refresh.sh --ids nodes,alerts --preview /tmp/pr-shots
scripts/screenshots/refresh.sh --files web/src/components/NodesTable.tsx --dry-run
```

A run starts one demo control plane per scenario and one browser session per theme through `capture-demo.sh` with `ONLY=<ids>`, and replaces the PNGs (dark and `-light`) in place. `--preview DIR` also writes `before/`, `after/` (resized, stripped, size capped by `PREVIEW_WIDTH` and `PREVIEW_MAX_KB`) and `preview.md`, a table with one row per id to paste into a PR description. Demo data only. The disk guard stays: the script refuses below 7 percent free, and writes only to `docs/assets/screenshots`, the hash sidecar and the preview dir. Add the globs for a new screen to the manifest when you add it to `shots-demo.yml`.

### Before a release

```sh
scripts/screenshots/refresh.sh --check                      # base: merge base with origin/main
scripts/screenshots/refresh.sh --check origin/release/x     # explicit base
```

It is `--changed --dry-run` with an exit code: 1 when a screen's sources changed since its last capture (the ids are printed), 0 otherwise. Recapture with `refresh.sh --ids <ids>` and commit the images with `manifest.hashes.json`. A screen with no stored hash counts as stale once its sources change. There is no CI job for this.

## One source of truth

`docs/assets/screenshots/` plus `scripts/screenshots/manifest.json` is the only place a screenshot is captured, edited or stored. The README and its translations, the docs and the scripts reference those paths and no others. Everything else is derived, never hand copied:

```
scripts/screenshots/publish.sh /path/to/out    # site WebPs (names from site-names.txt), canonical PNGs
scripts/screenshots/check-single-source.sh     # read-only: lists duplicate images and references that point elsewhere
```

`publish.sh` writes only into the directory you pass (it refuses a path inside this repo), so point it at a checkout of the site or any scratch folder and copy from there. It never edits another repo. Run the check before a release next to `check-refs.sh`.

The demo captures get a settled, full estate from `scripts/screenshots/demo-polish.py` (applied by `capture-demo.sh` to the scratch database only): healthy status everywhere, read and calm alerts, a served certificate check, builders, delivery metrics and build history. It never runs against a real instance.

## Files

- `scripts/screenshots/shots.yml`: the `shot-scraper multi` config, one entry per PNG.
- `scripts/screenshots/login_state.py`: logs into a running control plane through the real login form and saves the session as a Playwright storage state file, reused across every shot.
- `scripts/screenshots/capture.sh`: orchestrates the whole pipeline.
- `scripts/screenshots/capture_isolated.py` and `shots-isolated.yml`: the same kind of pages from an instance you started and seeded yourself.
- `scripts/screenshots/stub_shots.py`: demo views whose sensitive responses are stubbed in the browser, run by `capture-demo.sh`.
- `scripts/screenshots/leak_check.py`: scans the shot pages for real identifiers and error pages before capture.

## Screens that need more than one node

Some screens do not exist on a single node: the multi-node topology view, cross-node ingress routing, a second node's own health. `capture.sh` does not cover them. Capture these by hand from a real multi-node cluster you control, with a logged-in browser session, and save the PNGs to `docs/assets/screenshots/` with a `multi-node-` prefix so their source is obvious. Embed them in [Multi-node](/multi-node) or [Network topology](/network-topology).

<Warning>
Never commit a credential, a session token, or a `.env` file from this process. Only the resulting PNGs and doc edits are safe to commit.
</Warning>

If you lose access to the admin account on a cluster you own, `sudo APP_DATA_DIR=<data dir> levelrail recover-admin` resets the `admin` account directly against the local database (add `-username` to pick another, `-password` to pin the password, `-create` when the account does not exist yet). It changes a live credential, so rotate or remove it once you are done.

## See also

- [Getting started](/getting-started) for building and running the control plane locally
- [Identity and access](/identity-and-access) for device login flow details
- [Feature catalog](/feature-catalog) to understand which dashboard pages are captured
- `scripts/screenshots/capture-demo.sh` and `shots-demo.yml`: the Docker-free demo-mode variant.

## Shot list

`scripts/screenshots/shots-demo.yml` shoots full pages at 1440x900 so side panels and wide grids show. Rejected in the demo: databases and the engine picker (empty), backups, the Add node dialog (writes are blocked). Per feature: `app-requests`, `app-env-overrides`, `app-volumes`, `accept-invite`, `reset-password`. `app-request-capture`, `app-env-versions` and `database-branches` show data the demo account may not read (`read:sensitive`), and `app-overview-page` and `app-processes` need a running container the demo does not have. `stub_shots.py` answers only those GET requests inside the capture browser with fictional data, so the server and demo permissions are unchanged. Add a view there, not by widening the demo role.
