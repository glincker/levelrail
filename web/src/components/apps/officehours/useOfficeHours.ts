import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../../lib/apiError'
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

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export function useOfficeHours(name: string, action: ScheduleAction) {
  return useQuery({
    queryKey: keyFor(name, action),
    retry: false,
    queryFn: async (): Promise<RestartScheduleResource> => {
      const res = await fetch(url(name, action))
      if (!res.ok) return fail(res, 'fetch schedule')
      return (await res.json()) as RestartScheduleResource
    },
  })
}

export function useSetOfficeHours(name: string, action: ScheduleAction) {
  return useApiMutation<void, { schedule: string; timezone: string }>({
    meta: { errorToast: false },
    fn: async (body) => {
      const res = await fetch(url(name, action).split('?')[0] ?? '', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...body, action }),
      })
      if (!res.ok) return fail(res, 'save schedule')
    },
    invalidate: [keyFor(name, action)],
  })
}

export function useClearOfficeHours(name: string, action: ScheduleAction) {
  return useApiMutation<void>({
    meta: { errorToast: false },
    fn: async () => {
      const res = await fetch(url(name, action), { method: 'DELETE' })
      if (!res.ok) return fail(res, 'clear schedule')
    },
    invalidate: [keyFor(name, action)],
  })
}

// ref: d2aee8c12016
