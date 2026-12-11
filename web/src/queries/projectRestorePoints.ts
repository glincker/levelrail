// Fetchers for project restore points (internal/api/project_restore_points.go).
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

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
    queryFn: async (): Promise<RestorePoint[]> => {
      const res = await fetch(base(project))
      if (!res.ok) return fail(res, 'list restore points')
      return (await res.json()) as RestorePoint[]
    },
  })

// Polls only while a capture or restore is running, so an idle card costs nothing.
export function useRestorePoints(project: string) {
  return useQuery({
    ...restorePointListQueryOptions(project),
    refetchInterval: (query) =>
      query.state.data?.some(isRestorePointBusy) ? 3000 : false,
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
      const res = await fetch(
        `${base(project)}/${encodeURIComponent(vars.id)}/restore`,
        {
          method: 'POST',
          headers: JSON_HEADERS,
          body: JSON.stringify({
            confirm: vars.confirm,
            allow_partial: vars.allowPartial,
          }),
        },
      )
      if (!res.ok) return fail(res, 'restore')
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

// ref: baa07a68dc54
