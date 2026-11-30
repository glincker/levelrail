# ADR 092: A friendlier CLI engine with a short command, doctor, TUI and Homebrew

Status: Accepted. Slices 1 to 6 shipped on release/v1.6.0 (styling and logo, `lrail`, error format, version skew, client doctor, installer and Homebrew `lrail`). Slices 7 to 13 (suggest and setup, TUI contexts, node doctor, update rollback, remaining packaging, core formula) are still open.

## Context

### Problem

1. The CLI is the main way people meet Levelrail, and today it is long to type (`levelrail-cli`), long to install (`brew install glincker/tap/levelrail-cli`) and quiet when something is off.
2. A real case on 2026-11-29: a Mac had a hand-installed CLI at v1.0.1 (built 2026-11-12) talking to a 1.5.x server. `builder join` printed nothing useful because that old binary has no `builder` command. Nothing told the user the CLI was old or that the server was newer.
3. The owner asks for: a short command, easy install and update, checks with suggestions, a local terminal dashboard that reaches remote servers and nodes without failing confusingly, good color and our logo, and `brew install levelrail`.

### What already exists (read on `origin/release/v1.6.0`, 2026-11-29)

Most of the engine is there. The gap is mostly naming, packaging, the client side of checks, and polish.

| Area | Exists | File or package | Gap |
| --- | --- | --- | --- |
| Self update | `update` verifies checksums and a Sigstore signature, channels `stable` and `beta`, package manager installs print the right command instead of replacing | `cmd/levelrail-cli/update.go`, `internal/cliupdate`, `internal/selfupgrade` | No rollback command. Not shipped in v1.0.1 binaries, so old installs cannot self update |
| Update nudge | Background check, one stderr line, silent for CI, `--json`, verbs `help`, `version`, `update`, off by env, default every 7 days, notice at most every 24 h | `cmd/levelrail-cli/update_hint.go`, `internal/cliupdate/hint.go` | Not tied to server skew |
| Version skew | `version --server` compares CLI and server and prints an upgrade line | `cmd/levelrail-cli/version.go` | Only when the user asks. No automatic warning |
| Doctor | Server health checks, `--fix`, `--local`, `--bundle`, subcommands `paths`, `cloud`, `reachability`, `macos`, `explain` | `cmd/levelrail-cli/doctor*.go` | `reachability` reports ports as the server sees them. No client-side checks (DNS, TLS, token, clock, skew, node agent from this machine) |
| TUI | `tui` command, Bubble Tea, 7 views (apps, databases, deploys, nodes, domains, alerts, backups), `--read-only`, log tail, golden tests, refuses without a TTY | `cmd/levelrail-cli/tui.go`, `internal/tui/` | One server only, no switcher, offline and reconnect behavior unverified |
| Contexts | Saved current context fills the profile when no flag or env sets one | `cmd/levelrail-cli/config_contexts.go` | Not shown in prompts or errors |
| Server identity | Profiles pin the server instance id and fingerprint, login refuses a different server | `cmd/levelrail-cli/auth_server_pin.go` | Failure text not checked for plain wording |
| Suggestions | Did you mean for verbs from `internal/clitree`, flag hints, next step lines on unknown commands | `cmd/levelrail-cli/suggest.go` | Not for flag names, values or live names |
| Completion | `completion` for bash, zsh, fish, PowerShell, and `completion install` | `cmd/levelrail-cli/completion*.go` | Not run by installers |
| Argv0 | `prog := filepath.Base(os.Args[0])`, so usage and hints print the name the user typed | `cmd/levelrail-cli/main.go` line 16 | `.exe` suffix not stripped (unverified, test it) |
| Install | `install-cli.sh`, `install-cli.ps1`, npm launcher, Scoop, winget step, nfpm `cli.yaml` (deb and others), AUR and Nix files, `setup-cli` action | `deploy/packaging/`, `.github/workflows/release.yml`, `.github/actions/setup-cli` | No `lrail` name, no man page, Homebrew formula is `levelrail-cli` in a tap |
| Signing | `checksums.txt` signed with cosign keyless plus a build provenance attestation | `release.yml` | Installers verify only in `auto` mode |
| Binary size | CLI built with plain `go build`, no `-s -w`, no `-trimpath` | `release.yml` line 229 | About 138 MB (see below) |

