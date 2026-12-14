// GET /api/v1/databases/{name}/restores/{id}/verification (internal/api/restore_verification.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export type RestoreVerdict = 'pass' | 'fail'
export type RestoreChecksumState = 'matched' | 'mismatch' | 'unchecked'

export interface RestoreVerification {
  restore_id: string
  verdict: RestoreVerdict
  reason: string
  checksum_state: RestoreChecksumState
  // -1 when no probe ran.
  table_count: number
  row_estimate: number
  duration_ms: number
  created_at: string
}

export function useRestoreVerification(
  databaseName: string,
  restoreId: string,
  enabled: boolean,
) {
  return useQuery({
    enabled,
    retry: false,
    queryKey: [
      'databases',
      databaseName,
      'restores',
      restoreId,
      'verification',
    ],
    // 404 means nothing is recorded yet; 501 means this install cannot verify.
    queryFn: async ({ signal }) => {
      try {
        return await apiRequest<RestoreVerification>(
          `/api/v1/databases/${encodeURIComponent(databaseName)}/restores/${encodeURIComponent(restoreId)}/verification`,
          { signal, fallbackMessage: 'load restore verification failed' },
        )
      } catch (e) {
        if (e instanceof ApiError && (e.status === 404 || e.status === 501)) {
          return null
        }
        throw e
      }
    },
  })
}

// ref: 9556965b96ea
