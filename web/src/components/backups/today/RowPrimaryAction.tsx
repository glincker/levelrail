import type { CoverageRow, CoverageTarget } from '../../../types/backupCoverage'
import {
  DatabaseBackupNow,
  ProtectButton,
  ProveRestoreButton,
  VolumeBackupNow,
} from '../CoverageRowActions'
import { useDrillRefusedTargetIds } from '../drillRefusal'
import { RestoreButton } from '../restore/RestoreButton'
import { resourceStatus } from './todayModel'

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
    return testable ? (
      <ProveRestoreButton row={row} />
    ) : (
      <RestoreButton row={row} />
    )
  }
  return <RestoreButton row={row} />
}

// ref: b09cc65e3eaa
