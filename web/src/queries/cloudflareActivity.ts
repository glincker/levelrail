import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

// The only file that knows the activity route. Contract: GET
// /api/v1/cloudflare/activity (list, csv) and /activity/{id} (drill-down).
export const ACTIVITY_PAGE = 50
const BASE = '/api/v1/cloudflare/activity'

export const ACTIVITY_AREAS = [
  'dns',
  'tunnels',
  'protect',
  'sync',
  'cloudflare',
  'other',
] as const
export type ActivityArea = (typeof ACTIVITY_AREAS)[number]

export interface ActivityItem {
  id: string
  at: string
  area: string
  action: string
  actor: { name: string; kind: string }
  target: string
  status: 'ok' | 'failed' | 'partial'
  summary: string
  source: 'levelrail' | 'cloudflare'
}

export interface ActivitySources {
  levelrail: string
  cloudflare?: string
}

export interface ActivityPage {
  items: ActivityItem[]
  next_cursor: string
  sources: ActivitySources
}

export interface ActivityDetail {
  item: ActivityItem
  detail: Record<string, unknown>
}

export interface ActivityFilter {
  areas: ActivityArea[]
  actor: string
  since?: string
  until?: string
  localOnly?: boolean
}

export const cloudflareActivityKeys = {
  all: ['cloudflare-activity'] as const,
  list: (f: ActivityFilter) =>
    [...cloudflareActivityKeys.all, 'list', f] as const,
  detail: (id: string) =>
    [...cloudflareActivityKeys.all, 'detail', id] as const,
}

export function activityParams(
  f: ActivityFilter,
  cursor?: string,
  limit?: number,
): URLSearchParams {
  const p = new URLSearchParams()
  if (f.areas.length > 0) p.set('area', f.areas.join(','))
  const actor = f.actor.trim()
  if (actor) p.set('actor', actor)
  if (f.since) p.set('since', f.since)
  if (f.until) p.set('until', f.until)
  if (f.localOnly) p.set('source', 'local')
  if (cursor) p.set('cursor', cursor)
  if (limit) p.set('limit', String(limit))
  return p
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

async function fetchPage(
  f: ActivityFilter,
  cursor?: string,
): Promise<ActivityPage> {
  const res = await fetch(`${BASE}?${activityParams(f, cursor, ACTIVITY_PAGE)}`)
  if (!res.ok) return fail(res, 'fetch activity')
  const body = (await res.json()) as Partial<ActivityPage>
  return {
    items: body.items ?? [],
    next_cursor: body.next_cursor ?? '',
    sources: body.sources ?? { levelrail: 'ok', cloudflare: 'ok' },
  }
}

export function isActivityAbsent(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 404 || err.status === 501)
}

export function useCloudflareActivity(f: ActivityFilter) {
  return useInfiniteQuery({
    queryKey: cloudflareActivityKeys.list(f),
    initialPageParam: '',
    queryFn: ({ pageParam }) => fetchPage(f, pageParam || undefined),
    getNextPageParam: (last) => last.next_cursor || undefined,
    retry: (n, err) => !isActivityAbsent(err) && n < 2,
  })
}

export function useActivityDetail(id: string) {
  return useQuery({
    queryKey: cloudflareActivityKeys.detail(id),
    queryFn: async (): Promise<ActivityDetail> => {
      const res = await fetch(`${BASE}/${encodeURIComponent(id)}`)
      if (!res.ok) return fail(res, 'fetch activity detail')
      return (await res.json()) as ActivityDetail
    },
  })
}

export async function exportActivityCsv(
  f: ActivityFilter,
): Promise<{ blob: Blob; truncated: boolean }> {
  const p = activityParams(f)
  p.set('format', 'csv')
  const res = await fetch(`${BASE}?${p}`)
  if (!res.ok) return fail(res, 'export activity')
  return {
    blob: await res.blob(),
    truncated: res.headers.get('X-Levelrail-Truncated') === 'true',
  }
}

// ref: 69476044a2f9
