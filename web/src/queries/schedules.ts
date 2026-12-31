// GET /api/v1/schedules (internal/api/schedule_overview.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type ScheduleKind =
  | 'backup'
  | 'task'
  | 'restart'
  | 'deploy'
  | 'sleep'
  | 'wake'
  | 'maintenance'
  | 'pipeline'
  | 'sql'

export interface ScheduleEntry {
  kind: ScheduleKind
  resource_type: string
  targets: string[]
  label?: string
  at: string
  ends_at?: string
  timezone?: string
  // Set only on rows the viewer may run now.
  run_path?: string
}

export interface ScheduleOverview {
  from: string
  to: string
  days: number
  items: ScheduleEntry[]
  truncated: boolean
}

export function useScheduleOverview() {
  return useQuery({
    queryKey: ['schedule-overview'] as const,
    queryFn: ({ signal }) =>
      apiRequest<ScheduleOverview>('/api/v1/schedules', {
        fallbackMessage: 'fetch schedules failed',
        signal,
      }),
  })
}

// ref: 67e417217981

export function useRunScheduleNow(path: string) {
  return useApiMutation<void, void>({
    meta: { errorToast: false },
    fn: async () => {
      await apiRequest<unknown>(path, {
        method: 'POST',
        fallbackMessage: 'run schedule failed',
      })
    },
    invalidate: [],
  })
}
