# Regenerating generated files

`scripts/regen` is the one entry point for every generated file. It reads `scripts/regen/manifest.yaml`, which lists each generator with its inputs, outputs and the exact command that fixes it.

## Run it

```sh
go run ./scripts/regen --plan                 # which generators the current diff triggers
go run ./scripts/regen --check                # list stale files with their fix command, exit 1 when stale
go run ./scripts/regen --fix                  # regenerate only the stale generators
go run ./scripts/regen --check --all          # every generator
go run ./scripts/regen --staged --plan        # selection from the staged paths
go run ./scripts/regen --only api-reference --check
```

`--changed` is the default selection: the diff against the merge base with `origin/release/v1.5.16` (override with `--base <ref>` or `REGEN_BASE`), plus staged, unstaged and untracked paths. `--paths a,b` treats a fixed list as the changed set.

`--check` never writes a tracked file. A generator with a native check flag runs it. The others run in a scratch directory that holds symlinked inputs and copied outputs, and their result is compared with the committed files. Generators that cannot be verified locally (a missing tool, a proof ledger, git history) are reported as `unverified`.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `REGEN_JOBS` | half the CPUs | Generators run in parallel |
| `REGEN_BUDGET_SECONDS` | 0 (none) | Deadline for the whole run |
| `REGEN_CACHE` | on | `off` disables the input hash cache |
| `REGEN_BASE` | `origin/release/v1.5.16` | Base ref for `--changed` |

The cache lives in the OS user cache directory under `levelrail-regen`, never in the repo. An entry is reused only when the inputs, the built generator and the current outputs all hash the same as the last clean run.

## Add a generator

1. Add an entry to `scripts/regen/manifest.yaml`: `id`, `kind: generator`, `run`, optional `check_run`, `inputs`, `outputs`.
2. List every file the generator reads under `inputs`, including Go packages compiled into it. A missing input means a missing trigger.
3. If one generator reads another's output, nothing else is needed: the order is derived from outputs matching inputs.
4. Run `go test ./scripts/regen/...`. The guard tests fail when a generated file has no owner, a `scripts/gen-*` file is unreferenced, two generators write one file, an input glob matches nothing or the graph has a cycle.

Budgets and golden fixtures that people edit by hand use `kind: human`. Gitignored output uses `kind: ignored`. A guard that verifies but cannot regenerate uses `kind: check`.
