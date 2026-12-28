import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface CalendarEvent {
  id: string
  kind: 'release' | 'scheduled' | 'freeze'
  title: string
  app: string
  status: string
  start: string
  end: string
}

export interface DeployCalendar {
  events: CalendarEvent[]
  truncated: boolean
}

const calendarKey = ['deployments', 'calendar'] as const

async function send<T>(url: string, what: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useDeployCalendar(from: string, to: string) {
  return useQuery({
    queryKey: [...calendarKey, from, to],
    queryFn: () =>
      send<DeployCalendar>(
        `/api/v1/deployments/calendar?${new URLSearchParams({ from, to }).toString()}`,
        'load deploy calendar',
      ),
  })
}

export function useScheduleFromCalendar() {
  const queryClient = useQueryClient()
  return useMutation<
    unknown,
    ApiError,
    { app: string; run_at: string; image?: string; ref?: string }
  >({
    mutationFn: ({ app, ...body }) =>
      send(
        `/api/v1/apps/${encodeURIComponent(app)}/scheduled-deploys`,
        'schedule deploy',
        {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'Idempotency-Key': crypto.randomUUID(),
          },
          body: JSON.stringify(body),
        },
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: calendarKey }),
  })
}

export function useCreateCalendarFeed() {
  return useMutation<{ url: string }, ApiError, void>({
    mutationFn: () =>
      send<{ url: string }>('/api/v1/calendar-feed', 'create calendar link', {
        method: 'POST',
      }),
  })
}
