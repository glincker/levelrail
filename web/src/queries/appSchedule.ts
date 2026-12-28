// GET/PUT /api/v1/apps/{name}/schedule and
// GET /api/v1/apps/{name}/schedule/history (internal/api/app_schedule.go):
// a per-app recurring redeploy of a branch's latest commit.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'

export interface AppSchedule {
  service_name: string
  cron: string
  branch: string
  timezone: string
  enabled: boolean
  next_run_at?: string
  run_at?: string
  completed_at?: string
}

export interface AppScheduleInput {
  cron?: string
  run_at?: string
  branch: string
  timezone?: string
  enabled?: boolean
}

export interface AppScheduleHistoryEntry {
  id: string
  scheduled_for: string
  fired_at: string
  status: 'fired' | 'skipped_freeze' | 'skipped_missed' | 'failed'
  reason?: string
}

export const appScheduleKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'schedule'] as const,
  history: (appName: string) =>
    [...appKeys.detail(appName), 'schedule', 'history'] as const,
}

function scheduleURL(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}/schedule`
}

async function fetchAppSchedule(
  appName: string,
  signal?: AbortSignal,
): Promise<AppSchedule | null> {
  const res = await fetch(scheduleURL(appName), { signal: readSignal(signal) })
  if (res.status === 404) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch app schedule failed: ${res.status}`),
    )
  }
  return (await res.json()) as AppSchedule
}

export function appScheduleQueryOptions(appName: string) {
  return queryOptions({
    queryKey: appScheduleKeys.detail(appName),
    queryFn: ({ signal }) => fetchAppSchedule(appName, signal),
    retry: false,
  })
}

export function useAppSchedule(appName: string) {
  return useQuery(appScheduleQueryOptions(appName))
}

async function putAppSchedule(
  appName: string,
  input: AppScheduleInput,
): Promise<AppSchedule> {
  return apiRequest<AppSchedule>(scheduleURL(appName), {
    method: 'PUT',
    body: input,
    fallbackMessage: 'save app schedule failed',
  })
}

export function useSetAppSchedule(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<AppSchedule, ApiError, AppScheduleInput>({
    mutationFn: (input) => putAppSchedule(appName, input),
    onSuccess: (data) => {
      queryClient.setQueryData(appScheduleKeys.detail(appName), data)
      void queryClient.invalidateQueries({
        queryKey: appScheduleKeys.history(appName),
      })
    },
  })
}

async function fetchAppScheduleHistory(
  appName: string,
  signal?: AbortSignal,
): Promise<AppScheduleHistoryEntry[]> {
  return (
    (await apiRequest<AppScheduleHistoryEntry[] | null>(
      `${scheduleURL(appName)}/history?limit=10`,
      { fallbackMessage: 'fetch app schedule history failed', signal },
    )) ?? []
  )
}

export function useAppScheduleHistory(appName: string, enabled: boolean) {
  return useQuery({
    queryKey: appScheduleKeys.history(appName),
    queryFn: ({ signal }) => fetchAppScheduleHistory(appName, signal),
    enabled,
    retry: false,
  })
}
