---
title: "CLI output formats"
description: "Choose a format for any levelrail-cli list or get command with --output, and filter results with --query using jsonpath or JMESPath."
"og:url": "https://docs.levelrail.com/cli-output"
---

Every command that returns data takes `--output` (or `-o`) and `--query`.

| Value | What you get |
| --- | --- |
| `table` | The command's own table (default). |
| `wide` | Like `table`, with every column where the command has a short table (`apps deploys list`). With `--query` it prints every column. |
| `json` | Indented JSON. `--json` is shorthand. |
| `yaml` | The same value as YAML. |
| `text` | Tab separated values, no header, for awk or cut. |
| `name` | One name (or id, or slug) per line. |
| `custom-columns=NAME:.name,STATUS:.status` | A table with the headers and paths you choose. A missing value prints `<none>`. |
| `jsonpath={.items[*].name}` | A kubectl style template. |

`--query` takes a JMESPath expression and runs first; the format then renders the projected value.

## Deploy history columns

`apps deploys list` prints a short table: `ID`, `STATUS`, `TRIGGER`, `BRANCH`, `AGE` and `ERROR` (one line, cut to fit). `-o wide` adds the image, digest, source, rollout, reason, framework, author and the start and finish times, and keeps the whole error.

## Colour and status marks

On a terminal, list tables such as `apps list` and `apps deploys list` colour the state column and put a mark before the word: `●` ok, `▲` warning, `✗` failed, `○` idle (`+`, `!`, `x` and `-` where Unicode is not available). The word always says the state. Marks and colour are off for pipes, `--json`, `--no-color`, `NO_COLOR` and CI.

## jsonpath and JMESPath

The jsonpath support is a small subset: `.key`, `[n]`, `[*]`, quoted literals such as `{"\n"}`, and `{range PATH}...{end}`. Filters and recursive descent are not supported; use `--query` for those.

| Goal | jsonpath | JMESPath (`--query`) |
| --- | --- | --- |
| All names | `{.[*].name}` | `[].name` |
| First item | `{.[0]}` | `[0]` |
| Nested field | `{.status.phase}` | `status.phase` |
| One line per item | `{range .[*]}{.name}{"\n"}{end}` | `[].name` with `-o text` |
| Filter | not supported | `[?status=='running'].name` |

Multiple jsonpath matches are joined by a space. Objects and arrays print as compact JSON.

## Related pages

- [CLI reference](/cli-reference) lists every command and flag.
- [Deploy from the CLI](/deploy-from-cli) shows output formats in a script.
- [CLI console](/cli-console) is the interactive prompt.
