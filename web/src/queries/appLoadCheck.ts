// GET, POST and POST cancel of /api/v1/apps/{name}/load-check (internal/api/app_load_check.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface LoadCheckResult {
  reason: 'completed' | 'stopped_on_errors' | 'cancelled' | 'not_measured'
  sent: number
  ok: number
  client_errors: number
  redirects: number
  failed: number
  p50_ms: number
  p95_ms: number
  max_ms: number
  seconds: number
  sentence: string
}

export interface LoadCheck {
  state: 'none' | 'running' | 'finished'
  id?: string
  url?: string
  started_at?: string
  rate_per_second: number
  concurrency: number
  duration_seconds: number
  result?: LoadCheckResult
}

const POLL_MS = 1000

export const loadCheckKeys = {
  detail: (appName: string) => ['apps', appName, 'load-check'] as const,
}

const path = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/load-check`

export function useLoadCheck(appName: string) {
  return useQuery({
    queryKey: loadCheckKeys.detail(appName),
    queryFn: ({ signal }) =>
      apiRequest<LoadCheck>(path(appName), {
        signal,
        fallbackMessage: 'load the load check failed',
      }),
    refetchInterval: (query) =>
      query.state.data?.state === 'running' ? POLL_MS : false,
  })
}

export function useStartLoadCheck(appName: string) {
  return useApiMutation<LoadCheck, { domain: string; confirm: boolean }>({
    meta: { errorToast: false },
    invalidate: [loadCheckKeys.detail(appName)],
    fn: (body) =>
      apiRequest<LoadCheck>(path(appName), {
        method: 'POST',
        body,
        fallbackMessage: 'start load check failed',
      }),
  })
}

export function useCancelLoadCheck(appName: string) {
  return useApiMutation<null>({
    meta: { errorToast: false },
    invalidate: [loadCheckKeys.detail(appName)],
    invalidateOnError: [loadCheckKeys.detail(appName)],
    fn: () =>
      apiRequest<null>(`${path(appName)}/cancel`, {
        method: 'POST',
        fallbackMessage: 'cancel load check failed',
      }),
  })
}

// ref: cab1b1c53a08
