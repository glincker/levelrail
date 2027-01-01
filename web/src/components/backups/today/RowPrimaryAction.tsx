import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { CoverageRow, CoverageTarget } from '../../../types/backupCoverage'
import {
  DatabaseBackupNow,
  ProtectButton,
  ProveRestoreButton,
  VolumeBackupNow,
} from '../CoverageRowActions'
import { useDrillRefusedTargetIds } from '../drillRefusal'
import { RestoreWizardDialog } from '../RestoreWizardDialog'
import { resourceStatus } from './todayModel'

function Restore({ row }: { row: CoverageRow }) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  if (row.kind === 'database') {
    return (
      <Button
        size="sm"
        variant="outline"
        nativeButton={false}
        render={
          <Link
            to="/databases/$name/overview"
            params={{ name: row.name }}
            hash="backups"
          />
        }
      >
        {t('health.restoreDatabase')}
      </Button>
    )
  }
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('health.restore')}
      </Button>
      {open ? (
        <RestoreWizardDialog
          app={row.app_name ?? ''}
          volume={row.name}
          open={open}
          onOpenChange={setOpen}
        />
      ) : null}
    </>
  )
}

/** RowPrimaryAction is the one next step for a resource. */
export function RowPrimaryAction({
  row,
  targets,
  onNeedTarget,
}: {
  row: CoverageRow
  targets: CoverageTarget[]
  onNeedTarget: () => void
}) {
  const refused = useDrillRefusedTargetIds()
  const status = resourceStatus(row)
  const backupNow =
    row.kind === 'volume' ? (
      <VolumeBackupNow row={row} />
    ) : (
      <DatabaseBackupNow row={row} />
    )
  if (status === 'unprotected') {
    return (
      <ProtectButton row={row} targets={targets} onNeedTarget={onNeedTarget} />
    )
  }
  if (status === 'failing' || status === 'noBackup') return backupNow
  if (status === 'untested' || status === 'stale') {
    const testable =
      Boolean(row.last_backup_id) && !refused.has(row.target_id ?? '')
    return testable ? <ProveRestoreButton row={row} /> : <Restore row={row} />
  }
  return <Restore row={row} />
}

// ref: b09cc65e3eaa
