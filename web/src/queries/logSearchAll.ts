import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { LogEntry } from '../types/logs'

export interface AllLogEntry extends LogEntry {
  app: string
  source: 'app' | 'node' | 'hub'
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
}

export async function fetchAllLogs(
  p: AllLogSearchParams,
): Promise<AllLogSearchResponse> {
  const qs = new URLSearchParams({ from: p.fromIso, to: p.toIso })
  if (p.q) qs.set('q', p.q)
  if (p.level) qs.set('level', p.level)
  for (const src of p.sources) qs.append('source', src)
  const res = await fetch(`/api/v1/logs/search?${qs.toString()}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `search logs failed: ${res.status}`),
    )
  }
  return (await res.json()) as AllLogSearchResponse
}

export function useAllLogSearch(p: AllLogSearchParams | null) {
  return useQuery({
    queryKey: ['logs', 'search-all', p],
    queryFn: () => fetchAllLogs(p as AllLogSearchParams),
    enabled: p !== null,
  })
}

// ref: 8a694cd153c5
