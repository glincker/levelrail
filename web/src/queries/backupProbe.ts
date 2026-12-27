import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'

export interface BackupTargetProbe {
  ok: boolean
  latency_ms: number
  free_bytes?: number
}

// POST /api/v1/backup-targets/{id}/probe: the test check, with latency and free space.
export function useProbeBackupTarget() {
  return useApiMutation<BackupTargetProbe, string>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (id) =>
      apiRequest<BackupTargetProbe>(
        `/api/v1/backup-targets/${encodeURIComponent(id)}/probe`,
        { method: 'POST', fallbackMessage: 'test backup target failed' },
      ),
  })
}

// ref: 93093cfac4a7
