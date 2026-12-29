// PUT /api/v1/backup-targets/{id}/incremental-volumes (handleSetBackupTargetIncremental).
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
import { backupTargetKeys } from './backupTargets'
import type { BackupTarget } from '../types/backupTarget'

export async function setBackupTargetIncremental(
  id: string,
  enabled: boolean,
): Promise<BackupTarget> {
  return apiRequest<BackupTarget>(
    `/api/v1/backup-targets/${encodeURIComponent(id)}/incremental-volumes`,
    { method: 'PUT', body: { enabled }, fallbackMessage: 'update failed' },
  )
}

export function useSetBackupTargetIncremental() {
  return useApiMutation({
    fn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      setBackupTargetIncremental(id, enabled),
    invalidate: [backupTargetKeys.list()],
  })
}

// ref: a76f180a8a91
