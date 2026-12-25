import { useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { allBackupHistoryKeys } from './allBackupHistory'
import { backupProtectionKeys } from './backupProtection'
import { useApiMutation } from './useApiMutation'

export type CancelRunKind = 'backup' | 'restore' | 'drill'

const CHANGED_KEYS = [
  allBackupHistoryKeys.all,
  backupProtectionKeys.all,
  ['databases'],
  ['apps'],
]

const PATH: Record<CancelRunKind, string> = {
  backup: 'runs',
  restore: 'restores',
  drill: 'drills',
}

/** Asks a running backup, restore or drill to stop. It cleans up first, so its row turns canceled a little later. */
export function useCancelRun(kind: CancelRunKind, id: string) {
  const queryClient = useQueryClient()
  return useApiMutation<void>({
    invalidate: CHANGED_KEYS,
    fn: async () => {
      const res = await fetch(
        `/api/v1/backups/${PATH[kind]}/${encodeURIComponent(id)}/cancel`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `cancel failed: ${res.status}`),
        )
      }
    },
    // A refusal also means the row changed: it finished, or a restore began to replace data.
    onError: () => {
      for (const queryKey of CHANGED_KEYS) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })
}

// ref: f8264a60d71c
