// /api/v1/apps/{name}/wake-ahead (internal/api/app_wake_ahead.go): a report on
// repeating visit times and the record of early wakes.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'
import { isHiddenLoadError, shouldRetryQuery } from '../lib/apiError'

export interface WakeAheadWindow {
  repeat: 'daily' | 'weekly'
  wake_at: string
  start: string
  end: string
  hits: number
  periods: number
}

export interface WakeAheadProof {
  hits: number
  misses: number
  cold_starts_avoided: number
  measured_hits: number
  wait_saved_ms?: number
}

export interface WakeAhead {
  status: 'not_enough_history' | 'no_pattern' | 'pattern'
  message: string
  timezone: string
  history_from?: string
  recorded_days: number
  needed_days: number
  visits: number
  windows: WakeAheadWindow[]
  proof?: WakeAheadProof
  fleet_proof?: WakeAheadProof
}

export function wakeAheadQueryOptions(appName: string) {
  return queryOptions({
    queryKey: [...appKeys.detail(appName), 'wake-ahead'] as const,
    queryFn: ({ signal }) =>
      apiRequest<WakeAhead>(
        `/api/v1/apps/${encodeURIComponent(appName)}/wake-ahead`,
        { fallbackMessage: 'fetch wake-ahead report failed', signal },
      ),
    staleTime: 5 * 60_000,
    retry: (count, error) =>
      !isHiddenLoadError(error) && shouldRetryQuery(count, error),
  })
}

export function useWakeAhead(appName: string) {
  return useQuery(wakeAheadQueryOptions(appName))
}

// ref: 3b580571a484
