// GET /api/v1/drift: saved changes not yet live and proxy routes that differ.

import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'

export interface DriftFix {
  method: 'POST'
  path: string
}

export interface DriftFinding {
  id: string
  class: 'runtime' | 'route' | 'unknown'
  kind: 'app' | 'domain'
  resource: string
  app?: string
  reason:
    | 'env_pending'
    | 'secret_pending'
    | 'config_pending'
    | 'route_missing'
    | 'route_stale'
    | 'route_error'
    | 'check_failed'
  keys?: string[]
  detail?: string
  fix?: DriftFix
}

export interface DriftReport {
  findings: DriftFinding[]
  apps_checked: number
  routes_checked: number
}

export const driftQueryOptions = queryOptions({
  queryKey: ['drift'] as const,
  queryFn: ({ signal }): Promise<DriftReport> =>
    apiRequest<DriftReport>('/api/v1/drift', {
      fallbackMessage: 'fetch drift failed',
      signal,
    }),
  // A fix applies after the POST returns, so listed rows are re-checked until they clear.
  refetchInterval: (query) =>
    query.state.data?.findings.length ? pollMs('active') : false,
})

export function useFixDrift() {
  return useApiMutation({
    fn: (fix: DriftFix) =>
      apiRequest<unknown>(fix.path, {
        method: fix.method,
        fallbackMessage: 'fix drift failed',
      }),
    invalidate: [['drift']],
    invalidateOnError: [['drift']],
  })
}

// ref: 58deb5595844
