import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'
import { randomId } from '../lib/randomId'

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
    queryFn: ({ signal }) =>
      send<DeployCalendar>(
        `/api/v1/deployments/calendar?${new URLSearchParams({ from, to }).toString()}`,
        'load deploy calendar',
        { signal: readSignal(signal) },
      ),
  })
}

export function useScheduleFromCalendar() {
  return useApiMutation<
    unknown,
    { app: string; run_at: string; image?: string; ref?: string },
    ApiError
  >({
    fn: ({ app, ...body }) =>
      send(
        `/api/v1/apps/${encodeURIComponent(app)}/scheduled-deploys`,
        'schedule deploy',
        {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'Idempotency-Key': randomId(),
          },
          body: JSON.stringify(body),
        },
      ),
    invalidate: [calendarKey],
  })
}

export function useCreateCalendarFeed() {
  return useApiMutation<{ url: string }, void, ApiError>({
    fn: () =>
      send<{ url: string }>('/api/v1/calendar-feed', 'create calendar link', {
        method: 'POST',
      }),
    invalidate: [],
  })
}

// ref: 7bd3b6598e8c
