// Sleep schedule list, create, delete, patch, pause, resume and run (internal/api/sleep_schedules.go).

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

export type SleepScheduleChanges = Partial<
  Pick<
    SleepSchedule,
    'name' | 'timezone' | 'sleep_cron' | 'wake_cron' | 'apps' | 'databases'
  >
>

export type SleepRunAction = 'sleep' | 'wake'

export interface SleepScheduleRun {
  schedule: SleepSchedule
  plan: { action: string; applied: boolean }
}

const idUrl = (id: string) => `${BASE}/${encodeURIComponent(id)}`
const invalidate = [sleepScheduleKey]

export function useUpdateSleepSchedule() {
  return useApiMutation({
    fn: ({ id, changes }: { id: string; changes: SleepScheduleChanges }) =>
      apiRequest<SleepSchedule>(idUrl(id), {
        method: 'PATCH',
        body: changes,
        fallbackMessage: 'update sleep schedule failed',
      }),
    invalidate,
  })
}

export function usePauseSleepSchedule() {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<SleepSchedule>(`${idUrl(id)}/pause`, {
        method: 'POST',
        fallbackMessage: 'pause sleep schedule failed',
      }),
    invalidate,
  })
}

export function useResumeSleepSchedule() {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<SleepSchedule>(`${idUrl(id)}/resume`, {
        method: 'POST',
        fallbackMessage: 'resume sleep schedule failed',
      }),
    invalidate,
  })
}

export function useRunSleepSchedule() {
  return useApiMutation({
    fn: ({ id, action }: { id: string; action: SleepRunAction }) =>
      apiRequest<SleepScheduleRun>(`${idUrl(id)}/run`, {
        method: 'POST',
        body: { action },
        fallbackMessage: 'run sleep schedule failed',
      }),
    invalidate,
  })
}

export function useSleepScheduleActions() {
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
      apiRequest<null>(idUrl(id), {
        method: 'DELETE',
        fallbackMessage: 'delete sleep schedule failed',
      }),
    invalidate,
  })
  return { create, remove }
}

// ref: 2ed1030b8b61
