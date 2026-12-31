import { useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import type { BackupDrill } from '../types/backupProtection'
import {
  backupProtectionKeys,
  fetchBackupDrills,
  startBackupDrill,
} from './backupProtection'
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

async function startWhenFree(id: string): Promise<{ id: string }> {
  for (let attempt = 1; ; attempt += 1) {
    try {
      return await startBackupDrill(id)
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

export const DRILL_POLL_DELAY_MS = 3_000
export const DRILL_MAX_POLLS = 600

// runDrill starts one drill and waits for its verdict.
export async function runDrill(backupId: string): Promise<BackupDrill> {
  const { id } = await startWhenFree(backupId)
  for (let poll = 0; poll < DRILL_MAX_POLLS; poll += 1) {
    const drills = await fetchBackupDrills({})
    const drill = drills.find((d) => d.id === id)
    if (drill && drill.status !== 'running') return drill
    await new Promise((resolve) => setTimeout(resolve, DRILL_POLL_DELAY_MS))
  }
  throw new Error('restore drill did not finish in time')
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