Bubble Tea and Lip Gloss are already direct dependencies in `go.mod`, as are `golang.org/x/term` and `sigstore-go`. A TUI needs no `go.mod` change. A new library (Bubbles, Huh) would.

### Why the binary is about 138 MB (read, not built)

One binary holds every command (hundreds of files in `cmd/levelrail-cli`), the API client, cloud provider SDKs behind `doctor cloud` and the Sigstore stack. Release builds do not strip symbols. Stripping with `-ldflags "-s -w"` and `-trimpath` normally removes a quarter to a third (general Go knowledge, unverified here: measure with one build). The TUI libraries are already linked, so the TUI adds close to nothing. Slimming is a separate packaging item, not a blocker.

## Research (read 2026-11-29, mark "unverified" means not read on the source)

| Source | Finding used |
| --- | --- |
| clig.dev, https://clig.dev/ | Show examples first in help. Disable color when stream is not a TTY, `NO_COLOR` is set, `TERM=dumb` or `--no-color`. Print something in under 100 ms. No animation when not a TTY. Rewrite errors for humans, put the key line last. Suggest the next command and suggest on typos but do not auto run. Names: short, lowercase, easy to type, not colliding with common tools. Config order: flags, env, project, user, system. |
| GitHub CLI environment, https://cli.github.com/manual/gh_help_environment | `NO_COLOR`, `CLICOLOR=0`, `CLICOLOR_FORCE`, disable prompts, disable spinner (text fallback), update check once per 24 h with an env opt out. Accessible colors and prompter in preview. |
| Bubble Tea, https://github.com/charmbracelet/bubbletea | Model, Update, View. Lip Gloss for styling and layout, Bubbles for components (viewport, spinner, input), Huh for forms. |
| k9s, https://k9scli.io/topics/commands/ | `:` command mode with aliases, `/` filter with fuzzy mode, `:ctx` to list and switch contexts, `--context`, `--readonly`. |
| lazygit, https://github.com/jesseduffield/lazygit | `brew install lazygit`, long binary name with a documented short alias (`lg`), `/` filter in every view. |
| Stripe CLI, https://docs.stripe.com/stripe-cli | One install script per OS, then one setup command; `stripe docs` opens docs from the terminal. |
| flyctl, https://docs.fly.io/flyctl | Onboarding is `auth login`, `launch`, `deploy`. The page does not explain the `fly` and `flyctl` names (unverified). |

Not read, so unverified and used only as direction: railway, vercel, wrangler, doctl, supabase and btop. What we say about them is limited to common knowledge: they ship a one line install, a login that opens the browser, a status or doctor style command and shell completion.

### Patterns to copy

| # | Pattern | Why | Where it goes |
| --- | --- | --- | --- |
| 1 | Example first help, `-h` works at the end of any command | People copy examples | `help` and per verb usage (existing `rootUsage`, `simpleUsage`) |
| 2 | Error shape: what failed, one line why, next command | Removes the guessing | New `errorf` helper, used by `reportError` |
| 3 | Next step line after success and failure, with real names filled in | Teaches the workflow | After `deploy`, `login`, `builder join`, `doctor` |
| 4 | Did you mean for flags and values, never auto run | Typos are the top cause of confusion | `suggest.go` |
| 5 | Update nudge once a day, silent in CI, pipes and `--json`, one env var to turn off | Respectful, matches gh | Already in `update_hint.go`, add skew |
| 6 | Responsive in 100 ms, spinner only on a TTY, text fallback otherwise | Feels fast, safe in logs | Wait steps in `apply_wait.go`, `deploy` |
| 7 | One command setup: login, pick profile, show the next step | First minute decides | `setup` and `first_run.go` |
| 8 | Context switcher and readonly flag in the TUI (`:ctx`, `--readonly`) | Fits many servers safely | `internal/tui` |
| 9 | `/` filter and `?` help overlay with the keys shown in a footer bar | Learnable without docs | `internal/tui` |
| 10 | Completion installed by the installer, with a manual command as backup | Tab works on day one | Packaging plus `completion install` |
| 11 | Short alias documented, long name kept | Typing speed without breaking scripts | `lrail` next to `levelrail-cli` |
| 12 | Doctor output with a bundle for bug reports | Lowers support cost | Existing `doctor --bundle`, add client checks |

