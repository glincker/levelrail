// Recovery readiness verdicts (internal/api/backup_readiness.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { BackupReadiness } from '../types/backupReadiness'
import { backupCoverageKeys } from './backupCoverage'

export async function fetchBackupReadiness(): Promise<BackupReadiness> {
  const res = await fetch('/api/v1/backups/readiness')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch backup readiness failed: ${res.status}`,
      ),
    )
  }
  const body = (await res.json()) as BackupReadiness
  return { ...body, resources: body.resources ?? [] }
}

export function backupReadinessQueryOptions() {
  return queryOptions({
    queryKey: [...backupCoverageKeys.all, 'readiness'] as const,
    queryFn: fetchBackupReadiness,
  })
}

export function useBackupReadiness() {
  return useQuery(backupReadinessQueryOptions())
}

// ref: e5a9aa673140
