import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface ControlPlaneBackup {
  name: string
  size_bytes: number
  created_at: string
  sha256: string
  verified_at?: string
  verified_ok?: boolean
}

export interface ControlPlaneBackupCheck {
  name: string
  ok: boolean
  detail: string
}

export interface ControlPlaneBackupVerification {
  name: string
  ok: boolean
  checks: ControlPlaneBackupCheck[]
  verified_at: string
}

export interface ControlPlaneBackupStatus {
  last_ok_at?: string
  last_skip_at?: string
  last_skip?: string
  last_error_at?: string
  last_error?: string
  retain: number
  schedule_off: boolean
  kept_count?: number
  prune_pending?: number
  free_mb?: number
  min_free_mb?: number
  next_run_at?: string
}

// POST /api/v1/backups/drill with control_plane: verifies the newest backup.
export interface ControlPlaneDrillResult {
  status: 'pass' | 'fail'
  duration_ms?: number
  error?: string
}

export async function drillControlPlaneBackup(): Promise<ControlPlaneDrillResult> {
  return apiRequest<ControlPlaneDrillResult>('/api/v1/backups/drill', {
    method: 'POST',
    body: { control_plane: true },
    fallbackMessage: 'restore test failed',
  })
}

export const controlPlaneBackupKeys = {
  all: ['control-plane-backups'] as const,
  list: () => [...controlPlaneBackupKeys.all, 'list'] as const,
  status: () => [...controlPlaneBackupKeys.all, 'status'] as const,
}

const BASE = '/api/v1/system/backups'

export function controlPlaneBackupDownloadUrl(name: string): string {
  return `${BASE}/${encodeURIComponent(name)}/download`
}

export async function fetchControlPlaneBackups(
  signal?: AbortSignal,
): Promise<ControlPlaneBackup[]> {
  return (
    (await apiRequest<ControlPlaneBackup[] | null>(BASE, {
      fallbackMessage: 'list backups failed',
      signal,
    })) ?? []
  )
}

export async function fetchControlPlaneBackupStatus(
  signal?: AbortSignal,
): Promise<ControlPlaneBackupStatus> {
  return apiRequest<ControlPlaneBackupStatus>(`${BASE}/status`, {
    fallbackMessage: 'backup status failed',
    signal,
  })
}

export function useControlPlaneBackupStatus() {
  return useQuery({
    queryKey: controlPlaneBackupKeys.status(),
    queryFn: ({ signal }) => fetchControlPlaneBackupStatus(signal),
    retry: false,
  })
}

export async function createControlPlaneBackup(): Promise<ControlPlaneBackup> {
  return apiRequest<ControlPlaneBackup>(BASE, {
    method: 'POST',
    fallbackMessage: 'create backup failed',
  })
}

export async function deleteControlPlaneBackup(name: string): Promise<void> {
  const res = await fetch(`${BASE}/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete backup failed: ${res.status}`),
    )
  }
}

export async function verifyControlPlaneBackup(
  name: string,
): Promise<ControlPlaneBackupVerification> {
  return apiRequest<ControlPlaneBackupVerification>(
    `${BASE}/${encodeURIComponent(name)}/verify`,
    { method: 'POST', fallbackMessage: 'verify backup failed' },
  )
}

export function useVerifyControlPlaneBackup() {
  return useApiMutation({
    fn: verifyControlPlaneBackup,
    invalidate: [controlPlaneBackupKeys.all],
  })
}

export function useControlPlaneBackups() {
  return useQuery({
    queryKey: controlPlaneBackupKeys.list(),
    queryFn: ({ signal }) => fetchControlPlaneBackups(signal),
    retry: false,
  })
}

export function useCreateControlPlaneBackup() {
  return useApiMutation({
    fn: createControlPlaneBackup,
    invalidate: [controlPlaneBackupKeys.all],
  })
}

export function useDeleteControlPlaneBackup() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: deleteControlPlaneBackup,
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: controlPlaneBackupKeys.all }),
  })
}

export function useDrillControlPlaneBackup() {
  return useApiMutation({
    fn: drillControlPlaneBackup,
    invalidate: [controlPlaneBackupKeys.all],
  })
}
