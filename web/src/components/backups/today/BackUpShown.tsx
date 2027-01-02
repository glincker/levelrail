import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { backupCoverageKeys } from '../../../queries/backupCoverage'
import { triggerBackup } from '../../../queries/backupHistory'
import { triggerVolumeBackup } from '../../../queries/volumeBackupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'
import { canBackUpNow } from './todayModel'

/** BackUpShown starts a backup of every listed resource that has a destination, one at a time. */
export function BackUpShown({ rows }: { rows: CoverageRow[] }) {
  const { t } = useTranslation('backupsToday')
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)
  const ready = rows.filter(canBackUpNow)
  if (ready.length < 2) return null

  async function run() {
    setBusy(true)
    const failed: string[] = []
    // Sequential, so one click never opens a burst of dumps at the destination.
    for (const row of ready) {
      const target_id = row.target_id ?? ''
      try {
        if (row.kind === 'database') {
          await triggerBackup(row.name, { target_id })
        } else {
          await triggerVolumeBackup(row.app_name ?? '', row.name, { target_id })
        }
      } catch {
        failed.push(row.name)
      }
    }
    setBusy(false)
    void queryClient.invalidateQueries({ queryKey: backupCoverageKeys.all })
    toast.add({
      title: t('bulk.started', { count: ready.length - failed.length }),
      description: failed.length
        ? t('bulk.failed', { names: failed.join(', ') })
        : undefined,
      type: failed.length ? 'error' : 'success',
    })
  }

  return (
    <Button
      type="button"
      variant="outline"
      disabled={busy}
      onClick={() => void run()}
    >
      <UploadGlassIcon className="size-4" aria-hidden="true" />
      {t('bulk.backUp', { count: ready.length })}
    </Button>
  )
}

// ref: 8abb152a9666
