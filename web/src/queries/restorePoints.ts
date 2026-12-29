// Pre-upgrade restore points for Settings > Updates (internal/api/restore_points.go).

import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { updatesKeys } from './updates'
import { selfUpgradeKeys } from './selfUpgrade'

export interface RestorePoint {
  id: string
  version: string
  schema: number
  created_at: string
  size_bytes: number
  has_binary: boolean
  has_unit: boolean
  database_restore_needed: boolean
  can_restore: boolean
  cannot_restore_reason?: string
}

export const restorePointKeys = {
  all: [...updatesKeys.all, 'restore-points'] as const,
}

export function restorePointsQueryOptions() {
  return queryOptions({
    queryKey: restorePointKeys.all,
    queryFn: async ({ signal }): Promise<RestorePoint[]> => {
      const body = await apiRequest<{ restore_points: RestorePoint[] }>(
        '/api/v1/updates/restore-points',
        { fallbackMessage: 'fetch restore points failed', signal },
      )
      return body.restore_points
    },
    staleTime: 15_000,
    retry: false,
  })
}

export function useRestoreRestorePoint() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (id: string): Promise<{ status: string }> => {
      return apiRequest<{ status: string }>(
        `/api/v1/updates/restore-points/${encodeURIComponent(id)}/restore`,
        {
          method: 'POST',
          body: { confirm: id },
          fallbackMessage: 'restore failed',
        },
      )
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: restorePointKeys.all }),
        queryClient.invalidateQueries({ queryKey: selfUpgradeKeys.attempts() }),
      ]),
  })
}
