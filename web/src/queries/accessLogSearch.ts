// GET /api/v1/apps/{name}/access/search, or /api/v1/logs/access for every app
// (internal/api/access_log_search.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { AccessRecord } from '../types/edgeAccess'

export interface AccessSearchFilters {
  status: string
  method: string
  path: string
  q: string
  since: string
  cursor: string
}

export interface AccessSearchRow extends AccessRecord {
  app?: string
}

export interface AccessSearchPage {
  records: AccessSearchRow[]
  next_cursor?: string
  truncated: boolean
  from: string
  to: string
  max_rows: number
  max_window_seconds: number
}

export function accessSearchParams(f: AccessSearchFilters): URLSearchParams {
  const q = new URLSearchParams()
  if (f.status !== '') q.set('status', f.status)
  if (f.method !== '') q.set('method', f.method)
  if (f.path !== '') q.set('path', f.path)
  if (f.q !== '') q.set('q', f.q)
  if (f.since !== '') q.set('since', f.since)
  if (f.cursor !== '') q.set('cursor', f.cursor)
  return q
}

function accessSearchBase(app: string | undefined): string {
  return app
    ? `/api/v1/apps/${encodeURIComponent(app)}/access/search`
    : '/api/v1/logs/access'
}

// A file starts from the newest request, so the page cursor is left out.
export function accessExportUrl(
  app: string | undefined,
  f: AccessSearchFilters,
  format: 'csv' | 'ndjson',
): string {
  const q = accessSearchParams({ ...f, cursor: '' })
  q.set('format', format)
  return `${accessSearchBase(app)}?${q.toString()}`
}

export async function fetchAccessExport(
  url: string,
  format: 'csv' | 'ndjson',
): Promise<{ blob: Blob; filename: string; truncated: boolean }> {
  const res = await fetch(url)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export requests failed: ${res.status}`),
    )
  }
  const name = /filename="([^"]+)"/.exec(
    res.headers.get('Content-Disposition') ?? '',
  )?.[1]
  return {
    blob: await res.blob(),
    filename: name ?? `requests.${format}`,
    truncated: res.headers.get('X-Log-Export-Truncated') === 'true',
  }
}

export function accessSearchQueryOptions(
  app: string | undefined,
  f: AccessSearchFilters,
) {
  return queryOptions({
    queryKey: ['access-search', app ?? null, f] as const,
    queryFn: async ({ signal }) => {
      return apiRequest<AccessSearchPage>(
        `${accessSearchBase(app)}?${accessSearchParams(f).toString()}`,
        { fallbackMessage: 'search requests failed', signal },
      )
    },
  })
}

export function useAccessSearch(
  app: string | undefined,
  f: AccessSearchFilters,
) {
  return useQuery(accessSearchQueryOptions(app, f))
}
