# Contributing to Levelrail

Thanks for taking a look at this project. It's early and moving fast,
so a few conventions keep changes easy to review.

## Before you start

For anything beyond a small fix, open an issue first to talk through the
approach. This avoids spending time on a PR that doesn't fit the current
architecture, especially around the reconciler, the agent transport, or
the database schema, all of which have deliberate design constraints
that aren't always obvious from the code alone.

For quick questions before opening an issue, ask in the `#levelrail`
forum on the [GLINR Discord](https://discord.gg/Ar5pcaZB99).

## Before you open a PR

- Features and larger changes start with an issue. Agree on the approach
  there before you write code.
- Bug fixes include a test that fails without the change.
- PR titles and commits use `<type>: <description>`, for example
  `fix: keep rollback targets out of image gc`.
- Small docs fixes (typos, broken links, one unclear sentence) need no
  issue. Open the PR directly.
- New to the codebase? Look for issues labeled
  [`good first issue`](https://github.com/glincker/levelrail/labels/good%20first%20issue)
  or [`help wanted`](https://github.com/glincker/levelrail/labels/help%20wanted).

- Run `scripts/preflight.sh` before you push. It picks the repo-wide guards
  that match your changed files (CLI tree, template logos, generated files,
  fan-in, execgate, locales, docs, dashes). Agent briefs should include this
  step. See [Which guard catches what](../docs/contributing-guards.md).

## Contributor terms

By opening a pull request you confirm that you wrote the change or have the
right to submit it, and you agree to the [contributor terms](../CLA.md): your
contribution is licensed under the Apache License 2.0, and you also grant
GLINR Studios the right to relicense it in future releases. You keep your
copyright. If you cannot agree to this, say so in the PR before it is reviewed.

## Branches and commits

- Branch names: `type/short-description`, e.g. `fix/rollback-image-gc`
  or `feat/agent-reconnect-backoff`.
- Commit messages follow conventional commits: `type: description`, for
  example `fix: prevent image gc from pruning rollback targets`. The
  commit-msg hook enforces the allowed types: `feat`, `fix`, `perf`,
  `refactor`, `docs`, `test`, `chore`, `ci`, `security`. Use `security`
  for a fix whose primary purpose is closing a vulnerability, so it gets
  its own changelog section instead of blending into Bug Fixes.
- No em dashes or en dashes in commit messages or code comments. Use
  commas, periods, or parentheses instead.
- Keep each PR to one logical change. Do not mix a refactor with a
  feature, or bundle unrelated fixes into the same PR. Smaller PRs get
  reviewed faster and are easier to revert if something's wrong.
- State what the PR does not do. If it's a partial implementation
  (e.g. it lays the groundwork but doesn't wire up the UI yet), say so
  explicitly in the description.
- Opening a PR shows the default template. For a type-specific one
  (feature, fix, refactor, docs), append `?template=feature.md` (or
  `fix.md`, `refactor.md`, `docs.md`) to the compare/PR URL.

## Fast dev loop

Iterate on the smallest thing that proves the change, and let CI be the
backstop instead of running it all by hand.

1. **While coding**: test only what you touched, not the whole tree.
   `scripts/test-slice.sh` is the default: it runs only the tests in changed
   test files and the test file matching each changed source file
   (`--list` shows the plan). `scripts/affected-tests.sh` is the wider option:
   changed packages plus their dependents.
   Web: `cd web && npx tsc -b && npx vitest run --changed`.
   `scripts/check-local.sh` mirrors the CI lanes for your changed files and
   prints one PASS, FAIL or SKIP line per lane (lint, Go tests, web typecheck
   and vitest, guards). `--fast` skips lint and typecheck. It tells you how to
   create `web/node_modules` or `web/src/routeTree.gen.ts` when they are
   missing. The pre-commit hook lints with `LEVELRAIL_HOOK_LINT_TIMEOUT`
   (default 25m) and ends with `FAILED: <step>` naming the step to fix.
2. **Prove it works for real**: unit tests can pass on a feature that does
   not work. Boot the actual control plane from your tree and drive it with
   the CLI:

   ```
   scripts/smoke.sh -- nodes list -- attention
   ```

   It builds the binaries, starts a dev-mode server in a throwaway data
   dir (no Docker required), runs each `--` separated CLI command, and
   fails if any exits non-zero. `SMOKE_KEEP=1` leaves the server running
   for manual poking.
3. **Push**: the pre-push hook is a fast lane by default (compile
   everything, then test only the packages you edited; `internal/api` runs
   just the tests from test files you changed; no dependents, no
   `test/e2e`, no coverage gate). It takes seconds. Set
   `LEVELRAIL_PUSH_SCOPE=affected` for the slower run that includes
   dependents and the changed-line coverage gate.
4. **Do not wait on CI**: open the PR, then run
   `gh pr merge --auto --squash`. GitHub merges it when the required
   checks pass. If a check fails, fix it on the same branch; that is the
   only reason to look at CI again.

Dependents, `test/e2e`, and the coverage gate run in CI, and the full
`-race` sweep runs nightly.

## Branch cleanup

`.github/workflows/branch-cleanup.yml` deletes a pull request's branch
when the PR merges, and a weekly sweep removes branches whose PR merged
or was closed unmerged more than 30 days ago. Branches with an open PR
are never touched. A branch with no PR is deleted only when all its
commits are in `main` and its tip is older than the grace period
(`BRANCH_GRACE_DAYS`, default the stale limit); if it is idle past the limit but not in `main`
(squash merges included) it is only listed in the job summary. Keep
prefixes (`keep/`, `release/`), protected branches and `archive/` are
never deleted. Repository variables `BRANCH_STALE_DAYS` and
`BRANCH_KEEP_PREFIXES` override the defaults.

## Secret scanning

[gitleaks](https://github.com/gitleaks/gitleaks) scans for committed
secrets. The pre-commit hook scans only your staged changes (well under a
second) and is skipped with a hint if gitleaks is not installed
(`brew install gitleaks`). CI runs the same scan on every PR and push to
`main` (`.github/workflows/secret-scan.yml`). The dev-mode fixture tokens
in `test/fixtures/dev-fixtures.yml` and test fixtures are intentionally public and
allowlisted in `.gitleaks.toml`; extend that file for a genuine false
positive rather than editing real code. Never commit a real credential:
if one leaks, rotate it, since removing it from history does not
un-expose it.

## CI at a glance

A PR shows one gate that matters: **CI required**. It always runs and
passes only if every job that applies to your change passed, so docs-only
PRs are not blocked by skipped backend jobs. Under it, jobs run in parallel
and only for the areas you touched (backend, web, installer). Also on every
PR: **PR hygiene** (labels, size, description and commit rules, one job) and
the third-party review bots, which are not required. Flaky-test issues are
filed by a separate workflow after CI finishes on `main`, not on PRs.

## Which guard catches what

Several checks scan the whole tree, so a scoped test run does not reach them.
The ones you hit most often:

| You changed | Run | A failure usually means |
| --- | --- | --- |
| Non-test Go that starts a process | `go test ./test/execgate` | The file needs a reviewed entry in `test/execgate/allowlist.txt`. Docker and BuildKit are driven through their APIs and never go in the list. |
| Imports between internal packages | `scripts/check-fanin.sh` | A package passed its budget in `scripts/fanin-budget.txt`. Split the package, or raise the entry with a reason in the PR. |
| API routes, templates, docs pages | `scripts/code-gen-check.sh` | A generated file is stale. Run the generator and commit the output. |
| Docs | `bash scripts/docs-check.sh --links-only` and `scripts/check-dashes.sh` | A broken relative link, or an em or en dash. |
| CLI flags or verbs | `go test ./cmd/levelrail-cli` | Help text, `--json` or completion drifted from the code. |
| Web strings | `scripts/check-i18n.sh <file>` | Literal JSX text. Use `t()` with a key in `web/src/locales/en`. |

The full table, with the fix for each guard, the git hook flags such as
`LEVELRAIL_PUSH_BACKGROUND`, and the gate scripts, is in
[docs/contributing-guards.md](../docs/contributing-guards.md).

## Running tests

```
go test ./...
```

Table-driven tests are expected for pure logic. Reconcilers need a test
against a fake Docker client covering at least one failure case, since a
reconciler that only handles the happy path isn't done. `/internal` is
held to a 70% coverage floor in CI; new code shouldn't lower it even if
the overall number still passes.

Frontend tests live alongside components in `web/`; see `web/README.md`
for how to run them.

To find which tests in a package are actually slow, run
`scripts/go-test-slowest.sh <package>...` (`-t <threshold>` to change the
cutoff, default `500ms`). It wraps gotestsum's `--jsonfile` plus
`tool slowest` so that two-step doesn't need hand-assembling every time.

## Flaky tests

CI reruns a failed Go test at most twice (`scripts/ci-go-test.sh`, via
gotestsum) and a failed vitest test at most twice (CI only). A retry is
not a pass: every test that needed one is listed under "Passed only on
retry" or "Flaky Tests" in the job summary, gets a warning annotation,
and on `main` and in the nightly run opens or updates a GitHub issue
labeled `flaky-test`. A test that fails every attempt still fails the
build. Reruns stop entirely when more than 5 tests fail, since that is a
real breakage, and never happen after a data race.

When a test flakes:

1. Fix it if you can. Most flakes are timing: wait on a condition
   (`findBy*`, `waitFor`, a readiness probe, a polled status with a
   deadline) instead of sleeping, and use fake timers instead of real
   ones.
2. If it blocks unrelated work and can't be fixed quickly, quarantine
   it: add a line to `.github/flaky-tests.txt` with its package, test
   name, an open issue URL, and today's date. Quarantined tests are
   skipped in the required lanes and run in a non-blocking lane instead.
3. A quarantined test must be fixed or deleted within 14 days. Overdue
   entries warn on every PR and fail the nightly quarantine job.

The nightly run (`nightly.yml`) also runs everything with `-race` and
`-shuffle=on` to expose order dependence, and repeats the packages with
a flake history (`FLAKE_SWEEP_PACKAGES`) with `-count=3` and no reruns.
To reproduce a shuffled failure, take the `-test.shuffle <seed>` line
from the lane's `events.json` (in its `test-results-*` artifact) and run
`go test -shuffle=<seed> ./internal/pkg/`.

Docker-backed packages (any `*_live_test.go`, `test/e2e`) run in their
own CI job with `-p 2`, so live containers don't compete for the
runner's memory with each other and with the rest of the suite.

## Running the linter

```
golangci-lint run
```

To scope it to one package while iterating:

```
golangci-lint run ./internal/store/...
```

The linter set is deliberately small and fixed (errcheck, govet,
staticcheck, gosec, revive, ineffassign, unparam), configured in
`.golangci.yml`. Don't add linters to that config in a feature PR; raise
it separately if you think the set should change.

## Code style

- Max 500 lines per file (Go) or per component (frontend). Split into
  smaller units rather than growing a file past that.
- No `interface{}` or `any` in exported Go signatures without a comment
  explaining why. Same spirit on the frontend: TypeScript strict mode,
  no `any`.
- Wrap errors with context at every package boundary. Don't return a
  bare `err` across a boundary the caller can't diagnose from.
- Every blocking call takes a `context.Context` and respects
  cancellation.
- Structured logging via `log/slog`. Any log line describing a resource
  includes its ID.
- No `Thread.sleep()`-equivalent busy-waiting in production code paths;
  use proper scheduling or event-driven signaling instead.
- On the frontend: no data fetching inside component bodies, route
  loaders prime the query cache and components read from it. Any list
  that can exceed 50 items is virtualized.
- Icons: frontend code uses `@thesvg/ui-react`, in the glass look (the
  `*GlassIcon` exports). `scripts/check-icon-rules.sh` and pre-commit reject
  imports from any other icon library (ADR 053).

## Adding a service template

To list a product or app in the marketplace catalog, follow [Add a template](https://docs.levelrail.com/add-a-template): two files under `internal/catalog/manifests/<id>/`, checked locally with `scripts/template-lint.sh <id>`.

The hand-written `internal/catalog/templates_*.go` entries and the `internal/catalog/contrib/*.yaml` files are frozen. Do not add to them; a test fails if a new contrib file appears.

The template PR workflow pulls and boots the image for each changed template, scans it, and uploads the result as an artifact. Say in your PR description that you ran it locally with the volumes mounted, since a review cannot see that. Pin a specific image tag, never `latest`. A recorded passing smoke run for the pinned image earns the **Verified** label, with the tested architectures shown.

See "Branches and commits" and "Code style" above for comment and commit conventions.

## Writing migrations

Migrations are forward-only SQL files in `internal/store/migrations/`, named `NNNN_description.sql`. Three checks in `internal/store` (`migrations_lint_test.go`, `migrations_drift_test.go`) run in `-short` and fail the build on the mistakes below.

- **Version numbers.** Numbers are spaced in steps of 10 and parallel authors reserve a block of ten per branch (for example 2380 to 2389) in the dispatch or PR description before writing. Re-check the newest number on the integration branch right before pushing. Versions must be unique and strictly increasing in filename order, padded to four digits.
- **Never edit a shipped migration.** Fix a bad one with a new migration. Editing is only fine for a file that has not left your branch.
- **Header comment.** Every new file starts with one comment line saying why it exists.
- **Rebuilding a table** (`CREATE TABLE x_new`, copy, `DROP TABLE x`, `RENAME`) copies every row under a write lock. Prefer `ALTER TABLE ... ADD COLUMN`. When a rebuild is unavoidable, copy the column list from the current schema (`PRAGMA table_info`), not from an older migration, because the drift test fails when a column disappears. Rebuilding a table listed in `unboundedTables` (audit log, deploy history, usage, events and similar) needs the line `-- migrate: large-table-rebuild-reviewed: <why this is safe>` in the file.
- **Intentional drops.** Dropping a column or table needs `-- migrate: drops <table>.<column>` (or `<table>.*`) in the file, otherwise the drift test reports a silent loss.
- **No CHECK lists for extensible enums.** Provider names, engine names and similar lists that grow live in a Go allowlist (see `store.IsOAuthProvider`), validated by the store and the API. A CHECK list forces a table rebuild for every new value.
- **Testing an upgrade.** `cmd/levelrail/upgrade_matrix_test.go` seeds a database at an older schema with `WithMigrationCeiling`, upgrades it to head and asserts no rows are lost. Add a seed there when your migration transforms existing data. Run the full drift sweep once with `go test ./internal/store -run MigrationDrift` (without `-short`).

## Definition of done

For maintainers and agents, before a branch is squash-merged into the release branch:

- An Accepted ADR exists for any new subsystem.
- The feature sits behind an experimental flag until a real-host run is recorded in `docs/feature-status.md`.
- `scripts/pre-integrate.sh` passes (add `--web` for dashboard changes).
- New migration numbers come from `scripts/next-migration.sh`.
- Generated files are regenerated (`scripts/code-gen-check.sh` is clean).
- Docs and the CLI help are updated in the same change.

## Architecture decision records

Significant architectural choices are recorded as ADRs under `/adr`, one
per decision, numbered sequentially, including the alternatives that
were considered and why they were rejected. If your change reverses or
meaningfully extends a prior architectural decision, add a new ADR
rather than editing history in place, and reference the one it
supersedes.

## Reporting bugs and requesting features

Use the issue templates. For security issues, see
[SECURITY.md](SECURITY.md) instead of opening a public issue.

Questions and help belong in [GitHub Discussions](https://github.com/glincker/levelrail/discussions)
or the [docs](https://docs.levelrail.com).

## Labels

Most labels are automatic. The full list lives in `.github/labels.yml`,
thresholds in `.github/label-policy.env`.

| Family | Who sets it | Meaning |
| --- | --- | --- |
| `type/*` | Branch name | feature, fix, perf, refactor, docs, test, chore, security |
| `area/*` | Changed paths | Only when 3 or more files in one area change, and never on release PRs or PRs over 200 files |
| `size/*` | Diff size | xs to xl, generated files and lockfiles are not counted, release PRs are always xl |
| `state/*` | glinr-bot | Where the PR is: needs-author, needs-review, ready, blocked |
| `priority/*` | Maintainer | critical, high, medium, low |
| status (`needs-triage`, `needs-repro`, `needs-design`, `blocked`, `epic`) | Maintainer | Issue and PR handling |
| `breaking-change`, `highlight`, `allow-minor-release`, `ci:live`, `proof` | Maintainer | Release notes and CI switches |
| `hold`, `do-not-merge`, `wip` | Anyone | Block the bot from marking a PR ready |

