// /api/v1/apps/{name}/access (internal/api/access_log.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { AccessRecord } from '../types/edgeAccess'
import { pollMs } from '@/lib/pollTier'

export interface EdgeAccessFilters {
  minMs: number
  errorsOnly: boolean
  path: string
}

export const edgeAccessKeys = {
  list: (app: string, f: EdgeAccessFilters) => ['edge-access', app, f] as const,
}

export function edgeAccessQueryOptions(app: string, f: EdgeAccessFilters) {
  return queryOptions({
    queryKey: edgeAccessKeys.list(app, f),
    refetchInterval: pollMs('live'),
    queryFn: async ({ signal }) => {
      const q = new URLSearchParams()
      if (f.minMs > 0) q.set('min_ms', String(f.minMs))
      if (f.errorsOnly) q.set('min_status', '500')
      if (f.path !== '') q.set('path', f.path)
      q.set('limit', '200')
      return (
        (await apiRequest<AccessRecord[] | null>(
          `/api/v1/apps/${encodeURIComponent(app)}/access?${q.toString()}`,
          { fallbackMessage: 'list requests failed', signal },
        )) ?? []
      )
    },
  })
}

export function useEdgeAccess(app: string, f: EdgeAccessFilters) {
  return useQuery(edgeAccessQueryOptions(app, f))
}
