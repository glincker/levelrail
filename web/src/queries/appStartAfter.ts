import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's startAfterResource.
export interface StartAfterEntry {
  ref: string
  kind: 'app' | 'database'
  name: string
  state?: 'ok' | 'stopped' | 'missing'
  engine?: string
}

export interface AppStartAfter {
  app: string
  start_after: StartAfterEntry[]
  timeout_seconds: number
}

const key = (app: string) => ['app-start-after', app] as const
const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/start-after`

export function useAppStartAfter(app: string) {
  return useQuery({
    queryKey: key(app),
    queryFn: ({ signal }) =>
      apiRequest<AppStartAfter>(path(app), {
        signal,
        fallbackMessage: 'fetch start order failed',
      }),
  })
}

export function useSetAppStartAfter(app: string) {
  return useApiMutation({
    fn: (refs: string[]) =>
      apiRequest<AppStartAfter>(path(app), {
        method: 'PUT',
        body: { start_after: refs },
        fallbackMessage: 'set start order failed',
      }),
    invalidate: [key(app)],
  })
}

// ref: c11daa4598a0
