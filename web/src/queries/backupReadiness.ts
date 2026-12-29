// Recovery readiness verdicts (internal/api/backup_readiness.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import type {
  BackupProtectReport,
  BackupReadiness,
  ProtectRecipeChoice,
} from '../types/backupReadiness'
import { backupCoverageKeys } from './backupCoverage'
import { backupProtectionKeys } from './backupProtection'

export async function fetchBackupReadiness(
  signal?: AbortSignal,
): Promise<BackupReadiness> {
  const body = await apiRequest<BackupReadiness>('/api/v1/backups/readiness', {
    fallbackMessage: 'fetch backup readiness failed',
    signal,
  })
  return { ...body, resources: body.resources ?? [] }
}

export function backupReadinessQueryOptions() {
  return queryOptions({
    queryKey: [...backupCoverageKeys.all, 'readiness'] as const,
    queryFn: ({ signal }) => fetchBackupReadiness(signal),
  })
}

export function useBackupReadiness() {
  return useQuery(backupReadinessQueryOptions())
}

async function protectReport(
  path: string,
  init?: RequestInit,
): Promise<BackupProtectReport> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `backup protect failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as BackupProtectReport
  return { ...body, items: body.items ?? [], gaps: body.gaps ?? [] }
}

export function useProtectPlan(targetId: string, enabled: boolean) {
  const query = targetId ? `?target_id=${encodeURIComponent(targetId)}` : ''
  return useQuery<BackupProtectReport, ApiError>({
    queryKey: [...backupCoverageKeys.all, 'protect-plan', targetId],
    queryFn: ({ signal }) =>
      protectReport(`/api/v1/backups/protect/plan${query}`, {
        signal: readSignal(signal),
      }),
    enabled,
  })
}

export function useApplyProtect() {
  return useApiMutation<
    BackupProtectReport,
    { targetId: string; recipes: ProtectRecipeChoice[] }
  >({
    fn: ({ targetId, recipes }) =>
      protectReport('/api/v1/backups/protect', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          target_id: targetId || undefined,
          recipes: recipes.length > 0 ? recipes : undefined,
        }),
      }),
    invalidate: [backupCoverageKeys.all, backupProtectionKeys.all],
  })
}

// ref: e5a9aa673140
