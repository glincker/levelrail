---
title: "Regenerate generated files with scripts/regen"
description: "Run one command to see which generated files your change affects, rebuild them from the manifest, and keep the Levelrail repository and CI in sync."
---

`scripts/regen` is the one entry point for every generated file. It reads `scripts/regen/manifest.yaml`, which lists each generator with its inputs, outputs and the exact command that fixes it.

## Run it

```sh
go run ./scripts/regen --plan                 # which generators the current diff triggers
go run ./scripts/regen --check                # list stale files with their fix command, exit 1 when stale
go run ./scripts/regen --fix                  # regenerate only the stale generators
go run ./scripts/regen --check --all          # every generator
go run ./scripts/regen --staged --plan        # selection from the staged paths
go run ./scripts/regen --only api-reference --check
go run ./scripts/regen --check --all --timings  # per-generator durations, slowest first
go run ./scripts/regen --staged --fix --add   # what pre-commit runs: regenerate and stage the outputs
go run ./scripts/regen --check --generators-only  # skip the kind: check guards (go test, locales)
go run ./scripts/regen --triggered --paths a,b    # exit 0 when a path matches a generator, 1 when none
```

`scripts/regen.sh` runs the same program from a binary cached by source hash (no compile when nothing changed) and exits 70 when the tool itself does not compile. Flags take one or two dashes. Exit codes: 0 clean, 1 a generator is stale or failed, 2 regen could not run.

`--check` also runs `kind: check` guards (authz matrix, locales, Python SDK tests) as plain commands and prints `failed: <id> fix: <hint>`. `--generators-only` leaves them out; hooks and CI use it because those guards have their own jobs.

`--changed` is the default selection: the diff against the merge base with `origin/release/v1.5.16` (override with `--base <ref>` or `REGEN_BASE`), plus staged, unstaged and untracked paths. `--paths a,b` treats a fixed list as the changed set.

`--check` never writes a tracked file. A generator with a native check flag runs it. The others run in a scratch directory that holds symlinked inputs and copied outputs, and their result is compared with the committed files. Generators that cannot be verified locally (a missing tool, a proof ledger, git history) are reported as `unverified`.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `REGEN_JOBS` | half the CPUs | Generators run in parallel |
| `REGEN_BUDGET_SECONDS` | 0 (none) | Deadline for the whole run |
| `REGEN_CACHE` | on | `off` disables the input hash cache |
| `REGEN_CACHE_MAX_MB` | 16 | Cache size cap, oldest records removed first (0 keeps all) |
| `REGEN_CACHE_DIR` | OS user cache dir | Cache location override |
| `REGEN_BASE` | `origin/release/v1.5.16` | Base ref for `--changed` |

The cache lives in the OS user cache directory under `levelrail-regen`, never in the repo. An entry is reused only when the inputs, the Go toolchain (version, `go.mod`, `go.sum`) and the current outputs all hash the same as the last clean run. A record whose output hash no longer matches the files on disk is ignored.

Go generators are compiled lazily, one package at a time, and only when a check or fix actually has to run them. A fully cached `--check --all` builds nothing. Because the key hashes sources rather than the binary, every package a generator compiles in must be listed under `inputs`.

`--fix` rewrites only the stale generators, in dependency order, and names the files it rewrote. `--check` prints `stale: <file> (<id>) fix: <command>` for each stale file; generators with a native `--check` flag report all their outputs, overlay generators report the exact files that differ.

## Hooks and CI

- **pre-commit** runs `scripts/regen.sh --staged --fix --add --generators-only`. Only generators whose inputs (or whose own outputs) are staged run, and `--add` stages exactly the declared outputs of the generators that rewrote something. An output that already has unstaged edits is regenerated but left for you to stage. A commit that touches no generator input exits after a manifest match, about 0.2 s. A real stale or failed generator blocks the commit. A crash of regen itself (exit 2 or 70) prints a warning and does not block. `REGEN_PRECOMMIT=off` skips the step for one commit (pre-push and CI still check). `git commit <paths>` and `git commit -a` use a temporary index, so stage regenerated files yourself in those cases.
- **pre-push** selects the `codegen` guard in `scripts/preflight.sh` from the manifest (`regen --triggered`), so a new input glob needs no second list. The guard runs `regen --check --generators-only` over the changed paths, in the parallel group, and is never skipped for time. With `LEVELRAIL_PUSH_BACKGROUND=on` this one check still runs before the push detaches; only the test lanes detach. `LEVELRAIL_PUSH_PREFLIGHT=off` stays the emergency opt-out.
- **CI** runs `go run ./scripts/regen -check -all -generators-only` in the Build, vet job, drafts included, with `REGEN_CACHE=off`. `scripts/code-gen-check.sh` still runs on non-draft PRs as the fallback. Proto outputs are not checked in CI: they need `protoc` and its Go plugins, which the runners do not install.

Fan-in and bundle budgets stay human edits. Regen lists the files that read them (`kind: human`) under "review by hand" and never rewrites a budget.

### Rebase and merge conflicts in generated files

```sh
git rebase origin/release/v1.5.16   # stops on a conflict in a generated file
go run ./scripts/regen -resolve     # regenerate conflicted outputs, stage only those
git rebase --continue
```

`-resolve` takes our side of each conflicted declared output (to drop the markers), regenerates it from the merged inputs and `git add`s exactly those paths, reporting each. Conflicted paths that are not generated outputs are listed and never touched. It refuses to run while a conflicted file is itself an input of an affected generator (resolve that first). If a generator cannot run or stays stale, the markers are restored and the path is reported as left conflicted. Exit 0 only when no conflict remains. There is no git merge driver: a driver runs per file before the other merged inputs exist, so it cannot regenerate safely.

### Budget failures

```sh
go run ./scripts/regen -explain-budget
```

Runs `scripts/check-fanin.sh` and `scripts/check-perf-budget.sh`, then for each failing budget prints the file to edit, the budget and measured values, the checker's own largest fan-in list, and the exact line to write if the owner decides to raise it. It writes nothing. Raising a budget needs owner approval and a reason in the PR. Both checkers print a pointer to this command when they fail; their pass or fail result is unchanged.

## CLI verb list

`internal/clitree/dispatched_gen.go` is generated by `scripts/gen-clitree` from the CLI dispatch switches (`cmd/levelrail-cli`). It holds the flat set of verbs only. The nesting in `internal/clitree/tree.go` (which verb sits under which) cannot be derived from the switches, so it stays hand-written, and `TestCommandTree_MatchesDispatchSwitches` compares the two.

## Add a generator

1. Add an entry to `scripts/regen/manifest.yaml`: `id`, `kind: generator`, `run`, optional `check_run`, `inputs`, `outputs`.
2. List every file the generator reads under `inputs`, including Go packages compiled into it. A missing input means a missing trigger.
3. If one generator reads another's output, nothing else is needed: the order is derived from outputs matching inputs.
4. Run `go test ./scripts/regen/...`. The guard tests fail when a generated file has no owner, a `scripts/gen-*` file is unreferenced, two generators write one file, an input glob matches nothing or the graph has a cycle.

Budgets and golden fixtures that people edit by hand use `kind: human`. Gitignored output uses `kind: ignored`. A guard that verifies but cannot regenerate uses `kind: check`.
