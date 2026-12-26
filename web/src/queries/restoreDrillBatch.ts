import { useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { backupProtectionKeys, startBackupDrill } from './backupProtection'
import { useApiMutation } from './useApiMutation'

export interface DrillBatchResult {
  started: number
  total: number
  error?: string
}

// The server allows very few manual drills at once, so wait for a slot. The
// bound covers one full drill timeout per backup.
export const DRILL_RETRY_DELAY_MS = 15_000
export const DRILL_MAX_ATTEMPTS = 121

async function startWhenFree(id: string): Promise<void> {
  for (let attempt = 1; ; attempt += 1) {
    try {
      await startBackupDrill(id)
      return
    } catch (err) {
      const full = err instanceof ApiError && err.status === 429
      if (!full || attempt >= DRILL_MAX_ATTEMPTS) throw err
      await new Promise((resolve) => setTimeout(resolve, DRILL_RETRY_DELAY_MS))
    }
  }
}

// A backup that cannot start is reported and never stops the ones after it.
export async function startDrills(
  ids: string[],
  onStarted?: () => void,
): Promise<DrillBatchResult> {
  let started = 0
  let error: string | undefined
  for (const id of ids) {
    try {
      await startWhenFree(id)
      started += 1
      onStarted?.()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    }
  }
  return { started, total: ids.length, error }
}

export function useStartBackupDrills() {
  const queryClient = useQueryClient()
  return useApiMutation<DrillBatchResult, string[], ApiError>({
    // Refresh per start: the batch can outlast several drills.
    fn: (ids) =>
      startDrills(ids, () => {
        void queryClient.invalidateQueries({
          queryKey: backupProtectionKeys.all,
        })
      }),
    invalidate: [backupProtectionKeys.all],
    invalidateOnError: [backupProtectionKeys.all],
  })
}

// ref: cd91c405b889
