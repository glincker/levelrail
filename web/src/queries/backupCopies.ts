// Fetchers for the second-destination backup copy endpoints (internal/api/backup_copies.go).
import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { BackupCopy, BackupCopySettings } from '../types/backupCopy'
import { topicPollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const backupCopyKeys = {
  all: ['backup-copies'] as const,
  settings: () => [...backupCopyKeys.all, 'settings'] as const,
  list: () => [...backupCopyKeys.all, 'list'] as const,
}

async function readJSON<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function backupCopySettingsQueryOptions() {
  return queryOptions({
    queryKey: backupCopyKeys.settings(),
    queryFn: async ({ signal }) =>
      readJSON<BackupCopySettings>(
        await fetch('/api/v1/backups/copy-settings', {
          signal: readSignal(signal),
        }),
        'fetch backup copy settings',
      ),
  })
}

export function backupCopyListQueryOptions() {
  return queryOptions({
    queryKey: backupCopyKeys.list(),
    queryFn: async ({ signal }) =>
      readJSON<BackupCopy[]>(
        await fetch('/api/v1/backups/copies', { signal: readSignal(signal) }),
        'fetch backup copies',
      ),
    refetchInterval: () => topicPollMs('steady', 'backups'),
  })
}

export function useSetBackupCopySettings() {
  const queryClient = useQueryClient()
  return useMutation<
    BackupCopySettings,
    ApiError,
    { enabled: boolean; target_id: string }
  >({
    mutationFn: async (body) =>
      readJSON<BackupCopySettings>(
        await fetch('/api/v1/backups/copy-settings', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
        'update backup copy settings',
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: backupCopyKeys.all })
    },
  })
}
