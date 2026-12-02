import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
  const res = await fetch('/api/v1/backups/drill', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ control_plane: true }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `restore test failed: ${res.status}`),
    )
  }
  return (await res.json()) as ControlPlaneDrillResult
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

export async function fetchControlPlaneBackups(): Promise<
  ControlPlaneBackup[]
> {
  const res = await fetch(BASE)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `list backups failed: ${res.status}`),
    )
  }
  return ((await res.json()) as ControlPlaneBackup[] | null) ?? []
}

export async function fetchControlPlaneBackupStatus(): Promise<ControlPlaneBackupStatus> {
  const res = await fetch(`${BASE}/status`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `backup status failed: ${res.status}`),
    )
  }
  return (await res.json()) as ControlPlaneBackupStatus
}

export function useControlPlaneBackupStatus() {
  return useQuery({
    queryKey: controlPlaneBackupKeys.status(),
    queryFn: fetchControlPlaneBackupStatus,
    retry: false,
  })
}

export async function createControlPlaneBackup(): Promise<ControlPlaneBackup> {
  const res = await fetch(BASE, { method: 'POST' })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `create backup failed: ${res.status}`),
    )
  }
  return (await res.json()) as ControlPlaneBackup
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
  const res = await fetch(`${BASE}/${encodeURIComponent(name)}/verify`, {
    method: 'POST',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `verify backup failed: ${res.status}`),
    )
  }
  return (await res.json()) as ControlPlaneBackupVerification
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
    queryFn: fetchControlPlaneBackups,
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
