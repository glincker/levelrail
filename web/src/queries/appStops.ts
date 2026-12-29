// GET /api/v1/apps/{name}/stops and POST .../stops/fix (internal/api/app_stops.go).

import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface AppStopFix {
  field: 'init' | 'stop_timeout'
  from: string
  to: string
}

export interface AppStops {
  app: string
  state: 'forced' | 'clean' | 'no_data' | 'not_measured'
  stops: number
  forced: number
  last_seconds?: number
  wait_seconds?: number
  reason?:
    | 'no_handler'
    | 'init_first'
    | 'slow_handler'
    | 'shell_wrapper'
    | 'unmeasured'
    | 'unknown'
  exec_line?: string
  fix?: AppStopFix
  revision?: string
  check?: {
    status: 'checking' | 'fixed' | 'put_back' | 'kept' | 'failed'
    message: string
    seconds?: number
  }
}

export const appStopsKey = (app: string) => ['app-stops', app] as const

// Only while a check runs, so an idle page asks once.
const CHECK_REFRESH_MS = 3000

function path(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/stops`
}

export function appStopsQueryOptions(app: string) {
  return queryOptions({
    queryKey: appStopsKey(app),
    queryFn: async ({ signal }): Promise<AppStops> => {
      return apiRequest<AppStops>(path(app), {
        fallbackMessage: 'load stops failed',
        signal,
      })
    },
    refetchInterval: (query) =>
      query.state.data?.check?.status === 'checking' ? CHECK_REFRESH_MS : false,
  })
}

export type AppStopsRow = Pick<
  AppStops,
  'app' | 'state' | 'stops' | 'forced' | 'last_seconds'
>

export const allAppStopsQueryOptions = queryOptions({
  queryKey: ['app-stops-all'] as const,
  queryFn: async ({ signal }): Promise<AppStopsRow[]> => {
    return (
      (
        await apiRequest<{ items: AppStopsRow[] | null }>('/api/v1/stops', {
          fallbackMessage: 'load stops failed',
          signal,
        })
      ).items ?? []
    )
  },
})

export function useFixAppStops(app: string) {
  return useApiMutation<AppStops, AppStops, ApiError>({
    fn: async (plan) => {
      return apiRequest<AppStops>(`${path(app)}/fix`, {
        method: 'POST',
        body: {
          revision: plan.revision,
          field: plan.fix?.field,
          to: plan.fix?.to,
        },
        fallbackMessage: 'fix failed',
      })
    },
    // Success and a stale plan both mean the cached copies are old.
    invalidate: [appStopsKey(app), ['runtime-options', app]],
    invalidateOnError: [appStopsKey(app), ['runtime-options', app]],
  })
}

// ref: 1ef4784ee4e8
