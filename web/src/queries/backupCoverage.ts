// Coverage, protect-all and orphaned data (internal/api/backups_coverage.go,
// internal/api/storage_orphans.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type {
  BackupCoverage,
  BackupPosture,
  CoverageEncryption,
  ProtectAllRequest,
  ProtectAllResponse,
  StorageOrphans,
} from '../types/backupCoverage'

export const backupCoverageKeys = {
  all: ['backup-coverage'] as const,
  coverage: () => [...backupCoverageKeys.all, 'coverage'] as const,
  orphans: () => [...backupCoverageKeys.all, 'orphans'] as const,
  posture: () => [...backupCoverageKeys.all, 'posture'] as const,
}

export async function fetchBackupCoverage(
  signal?: AbortSignal,
): Promise<BackupCoverage> {
  const body = await apiRequest<BackupCoverage>('/api/v1/backups/coverage', {
    fallbackMessage: 'fetch backup coverage failed',
    signal,
  })
  return {
    ...body,
    resources: body.resources ?? [],
    targets: body.targets ?? [],
  }
}

export function backupCoverageQueryOptions() {
  return queryOptions({
    queryKey: backupCoverageKeys.coverage(),
    queryFn: ({ signal }) => fetchBackupCoverage(signal),
  })
}

export function useBackupCoverage(enabled = true) {
  return useQuery({ ...backupCoverageQueryOptions(), enabled })
}

export async function postProtectAll(
  req: ProtectAllRequest,
): Promise<ProtectAllResponse> {
  const body = await apiRequest<ProtectAllResponse>(
    '/api/v1/backups/protect-all',
    { method: 'POST', body: req, fallbackMessage: 'protect all failed' },
  )
  return { ...body, plan: body.plan ?? [] }
}

/** useProtectAll plans or applies depending on the request's apply flag. */
export function useProtectAll() {
  const queryClient = useQueryClient()
  return useMutation<ProtectAllResponse, ApiError, ProtectAllRequest>({
    mutationFn: postProtectAll,
    onSuccess: (data) => {
      if (data.applied) {
        void queryClient.invalidateQueries({
          queryKey: backupCoverageKeys.all,
        })
      }
    },
  })
}

export async function fetchStorageOrphans(
  signal?: AbortSignal,
): Promise<StorageOrphans> {
  const body = await apiRequest<StorageOrphans>('/api/v1/storage/orphans', {
    fallbackMessage: 'fetch orphaned data failed',
    signal,
  })
  return { ...body, orphans: body.orphans ?? [] }
}

export function useStorageOrphans() {
  return useQuery<StorageOrphans, ApiError>({
    queryKey: backupCoverageKeys.orphans(),
    queryFn: ({ signal }) => fetchStorageOrphans(signal),
  })
}

export function useReclaimOrphan() {
  const queryClient = useQueryClient()
  return useMutation<
    { removed: string; reclaimed_bytes: number },
    ApiError,
    string
  >({
    mutationFn: async (id) => {
      return apiRequest<{ removed: string; reclaimed_bytes: number }>(
        `/api/v1/storage/orphans/${encodeURIComponent(id)}`,
        {
          method: 'DELETE',
          body: { confirm: id },
          fallbackMessage: 'reclaim orphaned data failed',
        },
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: backupCoverageKeys.orphans(),
      })
    },
  })
}

export function useAckBackupKey() {
  const queryClient = useQueryClient()
  return useMutation<CoverageEncryption, ApiError, void>({
    mutationFn: async () => {
      return apiRequest<CoverageEncryption>(
        '/api/v1/backups/encryption-key/ack',
        { method: 'POST', fallbackMessage: 'acknowledge backup key failed' },
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: backupCoverageKeys.coverage(),
      })
    },
  })
}

export async function fetchBackupPosture(
  signal?: AbortSignal,
): Promise<BackupPosture> {
  return apiRequest<BackupPosture>('/api/v1/backups/posture', {
    fallbackMessage: 'fetch backup posture failed',
    signal,
  })
}

/** Only the Backups page mounts this, so no other page pays for the request. */
export function useBackupPosture() {
  return useQuery({
    queryKey: backupCoverageKeys.posture(),
    queryFn: ({ signal }) => fetchBackupPosture(signal),
  })
}
