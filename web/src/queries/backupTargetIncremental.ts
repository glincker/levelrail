// PUT /api/v1/backup-targets/{id}/incremental-volumes (handleSetBackupTargetIncremental).
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { backupTargetKeys } from './backupTargets'
import type { BackupTarget } from '../types/backupTarget'

export async function setBackupTargetIncremental(
  id: string,
  enabled: boolean,
): Promise<BackupTarget> {
  const res = await fetch(
    `/api/v1/backup-targets/${encodeURIComponent(id)}/incremental-volumes`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `update failed: ${res.status}`),
    )
  }
  return (await res.json()) as BackupTarget
}

export function useSetBackupTargetIncremental() {
  return useApiMutation({
    fn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      setBackupTargetIncremental(id, enabled),
    invalidate: [backupTargetKeys.list()],
  })
}

// ref: a76f180a8a91
