// GET /api/v1/databases/{name}/restores/{id}/verification (internal/api/restore_verification.go).

import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'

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
  // created_at of the report being replaced; polls until a newer one lands.
  replacing: string | null = null,
) {
  return useQuery<RestoreVerification | null>({
    enabled,
    refetchInterval: (query) =>
      replacing !== null && (query.state.data?.created_at ?? '') === replacing
        ? pollMs('live')
        : false,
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

// POST /api/v1/databases/{name}/restores/{id}/verify (write): the server
// answers 202 and replaces the report in the background.
export function useVerifyRestore(databaseName: string, restoreId: string) {
  return useApiMutation<unknown, void, ApiError>({
    fn: () =>
      apiRequest(
        `/api/v1/databases/${encodeURIComponent(databaseName)}/restores/${encodeURIComponent(restoreId)}/verify`,
        { method: 'POST', fallbackMessage: 'verify restore failed' },
      ),
    invalidate: [
      ['databases', databaseName, 'restores', restoreId, 'verification'],
    ],
  })
}

// ref: 9556965b96ea
