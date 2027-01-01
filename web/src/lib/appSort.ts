import type { AppListEntry, AppStatusSummary } from '../types/appDetail'
import { sortRows, type TableSort } from './tableSort'

export type AppSortKey = 'name' | 'status' | 'deployed' | 'memory'

export type AppSort = TableSort<AppSortKey>

// Ascending puts the rows that need attention first.
export const STATUS_RANK: Record<AppStatusSummary['variant'], number> = {
  destructive: 0,
  muted: 1,
  success: 2,
}

export function sortApps(
  apps: readonly AppListEntry[],
  sort: AppSort | null,
  lastDeployByName: ReadonlyMap<string, string>,
  memoryByName: ReadonlyMap<string, number> = new Map(),
): readonly AppListEntry[] {
  if (!sort) return apps
  return sortRows(apps, sort.dir, (app) => {
    if (sort.key === 'name') return app.name
    if (sort.key === 'status') return STATUS_RANK[app.status.variant]
    if (sort.key === 'memory') return memoryByName.get(app.name)
    const at = Date.parse(lastDeployByName.get(app.name) ?? '')
    return Number.isNaN(at) ? undefined : at
  })
}
