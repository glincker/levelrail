// GET /api/v1/databases/{name}/restore-preview (handleDatabaseRestorePreview):
// read-only size, age, target and overwrite scope of one restore.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface RestorePreview {
  database: string
  backup_id: string
  engine: string
  size_bytes: number
  taken_at: string
  age_seconds: number
  estimate_seconds?: number
  target_id: string
  target_name?: string
  encrypted: boolean
  overwrites: string
  safety_backup_id?: string
  safety_taken_at?: string
  busy: boolean
}

export async function fetchRestorePreview(
  databaseName: string,
  backupId: string,
  signal?: AbortSignal,
): Promise<RestorePreview> {
  return apiRequest<RestorePreview>(
    `/api/v1/databases/${encodeURIComponent(databaseName)}/restore-preview?backup_id=${encodeURIComponent(backupId)}`,
    { fallbackMessage: 'restore preview failed', signal },
  )
}

const BUSY_POLL_INTERVAL_MS = 3_000

export function useRestorePreview(
  databaseName: string,
  backupId: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ['databases', databaseName, 'restore-preview', backupId],
    queryFn: ({ signal }) =>
      fetchRestorePreview(databaseName, backupId, signal),
    enabled,
    staleTime: 0,
    // Restore stays blocked while busy, so recheck until the other run ends.
    refetchInterval: (query) =>
      query.state.data?.busy ? BUSY_POLL_INTERVAL_MS : false,
  })
}
