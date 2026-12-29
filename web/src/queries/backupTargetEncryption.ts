// PUT /api/v1/backup-targets/{id}/encryption (handleSetBackupTargetEncryption, root only).
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { backupTargetKeys } from './backupTargets'
import type { BackupTargetEncryption } from '../types/backupTarget'

export async function setBackupTargetEncryption(
  id: string,
  enabled: boolean,
): Promise<BackupTargetEncryption> {
  return apiRequest<BackupTargetEncryption>(
    `/api/v1/backup-targets/${encodeURIComponent(id)}/encryption`,
    {
      method: 'PUT',
      body: { enabled },
      fallbackMessage: 'update encryption failed',
    },
  )
}

export function useSetBackupTargetEncryption() {
  const queryClient = useQueryClient()
  return useMutation<
    BackupTargetEncryption,
    ApiError,
    { id: string; enabled: boolean }
  >({
    mutationFn: ({ id, enabled }) => setBackupTargetEncryption(id, enabled),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: backupTargetKeys.list() })
    },
  })
}
