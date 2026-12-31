// Fetchers for project restore points (internal/api/project_restore_points.go).
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { withKeyedInit } from '../lib/idempotencyKey'

export type RestorePointItem = {
  kind: 'app' | 'database' | 'volume'
  name: string
  volume?: string
  status: string
  error?: string
  restore_status?: string
  restore_error?: string
}

export type RestorePoint = {
  id: string
  project_id: string
  label?: string
  status: string
  error?: string
  created_at: string
  restored_at?: string
  restore_status?: string
  restore_error?: string
  items: RestorePointItem[]
}

const base = (project: string) =>
  `/api/v1/projects/${encodeURIComponent(project)}/restore-points`

export const restorePointKeys = {
  list: (project: string) => ['restore-points', project] as const,
}

const JSON_HEADERS = { 'Content-Type': 'application/json' }

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function isRestorePointBusy(p: RestorePoint): boolean {
  return p.status === 'running' || p.restore_status === 'running'
}

export const restorePointListQueryOptions = (project: string) =>
  queryOptions({
    queryKey: restorePointKeys.list(project),
    queryFn: async ({ signal }): Promise<RestorePoint[]> => {
      return apiRequest<RestorePoint[]>(base(project), {
        fallbackMessage: 'list restore points failed',
        signal,
      })
    },
  })

// Polls only while a capture or restore is running, so an idle card costs nothing.
export function useRestorePoints(project: string) {
  return useQuery({
    ...restorePointListQueryOptions(project),
    refetchInterval: (query) =>
      query.state.data?.some(isRestorePointBusy) ? pollMs('live') : false,
  })
}

export function useCreateRestorePoint(project: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    fn: async (label) => {
      const res = await fetch(base(project), {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify({ label }),
      })
      if (!res.ok) return fail(res, 'create restore point')
    },
    invalidate: [restorePointKeys.list(project)],
  })
}

export function useRestoreRestorePoint(project: string) {
  return useApiMutation<
    void,
    { id: string; confirm: string; allowPartial: boolean }
  >({
    meta: { errorToast: false },
    fn: async (vars) => {
      const path = `${base(project)}/${encodeURIComponent(vars.id)}/restore`
      return withKeyedInit(
        path,
        {
          method: 'POST',
          headers: JSON_HEADERS,
          body: JSON.stringify({
            confirm: vars.confirm,
            allow_partial: vars.allowPartial,
          }),
        },
        async (init) => {
          const res = await fetch(path, init)
          if (!res.ok) return fail(res, 'restore')
        },
      )
    },
    invalidate: [restorePointKeys.list(project)],
  })
}

export function useDeleteRestorePoint(project: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    fn: async (id) => {
      const res = await fetch(`${base(project)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
      if (!res.ok) return fail(res, 'delete restore point')
    },
    invalidate: [restorePointKeys.list(project)],
  })
}

export type RestoreSchedule = {
  enabled: boolean
  cron: string
  keep: number
  next_run_at?: string
  last_run_at?: string
  last_status?: string
  last_error?: string
}

const scheduleUrl = (project: string) =>
  `/api/v1/projects/${encodeURIComponent(project)}/restore-schedule`

export const restoreScheduleKey = (project: string) =>
  ['restore-schedule', project] as const

export function useRestoreSchedule(project: string) {
  return useQuery({
    queryKey: restoreScheduleKey(project),
    queryFn: async ({ signal }): Promise<RestoreSchedule> => {
      return apiRequest<RestoreSchedule>(scheduleUrl(project), {
        fallbackMessage: 'load restore schedule failed',
        signal,
      })
    },
  })
}

export function useSaveRestoreSchedule(project: string) {
  return useApiMutation<
    void,
    Pick<RestoreSchedule, 'enabled' | 'cron' | 'keep'>
  >({
    meta: { errorToast: false },
    fn: async (body) => {
      const res = await fetch(scheduleUrl(project), {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify(body),
      })
      if (!res.ok) return fail(res, 'save restore schedule')
    },
    invalidate: [restoreScheduleKey(project), restorePointKeys.list(project)],
  })
}

// ref: baa07a68dc54
