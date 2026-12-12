import type { AppListEntry } from '../types/appDetail'
import { statusBucket, type StatusBucket } from './appsListView'

// Worst first: a card names the first of these that any of its apps is in.
const SEVERITY: StatusBucket[] = [
  'failing',
  'deploying',
  'stopped',
  'asleep',
  'running',
]

export interface ProjectHealth {
  total: number
  worst: StatusBucket
  affected: number
  app: AppListEntry
}

export function projectHealth(
  apps: AppListEntry[],
  projectId: string,
): ProjectHealth | null {
  const members = apps
    .filter((a) => a.project_id === projectId)
    .sort((a, b) => a.name.localeCompare(b.name))
  for (const worst of SEVERITY) {
    const hit = members.filter((a) => statusBucket(a) === worst)
    const app = hit[0]
    if (app) {
      return { total: members.length, worst, affected: hit.length, app }
    }
  }
  return null
}

// ref: 2cbae6f9b2a3
