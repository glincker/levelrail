import { useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { DatabaseResource } from '../types/databaseDetail'
import { databaseKeys } from './databases'

// Shared by database and volume schedules: the two routes differ only in their base path.
export async function postSchedulePaused(
  schedulePath: string,
  paused: boolean,
): Promise<void> {
  const action = paused ? 'pause' : 'resume'
  const res = await fetch(`${schedulePath}/${action}`, { method: 'POST' })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `${action} backup schedule failed: ${String(res.status)}`,
      ),
    )
  }
}

export function useSetDatabaseBackupPaused(name: string) {
  const queryClient = useQueryClient()
  return useApiMutation<void, boolean, ApiError>({
    meta: { errorToast: false },
    fn: (paused) =>
      postSchedulePaused(
        `/api/v1/databases/${encodeURIComponent(name)}/backup-schedule`,
        paused,
      ),
    invalidate: [databaseKeys.detail(name)],
    onSuccess: (_, paused) => {
      queryClient.setQueryData(
        databaseKeys.detail(name),
        (existing: DatabaseResource | undefined) =>
          existing && { ...existing, backup_paused: paused },
      )
    },
  })
}

// ref: 7cc33cba400b
