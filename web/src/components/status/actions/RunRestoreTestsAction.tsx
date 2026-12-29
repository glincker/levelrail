import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useDrillRefusedTargetIds } from '@/components/backups/drillRefusal'
import { proofTiles } from '@/components/backups/proofTiles'
import { useAbilities } from '@/hooks/useAbilities'
import { useBackupCoverage } from '@/queries/backupCoverage'
import { useBackupDrills } from '@/queries/backupProtection'
import { useStartBackupDrills } from '@/queries/restoreDrillBatch'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RunRestoreTestsAction() {
  const { can } = useAbilities()
  return can('write:sensitive') ? <Run /> : null
}

function Run() {
  const { t } = useTranslation('statusFix')
  const coverage = useBackupCoverage()
  const drills = useBackupDrills({})
  const refused = useDrillRefusedTargetIds()
  const start = useStartBackupDrills()
  const refresh = useRefreshFeed()
  const [now] = useState(() => Date.now())
  const tiles = proofTiles(coverage.data?.resources ?? [], refused, now)
  const running = new Set(
    (drills.data ?? [])
      .filter((d) => d.status === 'running')
      .map((d) => d.backup_id),
  )
  const missing = tiles.flatMap((x) =>
    x.backupId &&
    x.state !== 'fresh' &&
    x.state !== 'off_server' &&
    x.state !== 'no_backup'
      ? [x.backupId]
      : [],
  )
  const idle = missing.filter((id) => !running.has(id))
  const skipped = tiles
    .filter((x) => x.state === 'off_server')
    .map((x) => x.label)
  const result = start.data

  return (
    <>
      <Button
        size="sm"
        disabled={start.isPending || !drills.data || idle.length === 0}
        onClick={() => {
          start.mutate(idle, { onSuccess: refresh })
        }}
      >
        {t('restoreTests.button')}
      </Button>
      {missing.length > idle.length ? (
        <p role="status" className="w-full text-xs text-muted-foreground">
          {t('restoreTests.running')}
        </p>
      ) : null}
      {result && result.error === undefined ? (
        <p role="status" className="w-full text-xs text-muted-foreground">
          {t('restoreTests.started')}
        </p>
      ) : null}
      {skipped.length > 0 ? (
        <p className="w-full text-xs wrap-anywhere text-muted-foreground">
          {t('restoreTests.skipped', { names: skipped.join(', ') })}
        </p>
      ) : null}
      {result?.error !== undefined ? (
        <p
          role="alert"
          className="w-full text-xs wrap-anywhere text-destructive"
        >
          {t('restoreTests.partial', {
            started: result.started,
            total: result.total,
            error: result.error,
          })}
        </p>
      ) : null}
      <ActionError error={coverage.error ?? drills.error} />
    </>
  )
}

// ref: 75fb98b36e2c
