// Starts a restore test of a database's newest backup
// (POST /api/v1/databases/{name}/restore-test, internal/api/database_restore_check.go).
// The result is read back from the drill history through useBackupDrills.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { backupProtectionKeys } from './backupProtection'

export function useStartDatabaseRestoreTest(databaseName: string) {
  const queryClient = useQueryClient()
  return useMutation<{ id: string; backup_id: string }, ApiError, void>({
    mutationFn: async () => {
      return apiRequest<{ id: string; backup_id: string }>(
        `/api/v1/databases/${encodeURIComponent(databaseName)}/restore-test`,
        { method: 'POST', fallbackMessage: 'restore test failed' },
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: backupProtectionKeys.all })
    },
  })
}
