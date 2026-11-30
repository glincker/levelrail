# Label cleanup proposal

Nothing here runs automatically. `labels.yml` is synced with
`delete-other-labels: false`, so no label is ever deleted by CI. The owner
approves each removal and deletes by hand (`gh label delete <name>`).

A grep of workflows, scripts, docs and config found no reader for the labels
below. `release` is kept: it is now a repo label (release PR marker).

| Label | Reason |
| --- | --- |
| `announcement` | Blog tag, nothing in this repo reads it |
| `overview` | Blog tag, nothing in this repo reads it |
| `explainer` | Blog tag, nothing in this repo reads it |
| `tutorial` | Blog tag, nothing in this repo reads it |
| `comparison` | Blog tag, nothing in this repo reads it |
| `self-hosting` | Blog tag, nothing in this repo reads it |
| `deploys` | Blog tag, nothing in this repo reads it |
| `reliability` | Blog tag, nothing in this repo reads it |
| `nextjs` | Blog tag, nothing in this repo reads it |
| `rollback` | Blog tag, nothing in this repo reads it |
| `django` | Blog tag, nothing in this repo reads it |
| `python` | Blog tag, nothing in this repo reads it |
| `postgres` | Blog tag, nothing in this repo reads it |
| `grafana` | Blog tag, nothing in this repo reads it |
| `observability` | Blog tag, nothing in this repo reads it |
| `loki` | Blog tag, nothing in this repo reads it |
| `sleep` | Blog tag, nothing in this repo reads it |
| `cost` | Blog tag, nothing in this repo reads it |
| `github` | Blog tag, nothing in this repo reads it |
| `previews` | Blog tag, nothing in this repo reads it |
| `webhooks` | Blog tag, nothing in this repo reads it |
| `pages` | Blog tag, nothing in this repo reads it |
| `static-sites` | Blog tag, nothing in this repo reads it |
| `size/XXL` | Duplicate of the size scale, the scale now ends at `size/xl` |
| `surface/*` (every label) | Third taxonomy overlapping `area/*`, unused by any workflow, list with `gh label list --search surface/` |

Existing labels that are not in `labels.yml` and not listed here are left
alone. Check `gh label list --limit 200` against `labels.yml` after the sync.