## Decision

### 1. The short command: `lrail`

- Recommend **`lrail`**. It is five letters, reads as "Levelrail", and was not found on npm, PyPI, crates.io, AUR or Homebrew core on 2026-11-29 (public JSON endpoints, all returned not found). Debian package search gave no match through the sources API but the result is weak (unverified).
- **`lr` is risky and should not be the default.** Homebrew core has a formula `lr` (a file list utility, verified at formulae.brew.sh), so `brew install levelrail` would fail to link `lr` for anyone who has that formula. `lr` is also an existing npm package and PyPI project (verified). Users who want it can run `alias lr=lrail`, and docs say so.
- `lrcli` and `lr-cli` were not found installed on the owner's Mac. They are longer than `lrail` and add nothing, so not chosen.
- **Same binary, two names.** `levelrail-cli` stays forever. The installers and Homebrew create `lrail` next to it: a symlink on macOS and Linux, a copy on Windows (symlinks need rights there). No second release asset, no second build.
- The CLI already prints the name it was started as. Add one `normalizeProg` step that strips `.exe` and maps any known alias to its own name, so usage, hints, completion and update commands show what the user typed. `update` refreshes the sibling link or copy after replacing the binary.
- Completion and docs cover both names. Docs show `lrail` first and mention `levelrail-cli` as the long form.

### 2. Install and update story

