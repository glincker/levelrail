import { isStaged } from '../components/appImportFormat'
import type { AppImportItem } from '../queries/appImport'

export interface ImportSummary {
  created: AppImportItem[]
  failed: AppImportItem[]
  volumes: number
  envVars: number
}

// Only selected items count: unselected ones were never part of this run.
export function summarizeImport(items: AppImportItem[]): ImportSummary {
  const picked = items.filter((i) => i.selected)
  const created = picked.filter((i) => i.target && isStaged(i.state))
  const failed = picked.filter((i) => i.state === 'stage-failed')
  let volumes = 0
  let envVars = 0
  for (const it of created) {
    volumes += it.entry.volumes?.length ?? 0
    envVars += (it.entry.env?.plain ?? 0) + (it.entry.env?.secret ?? 0)
  }
  return { created, failed, volumes, envVars }
}

// Most common source project name wins; empty means the caller falls back to a dated name.
export function importGroupName(created: AppImportItem[]): string {
  const counts = new Map<string, number>()
  for (const it of created) {
    const p = it.entry.project?.trim()
    if (p) counts.set(p, (counts.get(p) ?? 0) + 1)
  }
  let best = ''
  let n = 0
  for (const [name, c] of counts)
    if (c > n) {
      best = name
      n = c
    }
  return best
}

// Groups live inside one project, so pick the project most created apps sit in.
export function dominantProjectId(
  names: string[],
  projectOf: ReadonlyMap<string, string | undefined>,
): string {
  const counts = new Map<string, number>()
  for (const n of names) {
    const id = projectOf.get(n)
    if (id) counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  let best = ''
  let n = 0
  for (const [id, c] of counts)
    if (c > n) {
      best = id
      n = c
    }
  return best
}

// Group per import run, so re-renders and revisits never create a second one.
const groupByRun = new Map<string, Promise<string>>()

export function groupOncePerRun(
  runId: string,
  create: () => Promise<string>,
): Promise<string> {
  const known = groupByRun.get(runId)
  if (known) return known
  const p = create().catch((e: unknown) => {
    groupByRun.delete(runId)
    throw e
  })
  groupByRun.set(runId, p)
  return p
}

// ref: f10ed551018d
