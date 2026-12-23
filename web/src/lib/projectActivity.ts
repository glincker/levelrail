import type { AppChange, AppChangeKind } from '../queries/appChanges'

export type ActivityFilter = 'all' | 'deploys' | 'config'

export interface ActivityRow {
  id: string
  at: string
  app: string
  kind: AppChangeKind
  title: string
  actor: string
  detail: string
}

export interface ActivityDay {
  day: string
  rows: ActivityRow[]
}

const DEPLOY_KINDS: ReadonlySet<AppChangeKind> = new Set(['deploy', 'rollback'])

export function activityMatches(row: ActivityRow, f: ActivityFilter): boolean {
  if (f === 'all') return true
  const isDeploy = DEPLOY_KINDS.has(row.kind)
  return f === 'deploys' ? isDeploy : !isDeploy
}

// Merges per-app change lists into one newest-first list, dropping bad dates.
export function mergeActivity(
  perApp: ReadonlyArray<{ app: string; changes: AppChange[] }>,
): ActivityRow[] {
  const rows: ActivityRow[] = []
  for (const { app, changes } of perApp) {
    changes.forEach((c, i) => {
      if (Number.isNaN(new Date(c.at).getTime())) return
      rows.push({
        id: `${app}-${c.ref ?? c.kind}-${c.at}-${i}`,
        at: c.at,
        app,
        kind: c.kind,
        title: c.title,
        actor: c.actor,
        detail: [c.keys?.join(', ') ?? '', c.detail ?? '']
          .filter(Boolean)
          .join(' - '),
      })
    })
  }
  return rows.sort(
    (a, b) => new Date(b.at).getTime() - new Date(a.at).getTime(),
  )
}

function dayKey(iso: string): string {
  const d = new Date(iso)
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${d.getFullYear()}-${m}-${day}`
}

// Groups an already sorted list into consecutive local days.
export function groupByDay(rows: ActivityRow[]): ActivityDay[] {
  const out: ActivityDay[] = []
  for (const r of rows) {
    const key = dayKey(r.at)
    const last = out[out.length - 1]
    if (last && last.day === key) last.rows.push(r)
    else out.push({ day: key, rows: [r] })
  }
  return out
}

// ref: 5b99088ccb71
