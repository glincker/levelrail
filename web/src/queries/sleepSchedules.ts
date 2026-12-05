// GET/POST /api/v1/sleep/schedules and DELETE /{id} (internal/api/sleep_schedules.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface SleepSchedule {
  id: string
  name: string
  timezone: string
  sleep_cron?: string
  wake_cron?: string
  apps?: string[]
  databases?: string[]
  enabled: boolean
  next_sleep?: string
  next_wake?: string
  last_run_at?: string
  last_result?: string
}

export type NewSleepSchedule = Pick<
  SleepSchedule,
  | 'name'
  | 'timezone'
  | 'sleep_cron'
  | 'wake_cron'
  | 'apps'
  | 'databases'
  | 'enabled'
>

export const sleepScheduleKey = ['sleep-schedules'] as const

const BASE = '/api/v1/sleep/schedules'

export function useSleepSchedules(enabled: boolean) {
  return useQuery({
    queryKey: sleepScheduleKey,
    queryFn: () =>
      apiRequest<SleepSchedule[]>(BASE, {
        fallbackMessage: 'fetch sleep schedules failed',
      }),
    enabled,
    retry: false,
  })
}

export function useSleepScheduleActions() {
  const invalidate = [sleepScheduleKey]
  const create = useApiMutation({
    fn: (body: NewSleepSchedule) =>
      apiRequest<SleepSchedule>(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'create sleep schedule failed',
      }),
    invalidate,
  })
  const remove = useApiMutation({
    fn: (id: string) =>
      apiRequest<null>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete sleep schedule failed',
      }),
    invalidate,
  })
  return { create, remove }
}

// ref: 2ed1030b8b61
