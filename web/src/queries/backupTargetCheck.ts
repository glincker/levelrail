import type { CreateBackupTargetRequest } from '../types/backupTarget'
import type { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface BackupTargetCheckStep {
  name: 'reach' | 'sign_in' | 'write' | 'read_back' | 'delete'
  status: 'ok' | 'failed' | 'skipped'
}

export interface BackupTargetCheckReport {
  ok: boolean
  steps: BackupTargetCheckStep[]
  // Wire field name to a fixed server sentence about that field.
  fields?: Record<string, string>
  message?: string
  // Stable name of the failure; setting is the one address_private asks to turn on.
  code?: string
  setting?: string
  latency_ms: number
}

// POST /api/v1/backup-targets/check: writes, reads back and deletes a probe object; stores nothing.
export function useCheckBackupTarget() {
  return useApiMutation<
    BackupTargetCheckReport,
    CreateBackupTargetRequest,
    ApiError
  >({
    invalidate: [],
    meta: { errorToast: false },
    // The variables hold live keys, so they are dropped as soon as nothing shows them.
    gcTime: 0,
    fn: (request) =>
      apiRequest<BackupTargetCheckReport>('/api/v1/backup-targets/check', {
        method: 'POST',
        body: request,
        fallbackMessage: 'test destination failed',
      }),
  })
}

// ref: d2046faf7260
