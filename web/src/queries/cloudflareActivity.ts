import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { cfRequest } from './cloudflareApi'
import { useApiMutation } from './useApiMutation'
import { useRuntimeSettings } from './runtimeSettings'
import { cfCache } from './cloudflareQueryOptions'

// The only file that knows the activity route. Contract: GET
// /api/v1/cloudflare/activity (list, csv) and /activity/{id} (drill-down).
export const ACTIVITY_PAGE = 50
export const PAGE_MAX_KEY = 'cloudflare.activity_page_max'
export const SAVED_MAX_KEY = 'cloudflare.activity_saved_filters_max'
export const EXPORT_MAX_KEY = 'cloudflare.activity_export_max_rows'
export const ACTIVITY_RESULTS = ['ok', 'failed', 'partial'] as const
export type ActivityResult = (typeof ACTIVITY_RESULTS)[number]
export type ExportFormat = 'csv' | 'ndjson'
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

type RawActivityItem = Partial<ActivityItem> & {
  by?: string
  result?: ActivityItem['status']
}

// The API sends by and result only; the item keeps its actor and status shape for the views.
export function normalizeActivityItem(raw: RawActivityItem): ActivityItem {
  return {
    ...(raw as ActivityItem),
    actor: { name: raw.by ?? '', kind: raw.actor?.kind ?? '' },
    status: raw.result ?? 'ok',
  }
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
  zone?: string
  action?: string
  by?: string
  result?: ActivityResult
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

// Control characters are rejected by the API, so text filters are cleaned before sending.
export function cleanFilterText(v: string): string {
  // eslint-disable-next-line no-control-regex
  return v.replace(/[\u0000-\u001f\u007f]/g, '').trim()
}

/** True when both bounds are set and the range runs backwards (the API answers 400). */
export function isRangeInverted(f: Pick<ActivityFilter, 'since' | 'until'>) {
  if (!f.since || !f.until) return false
  return Date.parse(f.since) > Date.parse(f.until)
}

export function activityParams(
  f: ActivityFilter,
  cursor?: string,
  limit?: number,
): URLSearchParams {
  const p = new URLSearchParams()
  if (f.areas.length > 0) p.set('area', f.areas.join(','))
  const actor = cleanFilterText(f.actor)
  if (actor) p.set('actor', actor)
  if (f.zone) p.set('zone', cleanFilterText(f.zone))
  if (f.action) p.set('action', cleanFilterText(f.action))
  if (f.by && cleanFilterText(f.by)) p.set('by', cleanFilterText(f.by))
  if (f.result) p.set('result', f.result)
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
  limit: number,
  cursor?: string,
): Promise<ActivityPage> {
  const body = await apiRequest<{
    items?: RawActivityItem[]
    next_cursor?: string
    sources?: ActivitySources
  }>(`${BASE}?${activityParams(f, cursor, limit)}`, {
    fallbackMessage: 'fetch activity failed',
  })
  return {
    items: (body.items ?? []).map(normalizeActivityItem),
    next_cursor: body.next_cursor ?? '',
    sources: body.sources ?? { levelrail: 'ok', cloudflare: 'ok' },
  }
}

export function isActivityAbsent(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 404 || err.status === 501)
}

// A runtime setting value, or the fallback when it is absent or not a positive int.
export function positiveInt(value: unknown, fallback: number): number {
  const n = Number(value)
  return Number.isInteger(n) && n > 0 ? n : fallback
}

export function useActivityLimits() {
  const { data } = useRuntimeSettings([PAGE_MAX_KEY, SAVED_MAX_KEY])
  const get = (k: string) => data?.settings.find((s) => s.key === k)?.value
  return {
    pageMax: positiveInt(get(PAGE_MAX_KEY), ACTIVITY_PAGE),
    savedMax: positiveInt(get(SAVED_MAX_KEY), 0),
  }
}

