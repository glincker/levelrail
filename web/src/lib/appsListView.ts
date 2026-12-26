import type { AppListEntry } from '../types/appDetail'
import type { AppListFilters } from './appViews'
import { isAsleepStatus } from './appStatus'
import { matchesText } from '@/lib/textMatch'

export type StatusBucket =
  'running' | 'deploying' | 'failing' | 'stopped' | 'asleep'
export type StatusFilter = StatusBucket | null
export type ViewMode = 'table' | 'grid'

export const STATUS_BUCKETS: StatusBucket[] = [
  'running',
  'deploying',
  'failing',
  'stopped',
  'asleep',
]

export function statusBucket(app: Pick<AppListEntry, 'status'>): StatusBucket {
  const { variant, label } = app.status
  if (isAsleepStatus(app.status)) return 'asleep'
  if (variant === 'success') return 'running'
  if (variant === 'destructive') return 'failing'
  // A staged app is idle, not in flight, so it must not pulse as deploying.
  return label === 'Stopped' || label === 'Not deployed'
    ? 'stopped'
    : 'deploying'
}

export function countBuckets(
  apps: Pick<AppListEntry, 'status'>[],
): Record<StatusBucket, number> {
  const counts: Record<StatusBucket, number> = {
    running: 0,
    deploying: 0,
    failing: 0,
    stopped: 0,
    asleep: 0,
  }
  for (const app of apps) counts[statusBucket(app)] += 1
  return counts
}

const VIEW_KEY = 'apps.viewMode.v1'

export function loadViewMode(): ViewMode {
  try {
    const stored = window.localStorage.getItem(VIEW_KEY)
    if (stored === 'table' || stored === 'grid') return stored
    // Phones start with rows: cards make a long list many screens tall.
    return window.matchMedia?.('(max-width: 639px)').matches ? 'table' : 'grid'
  } catch {
    return 'grid'
  }
}

export function storeViewMode(mode: ViewMode): void {
  try {
    window.localStorage.setItem(VIEW_KEY, mode)
  } catch {
    // View mode is a convenience only.
  }
}

export function filterApps(
  apps: AppListEntry[],
  filters: AppListFilters,
  status: StatusFilter,
): AppListEntry[] {
  return apps.filter(
    (app) =>
      (status === null || statusBucket(app) === status) &&
      matchesText(filters.query, app.name, app.image, app.description ?? '') &&
      (filters.environments.length === 0 ||
        filters.environments.includes(app.environment_name ?? '')) &&
      (filters.tags.length === 0 ||
        (app.tags ?? []).some((tag) => filters.tags.includes(tag))),
  )
}

export function parseStatusSearch(raw: unknown): StatusFilter {
  return typeof raw === 'string' && (STATUS_BUCKETS as string[]).includes(raw)
    ? (raw as StatusBucket)
    : null
}

export interface AppsSearch {
  status?: StatusBucket
  q?: string
  env?: string
  tags?: string
  labels?: string
}

function csvParam(raw: unknown): string | undefined {
  if (typeof raw !== 'string') return undefined
  const parts = [
    ...new Set(
      raw
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean),
    ),
  ]
  return parts.length > 0 ? parts.join(',') : undefined
}

function textParam(raw: unknown): string | undefined {
  return typeof raw === 'string' && raw.trim() !== '' ? raw : undefined
}

// Every Apps filter lives in the URL so links and saved views restore the whole list state.
export function parseAppsSearch(search: Record<string, unknown>): AppsSearch {
  const out: AppsSearch = {}
  const status = parseStatusSearch(search.status)
  if (status) out.status = status
  const q = textParam(search.q)
  if (q) out.q = q
  const env = csvParam(search.env)
  if (env) out.env = env
  const tags = csvParam(search.tags)
  if (tags) out.tags = tags
  const labels = textParam(search.labels)
  if (labels) out.labels = labels
  return out
}

export function appFiltersFromSearch(s: AppsSearch): AppListFilters {
  return {
    query: s.q ?? '',
    environments: s.env ? s.env.split(',') : [],
    tags: s.tags ? s.tags.split(',') : [],
  }
}

export function appsSearchFrom(
  f: AppListFilters,
  status: StatusFilter,
  labels: string,
): AppsSearch {
  return parseAppsSearch({
    status: status ?? undefined,
    q: f.query,
    env: f.environments.join(','),
    tags: f.tags.join(','),
    labels,
  })
}

const SEARCH_KEY = 'apps.search.v1'

// The last filtered view, so returning through the sidebar keeps it.
export function loadStoredSearch(): AppsSearch {
  try {
    const raw = window.localStorage.getItem(SEARCH_KEY)
    return raw
      ? parseAppsSearch(JSON.parse(raw) as Record<string, unknown>)
      : {}
  } catch {
    return {}
  }
}

export function storeSearch(search: AppsSearch): void {
  try {
    window.localStorage.setItem(SEARCH_KEY, JSON.stringify(search))
  } catch {
    // Remembering filters is a convenience only.
  }
}

export const SORT_OPTIONS = ['name', 'nameDesc', 'health', 'deployed'] as const
export type SortBy = (typeof SORT_OPTIONS)[number]
const SORT_KEY = 'apps.sortBy.v1'

export function loadSortBy(): SortBy {
  try {
    const stored = window.localStorage.getItem(SORT_KEY)
    return SORT_OPTIONS.find((o) => o === stored) ?? 'name'
  } catch {
    return 'name'
  }
}

export function storeSortBy(by: SortBy): void {
  try {
    window.localStorage.setItem(SORT_KEY, by)
  } catch {
    // Sort order is a convenience only.
  }
}

const HEALTH_ORDER: StatusBucket[] = [
  'failing',
  'deploying',
  'stopped',
  'asleep',
  'running',
]

// The server pages by name, so this orders the loaded rows only.
export function sortLoadedApps(
  apps: AppListEntry[],
  by: SortBy,
): AppListEntry[] {
  if (by === 'name') return apps
  const rank = (a: AppListEntry) => HEALTH_ORDER.indexOf(statusBucket(a))
  if (by === 'deployed') {
    // Newest first; an app never deployed has no time and sorts last.
    const at = (a: AppListEntry) =>
      Date.parse(a.summary?.last_deploy_at ?? '') || 0
    return [...apps].sort(
      (a, b) => at(b) - at(a) || a.name.localeCompare(b.name),
    )
  }
  return [...apps].sort((a, b) =>
    by === 'nameDesc'
      ? b.name.localeCompare(a.name)
      : rank(a) - rank(b) || a.name.localeCompare(b.name),
  )
}