| Channel | Now | Target |
| --- | --- | --- |
| Homebrew tap | `brew install glincker/tap/levelrail-cli` | Formula `levelrail` in the same tap, `levelrail-cli` kept as an alias. One line: `brew install glincker/tap/levelrail` (taps on first use, unverified for the owner's brew version) |
| Homebrew core | not submitted | `brew install levelrail` (see section 6) |
| Script | `install-cli.sh`, `install-cli.ps1` | Also install `lrail` and shell completion, print the next step |
| Linux packages | deb through nfpm, AUR file | Add rpm and apk from the same nfpm file (unverified which formats the release runs), completions and man page in system dirs |
| Windows | PowerShell script, Scoop, winget step | Same `lrail` copy, completion hint |
| Self update | `update` with checksum and Sigstore check | Add `update --rollback` (keep the previous binary one release) |

Update nudge rules (mostly built, keep them):

- Check at most once a day (the default today is 7 days with a 24 h notice repeat, decide in the open decisions).
- Silent in CI (`CI`, `LEVELRAIL_CI`), when stdout or stdin is not a TTY, with `--json`, for `help`, `version`, `update`, and when `LEVELRAIL_NO_UPDATE_CHECK` or `LEVELRAIL_CLI_UPDATE_NOTICES=off` is set.
- Never delays the command: one background GET, a capped wait, one stderr line.
- **What the check sends:** a plain HTTPS GET to the public release feed (GitHub's releases API by default, or the mirror in `LEVELRAIL_RELEASE_API_URL`). No telemetry, no id, no token. The request still reveals the client IP and the HTTP client's user agent to the feed host. Confirm the exact headers in the slice test and print them in `update --help`.
- Package managers own their installs: brew, npm, pnpm and yarn print the right command and do not replace the file (already done through `DetectMethod`).
- **Verification:** `checksums.txt.sigstore.json` is cosign keyless, verified in the CLI through `sigstore-go`. A failed check changes nothing. `--channel` pins `stable` or `beta`; add `--version <tag>` pinning is already covered by `selfupgrade.ValidTag` on the target argument (confirm in the test).
- **Old binaries:** v1.0.1 has none of this. The fix for the owner's Mac is a one time reinstall by brew or the script, and the tap formula plus docs say so. After that the nudge works.

**Version skew warning (new).** After the first authenticated call per profile per day, compare CLI and server. Warn when the major differs, or the CLI minor is behind the server by one or more (the server may offer commands the CLI lacks). One stderr line: `This lrail is 1.0.1, the server is 1.5.16. Some commands are missing. Run: brew upgrade levelrail`. Cache the server version per profile for 24 h, silent in CI and `--json`. A CLI newer than the server gets a softer line only on a failing command ("this server may not have it").

### 3. Smarter and helpful

**Error format (one shape everywhere):**

```
error: could not reach https://deploy.example.com (connection timed out after 10s)
why:   no answer from port 443, the server may be down or blocked on this network
next:  lrail doctor
```

Rules: three lines at most, `why` is one line, `next` is a real command with real names. `--json` keeps the existing JSON error and adds `hint` and `next` fields. Exit codes stay as they are (`exitUsage` and others).

**`lrail doctor` client side (new, runs before the server checks, `--local` skips the server):**

| Check | Pass condition | On failure, next step |
| --- | --- | --- |
| Profile and server | A profile resolves, show its name and URL | `lrail setup` |
| DNS | The host resolves (show IPv4 and IPv6) | Check the name, or `lrail login --api-url ...` |
| TLS | Handshake works, expiry more than 7 days, or the pinned fingerprint matches | Show the pin and `lrail login --reauth` |
| Token | A cheap authenticated GET is accepted | `lrail login` |
| Reachable and latency | Server answers in time | Proxy hint (`HTTPS_PROXY` is read), then firewall hint |
| Version skew | See above | The upgrade command for this install method |
| Clock skew | HTTP `Date` header within 60 s of local time (tokens and certs fail otherwise) | Enable time sync |
| Node agent | For `doctor node <name>`: agent port opens from this machine, mTLS handshake pins the stored fingerprint (same pinning as `builder join` and `nodes join-token`) | Show which side failed: port, TLS, or fingerprint |

Thresholds (60 s, 7 days, timeouts) read from env with defaults (repo rule: no hardcoded thresholds). Output uses the color rules below and a final line with the count of problems.

**Suggestions.** Extend `closestMatches` to flag names (from the verb's own flag set) and values (app, node, domain names fetched from the active server, cached per profile for a few minutes, never blocking, skipped when offline). Context hints: after a failed deploy print `lrail logs <app>` with the app name; after `login` print `lrail setup` or `lrail ls`. `lrail help <words>` routes to the existing `commands search`. Completion installs itself at install time, and `lrail completion install` is the manual path (exists today).

**First run.** `lrail setup` (exists as `setup.go` and `first_run.go`) becomes one command: ask for the URL, run device login, pin the server, print the medium logo once and three next steps. Non-interactive flags keep it scriptable.

### 4. Terminal dashboard (`lrail ui`, alias of the existing `tui`)

- **First version = what exists plus remote resilience.** Keep the seven views, the footer key hints and `--read-only`. Make read-only the default on first launch for a new profile, press a key to enable actions (decision for the owner).
- **Server switcher:** `:ctx` (k9s style) lists saved profiles, `--profile` starts on one. Switching cancels the old requests and clears panels.
- **Connection state per panel, not for the screen:** each panel shows `loading`, `ok`, `stale (12 s ago)` or `offline: <why> (retry in 8 s)`. A header badge shows the server and a dot (ok, slow, offline). Reconnect with backoff from 2 s to 30 s with jitter, thresholds from env (`APP_TUI_REFRESH` exists).
- **No panic, no corruption:** handle `tea.WindowSizeMsg` for every view, minimum size message under 60x15, recover per command, restore the terminal on exit and on signal.
- **Actions** map to existing API calls with a confirm step (restart, deploy, rollback). No new endpoints.
- **Keyboard and accessibility:** every action has a key shown in the footer, `?` opens help, no color only meaning (status words and symbols stay), honors `NO_COLOR`, nothing flashes, `--no-motion` (or `LEVELRAIL_REDUCE_MOTION`) turns off spinners.
- **Not a TTY:** exit with the current message and point to `apps list` and `attention`.
- **Library choice:** stay on Bubble Tea and Lip Gloss (already direct dependencies, no `go.mod` change). Bubbles (spinner, viewport) and Huh (forms for `setup`) would need `go.mod` edits, an **owner approval item**. First version does not need them.
- **Size impact:** negligible, the libraries are already linked.

### 5. Contexts and remote hosts without confusing failures

What fails confusingly today (read in `cmd/levelrail-cli/auth_server_pin.go`, `internal/apiclient/client.go`, `version.go`, `doctor_reachability.go`):

- The default HTTP client timeout is 15 minutes (`client.go` line 133), so a dead host looks like a hang. Retries exist only for safe requests (`retrySafe`).
- `version --server` and many errors print the Go error text (`could not reach ...: <wrapped>`) with no next step.
- `doctor reachability` runs on the server, so it cannot say whether this machine can reach a node.
- The active context is silent. A user can run a command against the wrong server without seeing which one.

Policy:

| Item | Rule |
| --- | --- |
| Connect timeout | 10 s, whole request default 60 s for reads, long operations keep their own limits; read from env |
| Retry | Idempotent reads retry 2 times with backoff and jitter. Writes never retry without an idempotency key (matches `retrySafe`) |
| Proxy | Honor `HTTPS_PROXY`, `NO_PROXY`. `doctor` prints whether a proxy was used |
| Pinned or self signed cert | Fingerprint pin (existing) is the way to trust a self signed server. Error says the pinned and seen short ids, never full secrets |
| Wrong server guard | Print the profile and host in the one line error footer, and in `whoami` |
| IPv4 only networks | Some networks need IPv4 first. `doctor` shows both address families. For ssh based flows the known environment quirk is `ssh -4 -o IPQoS=none`, documented only as a hint |

### 6. Homebrew core (the formula named `levelrail`)

- **Notability rule.** Homebrew's Package Acceptance Policy (https://docs.brew.sh/Package-Acceptance-Policy, read 2026-11-29): a GitHub project normally qualifies with at least 30 forks, 30 watchers or 75 stars. If the submitter is the repository owner or a commit author whose email matches the project homepage domain, the bar is "at least 90 forks, 90 watchers or 225 stars". Any one metric is enough. A repository under 30 days old is normally ineligible. Metrics count only for the canonical upstream repository.
- **Our numbers (GitHub API, 2026-11-29):** 244 stars, 21 forks, 2 watchers, created 2026-08-14 (107 days). The owner submitting means the higher bar applies. Stars (244 of 225) pass. Forks and watchers do not and do not need to. The margin is 19 stars. License: GitHub now reports Apache-2.0, so the detection concern is closed.
- **How the audit combines them:** the policy text says "or", so one metric suffices. The audit code was not readable (the raw file 404ed), so the exact implementation is unverified. A reviewer can still override.
- **What else blocks:**
  1. The current tap formula downloads prebuilt binaries. Core requires building from source (https://docs.brew.sh/Acceptable-Formulae: formulae must build and pass tests, binary only software belongs elsewhere). A core formula needs `depends_on "go" => :build`, `std_go_args` with the version `-ldflags`, build of `./cmd/levelrail-cli`, from the tagged source tarball.
  2. A real test block. Homebrew calls `--version` and `--help` tests bad but better than none (Formula Cookbook). Use `lrail doctor --local --json` style offline output or `completion bash` and assert on content.
  3. Build must work on Homebrew CI (macOS and Linux). The CLI has no CGO and no embedded web (comment in `release.yml`), so it is plausible. Build time and memory for the large module graph are unverified, measure first.
  4. Stable tagged releases (we have them), no downstream patches, a livecheck only if the default strategy fails.
  5. Audit: `brew audit --new --strict --online levelrail` and `brew style` must pass (https://docs.brew.sh/Adding-Software-to-Homebrew). One formula per pull request.
- **Name and installs:** formula `levelrail`, installs `levelrail-cli` and `bin.install_symlink "levelrail-cli" => "lrail"`, plus completions (`generate_completions_from_executable`) and a man page under `share/man`. A formula installing a binary under another name is common (unverified for our case, ask in the pull request). The formula follows server release tags, bumped by Homebrew's own autobump or by hand.
- **Go or no-go:** **Go, conditional.** The project passes the stars threshold today. Do it after the tap formula is renamed and the source build is proven locally, and after 1.6.0 so a clean tag is the first submission. Risk: dropping under 225 stars before review, or a reviewer asking for more public interest beyond the author (the policy says submissions must show interest "beyond its author").
- **Outward action, owner only. This ADR does not do it.** Steps: (1) owner confirms the name and approves; (2) run `brew create --go` on the tag tarball in a fork of homebrew-core; (3) `HOMEBREW_NO_INSTALL_FROM_API=1 brew install --build-from-source levelrail`; (4) `brew test levelrail`, `brew audit --new --strict --online levelrail`, `brew style --fix levelrail`; (5) open the pull request from the owner's account; (6) answer review. After merge, keep the tap formula as a fast channel or retire it with a deprecation notice.

### 7. Release sizing

Be honest: the 1.5.17 train is wrapping up and `release/v1.6.0` already contains it. "1.5.17" below means "ship if the train is still open, otherwise first in 1.6.0".

| Item | Release | Risk | Why |
| --- | --- | --- | --- |
| Color kit and logo rendering | 1.5.17 | Low | Pure rendering, golden tests |
| `lrail` name, argv0 normalizing, completion for both | 1.5.17 | Low | Small change to `main.go` prog handling |
| Error format helper (first verbs) | 1.5.17 | Low | Additive, JSON keeps shape |
| Version skew warning | 1.5.17 | Medium | Needs one cached call, must stay silent in scripts |
| Client side `doctor` core checks | 1.5.17 stretch | Medium | Network code, needs a fake server |
| Tap docs, tap formula rename, installer `lrail` link | 1.5.17 | Low | Packaging work package, files need owner approval |
| Flag and value suggestions, help search, setup flow | 1.6.0 | Medium | Touches many verbs |
| TUI switcher, offline states, resize tests | 1.6.0 | Medium | State handling |
| `update --rollback`, link refresh | 1.6.0 | Medium | File replacement on three OSes |
| Node doctor with fingerprint pin | 1.6.0 | Medium | mTLS code, review by a security reviewer |
| Homebrew core submission | After 1.6.0 tag | Owner | Outward action |

## Visual identity in the terminal

### Color rules

| Role | Truecolor | 256 | 16 | Always paired with |
| --- | --- | --- | --- | --- |
| Brand | `#107292` (light bg) or `#2fb3dc` (dark bg) | 31 / 38 | cyan | the word or logo |
| ok | `#16a34a` | 34 | green | `ok` or a check symbol |
| warn | accent yellow `#fbbf24` (value from ADR 022 and the OG cards, owner to confirm) | 214 | yellow | `warn` |
| fail | `#dc2626` | 160 | red | `fail` or `error:` |
| hint | dim default foreground | 244 | bright black | `next:` or `hint:` |

- Off when: `NO_COLOR` is non-empty, `CLICOLOR=0`, `TERM=dumb`, `--no-color`, CI mode, the stream is not a TTY (checked per stream), or `--json`.
- On anyway when `FORCE_COLOR` or `CLICOLOR_FORCE` is set and not `0`, unless `NO_COLOR` is set.
- Depth: `COLORTERM=truecolor` or `24bit` gives truecolor, `TERM` containing `256color` gives 256, else 16.
- Light and dark safe: no pure white or black text, only the foreground default plus accents. Background unknown means use the dark set (most common). Never rely on color alone.
- Existing code to unify: `colorDisabled` in `ci_mode.go`, the `NO_COLOR` reads in `tui.go` and `update_hint.go`. One package `internal/clistyle` becomes the single place.

### Logo rules

Shown: first run (medium), `lrail version` (compact), once after a successful update (compact), `lrail --version` never. Never in `--json`, CI, pipes, non-TTY, `help` of other verbs, or repeated on every command. Honor `--no-banner` and `LEVELRAIL_NO_BANNER`. Source of the shape and colors: `web/public/favicon.svg` (three rounded rails, base widest and darkest, top narrowest and lightest). Ramp: top `#58B1CE`, middle `#107292`, base `#084F67` on light terminals. On dark terminals lift one step: top `#58B1CE`, middle `#2fb3dc`, base `#107292` (the values in `internal/brand/defaults.yaml`). Without color the art prints as is. Without Unicode (`TERM=linux`, or `LC_ALL=C`) print the wordmark line only.

## Testing plan

1. **Golden tests:** `internal/clistyle/testdata/*.golden` for the compact and medium logo (color on and off), error format, doctor output with a fake server, skew line. Golden files are regenerated with a flag, never by default.
2. **Matrix test** for color detection: every env combination in the table (`NO_COLOR`, `CLICOLOR`, `FORCE_COLOR`, `TERM=dumb`, TTY or not).
3. **Fake server** (`httptest`) for doctor and skew: slow, 401, wrong certificate, wrong fingerprint, skewed `Date` header, old version.
4. **PTY tests** for the TUI using a pseudo terminal helper (a new test only dependency is a `go.mod` edit, ask first, otherwise drive `tea.Program` with `tea.WithInput` and `WithOutput` as `run.go` already allows): resize storms, offline panel, switcher, quit restores the terminal.
5. **Cross platform:** `GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/levelrail-cli` (never write the binary into the repo), run the new tests on macOS arm64 and linux, check `.exe` stripping with a table test.
6. **Guard tests that catch CLI additions:** `internal/clitree` `TestCommandTree_MatchesDispatchSwitches`, `internal/apiclient` `TestNoNewHandWrittenGetters` (new client checks must use generated getters), `scripts/regen.sh -check -all`. Run them before every push of a CLI slice.
7. **Manual script for the owner's Mac** (fresh brew install, upgrade from the v1.0.1 binary, remote node join):
   1. Move `~/.local/bin/levelrail-cli` aside. Install with the tap line. Run `lrail version` (compact logo, version, path), `lrail doctor`.
   2. Put the old v1.0.1 binary first on `PATH`, run `levelrail-cli builder join` and note the missing command. Install the new one, run the same, confirm the skew line and a `Joined` line.
   3. `lrail login`, then `lrail setup`, then `lrail ui --read-only`. Resize the window, disconnect Wi-Fi, reconnect, check the offline badge and recovery.
   4. On a remote node: `lrail nodes join-token`, join, then `lrail doctor node <name>`. Break the port, then the fingerprint, check each message.
   5. `NO_COLOR=1`, `| cat`, `--json` and `CI=1` runs show no color, no logo, no nudge.

## Slices

One Go builder at a time, 10 to 20 minutes each, targeted tests only. Owners: **C** = CLI code (this session), **P** = packaging and release (other session). Avoid the files owned by other sessions (`boot_spread*`, `spread_*`, `internal/store` nodes, `replica_spread.go`, `nodes.go`, `internal/nodehealth`, `web/src/components/domains` and `security`, hand edits under `docs/cli`). No migrations needed.

| # | Owner | Release | Files | Failing test first |
| --- | --- | --- | --- | --- |
| 1 | C | 1.5.17 | new `internal/clistyle/{color,logo,style}.go`, `testdata/` | `TestColorMode_Matrix`, `TestLogo_Golden`, `TestLogo_Fits80Columns` |
| 2 | C | 1.5.17 | `cmd/levelrail-cli/main.go` (prog line only), `completion*.go`, `version.go` shows compact logo | `TestNormalizeProg`, `TestCompletion_BothNames`, `TestVersion_LogoOnlyOnTTY` |
| 3 | C | 1.5.17 | new `cmd/levelrail-cli/errors_format.go`, use in `reportError` | `TestErrorFormat_Golden`, `TestErrorFormat_JSONKeepsShape` |
| 4 | C | 1.5.17 | new `cmd/levelrail-cli/skew.go`, hook in `main.go` after dispatch | `TestSkew_Matrix`, `TestSkew_SilentInCIAndJSON` |
| 5 | C | 1.5.17 stretch | new `cmd/levelrail-cli/doctor_client.go`, call from `doctor.go` | `TestDoctorClient_FakeServer` (timeout, 401, bad pin, clock) |
| 6 | P | 1.5.17 | `deploy/packaging/homebrew/levelrail-cli.rb.tmpl` (rename, alias, symlink), `install-cli.sh`, `install-cli.ps1` | See work package |
| 7 | C | 1.6.0 | `suggest.go`, completion helpers: flags, values, cached names | `TestSuggest_FlagsAndValues` |
| 8 | C | 1.6.0 | `help` routing to `commands search`, `setup.go`, `first_run.go` | `TestHelpWords_Search`, `TestSetup_FirstRunFlow` |
| 9 | C | 1.6.0 | `internal/tui/{model,data,view}.go`: switcher, per panel state, backoff | `TestTUI_OfflinePanel`, `TestTUI_ResizeKeepsLayout`, `TestTUI_SwitchContext` |
| 10 | C | 1.6.0 | `doctor_node.go` (agent port plus pin) | `TestDoctorNode_PinMismatch` (security review) |
| 11 | C | 1.6.0 | `update.go`, `internal/cliupdate`: `--rollback`, refresh `lrail` link | `TestUpdate_Rollback`, `TestUpdate_RefreshesAlias` |
| 12 | P | 1.6.0 | nfpm completions and man page, rpm and apk, Windows copy, container image | See work package |
| 13 | P | After 1.6.0 | core formula (owner action) | `brew audit --new --strict` |

## Work package for the packaging session (P)

All files below are release configuration or packaging and **need owner approval to change** (`.github/workflows/release.yml`, `deploy/packaging/**`, tap repository).

| Deliverable | Acceptance check |
| --- | --- |
| Formula `levelrail` in `glincker/homebrew-tap`, alias `levelrail-cli`, installs `levelrail-cli`, symlink `lrail`, completions, man page | In a clean prefix `brew install glincker/tap/levelrail` then `lrail version` and `man lrail` work, `brew test` and `brew audit --strict` pass |
| Man page `lrail.1` generated from the command tree at release time | `man lrail` renders, no manual file edits, drift check in CI |
| `install-cli.sh` and `.ps1` create `lrail` (link or copy), install completion for the detected shell, print next step | Run with `LEVELRAIL_BINARY_FILE` in a temp dir: both names run, completion file exists, nothing outside the install dir and the shell completion dir is touched |
| nfpm `cli.yaml`: add `/usr/bin/lrail` symlink, bash and zsh and fish completions in system dirs, man page, rpm and apk outputs | `dpkg -c` and `rpm -qlp` list the files, install in a container works |
| Windows: `lrail.exe` copy in Scoop and winget manifests, `Path` unchanged | Manifest lint passes, both names run (needs a Windows runner or the owner's test) |
| Tiny CLI image (static, from scratch or distroless), tag per release | Image runs `lrail version`, size reported in the release notes |
| `setup-cli` action: optional `lrail` on PATH, version input kept | Existing workflow using it still passes |
| Release build flags: test `-trimpath -ldflags "-s -w"` size, keep version ldflags | Binary smaller by the measured percent, `levelrail-cli version` unchanged, signature and provenance steps still pass |
| Docs: `docs/installing.md` and README install section show `lrail` first | Link check passes |

Snap and Flatpak are skipped: not cheap, no demand yet. Shell prompt and editor integration are later items.

## Consequences

- One short command, no break for scripts, one binary to sign and test.
- The nudge and skew line fix the "old CLI, new server" case, but only for installs that already have `update`.
- Adds a small style package and a few cached calls. No new server endpoint, no migration.
- Homebrew core adds a build from source on every release for Homebrew's CI, which may expose build time problems.

## Open owner decisions

1. Command name: `lrail` (recommended), or another candidate. Is `lr` documented as a user alias only?
2. `go.mod` approval: none for the first TUI. Approve Bubbles or Huh later, and a PTY test library?
3. Homebrew core submission: approve the steps in section 6 after 1.6.0, and who submits.
4. Update checks default on (today) every 24 h or 7 days? Keep the env opt out?
5. Signing: keep cosign keyless on `checksums.txt` and verify in the CLI by default for `update`; make installers fail closed (`APP_INSTALL_VERIFY=require`) by default?
6. TUI starts read-only on a new profile?
7. Release config changes in the packaging work package (`release.yml`, tap, nfpm).
8. Warn color: confirm the yellow `#fbbf24` and the logo on first run.

## Appendix: ASCII logo (fits 80 columns)

Compact (3 lines, for `version`, `doctor` header). Colors top to bottom: light, middle, dark ramp.

```
    ▟████▙
  ▟████████▙
▟████████████▙
```

Medium (8 lines, first run). Two rows per rail, one blank row between rails.

```
        ▄██████████▄
        ▀██████████▀

    ▄██████████████████▄
    ▀██████████████████▀

▄██████████████████████████▄
▀██████████████████████████▀
```

Wordmark line (one line, falls back when Unicode or color is off):

```
▟█▙ levelrail   self-hosted deploys   lrail help
```
