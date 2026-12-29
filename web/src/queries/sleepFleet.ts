// GET /api/v1/sleep (internal/api/app_sleep_fleet.go): apps with sleep when
// idle on, how many are asleep now, and the memory limits they are not using.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { WakeTiming } from './appSleep'
import { useEnvironmentScope } from '../lib/environmentScope'
import { currentScope, scopeKey, scopeUrl } from '../lib/scopeQuery'
import { pollMs } from '@/lib/pollTier'

export interface SleepFleetApp {
  name: string
  idle_minutes: number
  sleeping: boolean
  memory_limit_bytes: number
  since?: string
  // Null while awake or when no sample preceded the sleep.
  measured_memory_bytes: number | null
  wake_timing: WakeTiming
}

export interface SleepFleet {
  enabled: number
  sleeping: number
  reclaimed_bytes: number
  // Null when the sleep history could not be read.
  asleep_seconds_7d?: number | null
  apps: SleepFleetApp[]
}

export const sleepFleetKey = ['sleep-fleet'] as const

export function sleepFleetQueryOptions() {
  const scope = currentScope()
  return queryOptions({
    queryKey: [...sleepFleetKey, ...scopeKey(scope)] as const,
    queryFn: async ({ signal }): Promise<SleepFleet> => {
      return apiRequest<SleepFleet>(scopeUrl('/api/v1/sleep', scope), {
        fallbackMessage: 'fetch sleep fleet failed',
        signal,
      })
    },
    refetchInterval: pollMs('steady'),
  })
}

export function useSleepFleet() {
  useEnvironmentScope()
  return useQuery(sleepFleetQueryOptions())
}