export function useCloudflareActivity(
  f: ActivityFilter,
  pageMax: number = ACTIVITY_PAGE,
  enabled = true,
) {
  const limit = Math.min(ACTIVITY_PAGE, pageMax)
  return useInfiniteQuery({
    ...cfCache('short'),
    queryKey: [...cloudflareActivityKeys.list(f), limit],
    enabled,
    initialPageParam: '',
    queryFn: ({ pageParam }) => fetchPage(f, limit, pageParam || undefined),
    getNextPageParam: (last) => last.next_cursor || undefined,
    retry: (n, err) => !isActivityAbsent(err) && n < 2,
  })
}

export function useActivityDetail(id: string) {
  return useQuery({
    queryKey: cloudflareActivityKeys.detail(id),
    queryFn: async (): Promise<ActivityDetail> => {
      const body = await apiRequest<{
        item: RawActivityItem
        detail: Record<string, unknown>
      }>(`${BASE}/${encodeURIComponent(id)}`, {
        fallbackMessage: 'fetch activity detail failed',
      })
      return { ...body, item: normalizeActivityItem(body.item) }
    },
  })
}

export type TruncateReason = 'row_cap' | 'scan_cap'

function asReason(v: unknown): TruncateReason | null {
  return v === 'row_cap' || v === 'scan_cap' ? v : null
}

// Only the final non-empty row can be the marker. CSV data cells that start with the
// marker text arrive with a leading quote character, so they never match exactly.
export function findTruncation(
  text: string,
  format: ExportFormat,
): TruncateReason | null {
  const lines = text.split('\n')
  let i = lines.length - 1
  while (i >= 0 && (lines[i] ?? '').trim() === '') i--
  if (i < 0) return null
  const last = (lines[i] ?? '').replace(/\r$/, '')
  if (format === 'ndjson') {
    try {
      const row = JSON.parse(last) as { truncated?: unknown; reason?: unknown }
      return row.truncated === true ? asReason(row.reason) : null
    } catch {
      return null
    }
  }
  const m = /^(?:"# truncated"|# truncated),(row_cap|scan_cap)$/.exec(last)
  return m ? asReason(m[1]) : null
}

export async function exportActivity(
  f: ActivityFilter,
  format: ExportFormat,
): Promise<{
  blob: Blob
  truncated: boolean
  reason: TruncateReason | null
}> {
  const p = activityParams(f)
  p.set('format', format)
  const res = await fetch(`${BASE}/export?${p}`)
  if (!res.ok) return fail(res, 'export activity')
  const blob = await res.blob()
  // The marker row stays in the saved file, it is part of the export.
  const reason = findTruncation(await blob.text(), format)
  return { blob, truncated: reason !== null, reason }
}

export interface SavedFilterQuery {
  zone: string
  action: string
  by: string
  result: ActivityResult | ''
  since_days: number
}

export interface SavedFilter {
  id: string
  name: string
  query: SavedFilterQuery
}

const FILTERS = `${BASE}/filters`
export const savedFiltersKey = [...cloudflareActivityKeys.all, 'saved'] as const

export function useSavedFilters() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: savedFiltersKey,
    queryFn: async ({ signal }) => {
      const body = await cfRequest<{ items?: SavedFilter[] }>(FILTERS, {
        fallbackMessage: 'Could not load saved filters',
        signal,
      })
      return body.items ?? []
    },
    retry: false,
  })
}

export function useSaveFilter() {
  return useApiMutation({
    fn: (v: { name: string; query: SavedFilterQuery }) =>
      cfRequest<SavedFilter>(FILTERS, {
        method: 'POST',
        body: v,
        fallbackMessage: 'Could not save the filter',
      }),
    invalidate: [savedFiltersKey],
  })
}

export function useDeleteSavedFilter() {
  return useApiMutation({
    fn: (id: string) =>
      cfRequest<null>(`${FILTERS}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not delete the filter',
      }),
    invalidate: [savedFiltersKey],
  })
}

// ref: 69476044a2f9
