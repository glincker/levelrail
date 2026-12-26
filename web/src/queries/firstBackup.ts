import { useState } from 'react'
import type { ProtectPlanItem } from '../types/backupCoverage'
import { backupCoverageKeys } from './backupCoverage'
import { triggerBackup } from './backupHistory'
import { useApiMutation } from './useApiMutation'
import { triggerVolumeBackup } from './volumeBackupHistory'

/** An empty string means the backup started; anything else is why it did not. */
export type FirstBackupResults = Partial<Record<string, string>>

export function firstBackupKey(item: ProtectPlanItem): string {
  return `${item.kind}:${item.app_name ?? ''}/${item.name}`
}

function startOne(item: ProtectPlanItem, targetId: string) {
  const req = { target_id: targetId }
  return item.kind === 'database'
    ? triggerBackup(item.name, req)
    : triggerVolumeBackup(item.app_name ?? '', item.name, req)
}

/** useFirstBackups starts one backup per item; a refused item never stops the others. */
export function useFirstBackups() {
  const [results, setResults] = useState<FirstBackupResults>({})
  const run = useApiMutation({
    fn: async (vars: { items: ProtectPlanItem[]; targetId: string }) => {
      for (const item of vars.items) {
        let error = ''
        try {
          await startOne(item, vars.targetId)
        } catch (e) {
          error = e instanceof Error ? e.message : String(e)
        }
        setResults((prev) => ({ ...prev, [firstBackupKey(item)]: error }))
      }
    },
    invalidate: [backupCoverageKeys.all],
  })
  function reset() {
    setResults({})
    run.reset()
  }
  return {
    results,
    pending: run.isPending,
    start: run.mutate,
    reset,
  }
}

// ref: 878927ad304f
