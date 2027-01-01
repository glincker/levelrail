import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../../lib/apiRequest'
import { useApiMutation } from '../../../queries/useApiMutation'

export type ScheduleAction = 'start' | 'stop' | 'restart'

export interface RestartSchedule {
  app_name: string
  action: ScheduleAction
  schedule: string
  timezone: string
  next_run_at: string
}

export interface RestartScheduleResource {
  app: string
  schedule?: RestartSchedule
  min_interval: string
}

const keyFor = (name: string, action: ScheduleAction) =>
  ['app-restart-schedule', name, action] as const

function url(name: string, action: ScheduleAction): string {
  return `/api/v1/apps/${encodeURIComponent(name)}/restart-schedule?action=${action}`
}

const request = <T>(
  url: string,
  what: string,
  options?: { method?: string; body?: unknown },
) => apiRequest<T>(url, { ...options, fallbackMessage: `${what} failed` })

export function useOfficeHours(name: string, action: ScheduleAction) {
  return useQuery({
    queryKey: keyFor(name, action),
    retry: false,
    queryFn: () =>
      request<RestartScheduleResource>(url(name, action), 'fetch schedule'),
  })
}

export function useSetOfficeHours(name: string, action: ScheduleAction) {
  return useApiMutation<void, { schedule: string; timezone: string }>({
    meta: { errorToast: false },
    fn: async (body) => {
      await request(url(name, action).split('?')[0] ?? '', 'save schedule', {
        method: 'PUT',
        body: { ...body, action },
      })
    },
    invalidate: [keyFor(name, action)],
  })
}

export function useClearOfficeHours(name: string, action: ScheduleAction) {
  return useApiMutation<void>({
    meta: { errorToast: false },
    fn: async () => {
      await request(url(name, action), 'clear schedule', { method: 'DELETE' })
    },
    invalidate: [keyFor(name, action)],
  })
}

// ref: d2aee8c12016
