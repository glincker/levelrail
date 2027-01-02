import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { LogEntry } from '../types/logs'
import type { CreateAlertRuleRequest } from '../types/alerts'
import { alertRuleKeys, createAlertRule } from './alerts'
import { useApiMutation } from './useApiMutation'

export interface AllLogEntry extends LogEntry {
  app: string
  source: 'app' | 'node' | 'hub' | 'syslog'
}

export interface AllLogSearchResponse {
  entries: AllLogEntry[]
  total: number
  apps_searched: number
  apps_skipped: number
  truncated: boolean
}

export interface AllLogSearchParams {
  q: string
  level: string
  sources: string[]
  fromIso: string
  toIso: string
  apps?: string[]
}

export type LogExportFormat = 'csv' | 'ndjson' | 'text'

function searchParams(p: AllLogSearchParams): URLSearchParams {
  const qs = new URLSearchParams({ from: p.fromIso, to: p.toIso })
  if (p.q) qs.set('q', p.q)
  if (p.level) qs.set('level', p.level)
  for (const src of p.sources) qs.append('source', src)
  for (const app of p.apps ?? []) qs.append('app', app)
  return qs
}

export interface LogExportFile {
  blob: Blob
  filename: string
  truncated: boolean
  appsSkipped: number
}

export async function fetchLogExport(
  p: AllLogSearchParams,
  format: LogExportFormat,
): Promise<LogExportFile> {
  const qs = searchParams(p)
  qs.set('format', format)
  const res = await fetch(`/api/v1/logs/search/export?${qs.toString()}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export logs failed: ${res.status}`),
    )
  }
  const name = /filename="([^"]+)"/.exec(
    res.headers.get('Content-Disposition') ?? '',
  )?.[1]
  return {
    blob: await res.blob(),
    filename: name ?? `log-search.${format === 'text' ? 'txt' : format}`,
    truncated: res.headers.get('X-Log-Export-Truncated') === 'true',
    appsSkipped: Number(res.headers.get('X-Log-Export-Apps-Skipped') ?? 0),
  }
}

export function useLogExport() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [],
    fn: ({
      params,
      format,
    }: {
      params: AllLogSearchParams
      format: LogExportFormat
    }) => fetchLogExport(params, format),
  })
}

export interface AlertAcrossResult {
  created: string[]
  failed: { app: string; message: string }[]
}

// Rules belong to one app, so the same rule is created on each; a failure
// does not undo the others and is reported per app.
export function useCreateAlertRuleAcross() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: (_vars, out) =>
      out.created.map((app) => alertRuleKeys.list(app)),
    fn: async ({
      apps,
      req,
    }: {
      apps: string[]
      req: CreateAlertRuleRequest
    }) => {
      const out: AlertAcrossResult = { created: [], failed: [] }
      for (const app of apps) {
        try {
          await createAlertRule(app, req)
          out.created.push(app)
        } catch (err) {
          out.failed.push({
            app,
            message: err instanceof Error ? err.message : String(err),
          })
        }
      }
      return out
    },
  })
}

export async function fetchAllLogs(
  p: AllLogSearchParams,
  signal?: AbortSignal,
): Promise<AllLogSearchResponse> {
  return apiRequest<AllLogSearchResponse>(
    `/api/v1/logs/search?${searchParams(p).toString()}`,
    { fallbackMessage: 'search logs failed', signal },
  )
}

export function useAllLogSearch(p: AllLogSearchParams | null) {
  return useQuery({
    queryKey: ['logs', 'search-all', p],
    queryFn: ({ signal }) => fetchAllLogs(p as AllLogSearchParams, signal),
    enabled: p !== null,
    // A fleet-wide scan of a fixed window: tab focus must not rerun it or reshuffle results.
    refetchOnWindowFocus: false,
  })
}

export interface LogVolumeBucket {
  start: string
  total: number
  levels: Record<string, number>
}

export interface LogVolumeResponse {
  from: string
  to: string
  bucket_seconds: number
  total: number
  buckets: LogVolumeBucket[]
}

export function useLogVolume(p: AllLogSearchParams) {
  return useQuery({
    queryKey: ['logs', 'volume', p],
    queryFn: ({ signal }) =>
      apiRequest<LogVolumeResponse>(
        `/api/v1/logs/volume?${searchParams(p).toString()}`,
        { fallbackMessage: 'load log volume failed', signal },
      ),
    refetchOnWindowFocus: false,
  })
}

// ref: 8a694cd153c5
