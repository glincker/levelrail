import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CloneRestoreDialog } from '../../CloneRestoreDialog'
import { RestoreEstimateLine } from '../../databases/RestoreEstimateLine'
import { RestoreBackupDialog } from '../../RestoreBackupDialog'
import { RestorePreviewPanel } from '../../RestorePreviewPanel'
import { RestoreVolumeBackupDialog } from '../../RestoreVolumeBackupDialog'
import { VolumeCloneRestoreDialog } from '../../VolumeCloneRestoreDialog'
import { formatBytes, formatDate } from '../../../lib/format'
import type { BackupHistoryRecord } from '../../../types/backupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'
import { rowLabel } from '../coverageHelpers'
import type { RestoreGoalId } from './restoreModel'

const RestoreTableDialog = lazy(() =>
  import('../../dbviewer/RestoreTableDialog').then((m) => ({
    default: m.RestoreTableDialog,
  })),
)
const RestoreWizardDialog = lazy(() =>
  import('../RestoreWizardDialog').then((m) => ({
    default: m.RestoreWizardDialog,
  })),
)

// Every button here opens an existing restore dialog, so each keeps its own
// confirmation and API call.
function GoalAction({
  row,
  backup,
  goal,
}: {
  row: CoverageRow
  backup: BackupHistoryRecord
  goal: RestoreGoalId
}) {
  const { t } = useTranslation('backupsToday')
  const [open, setOpen] = useState(false)
  const app = row.app_name ?? ''
  if (row.kind === 'volume') {
    const props = { appName: app, volumeName: row.name, backup }
    if (goal === 'copy') return <VolumeCloneRestoreDialog {...props} />
    if (goal === 'replace') return <RestoreVolumeBackupDialog {...props} />
  } else {
    const props = { databaseName: row.name, backup }
    if (goal === 'copy') return <CloneRestoreDialog {...props} />
    if (goal === 'replace') return <RestoreBackupDialog {...props} />
  }
  return (
    <>
      <Button
        type="button"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t(`restore.goals.${goal}`)}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          {goal === 'table' ? (
            <RestoreTableDialog
              databaseName={row.name}
              backup={backup}
              onClose={() => {
                setOpen(false)
              }}
            />
          ) : (
            <RestoreWizardDialog
              app={app}
              volume={row.name}
              open={open}
              onOpenChange={setOpen}
            />
          )}
        </Suspense>
      ) : null}
    </>
  )
}

export function RestoreReview({
  row,
  backup,
  goal,
}: {
  row: CoverageRow
  backup: BackupHistoryRecord
  goal: RestoreGoalId
}) {
  const { t } = useTranslation('backupsToday')
  const name = rowLabel(row)
  const taken = formatDate(backup.started_at, '-')
  return (
    <div className="space-y-2 rounded-lg border border-border p-3 text-sm">
      <p
        className={
          goal === 'replace' ? 'font-medium text-destructive' : 'font-medium'
        }
      >
        {t(goal === 'replace' ? 'restore.overwrites' : 'restore.keeps', {
          name,
          date: taken,
        })}
      </p>
      {backup.size_bytes === undefined ? null : (
        <p className="text-muted-foreground">
          {t('restore.size', { size: formatBytes(backup.size_bytes) })}
        </p>
      )}
      {row.kind === 'database' ? (
        goal === 'replace' ? (
          <RestorePreviewPanel databaseName={row.name} backupId={backup.id} />
        ) : (
          <RestoreEstimateLine databaseName={row.name} />
        )
      ) : null}
      <div className="flex flex-wrap justify-end gap-2">
        <GoalAction
          key={`${backup.id}:${goal}`}
          row={row}
          backup={backup}
          goal={goal}
        />
      </div>
    </div>
  )
}

// ref: 3bc29fba989a
