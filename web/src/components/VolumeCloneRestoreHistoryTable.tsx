import { Suspense, lazy, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { useVolumeCloneRestores } from '../queries/volumeCloneRestore'
import { formatDate } from '../lib/format'
import { appVolumePrefix, mountableLogicalName } from '../lib/volumeSwitch'
import { RestoreStatusCell } from './RestoreStatusCell'
import { useVolumeBackupHistory } from '../queries/volumeBackupHistory'
import { VolumeCloneRestoreDialog } from './VolumeCloneRestoreDialog'
import type { VolumeCloneRestoreRecord } from '../types/volumeCloneRestore'

const VolumeSwitchDialog = lazy(() =>
  import('./backups/VolumeSwitchPanel').then((m) => ({
    default: m.VolumeSwitchDialog,
  })),
)

// The new volume name is plain text: a standalone Docker volume has no detail
// page to link to.
export function VolumeCloneRestoreHistoryTable({
  appName,
  volumeName,
}: {
  appName: string
  volumeName: string
}) {
  const { t } = useTranslation('backups')
  const { data, isLoading, error } = useVolumeCloneRestores(appName, volumeName)
  const history = data ?? []
  const { data: backups } = useVolumeBackupHistory(appName, volumeName)
  const [chosen, setChosen] = useState<VolumeCloneRestoreRecord>()
  const [switched, setSwitched] = useState(false)

  const columns = useMemo<ResponsiveColumn<VolumeCloneRestoreRecord>[]>(
    () => [
      {
        id: 'status',
        header: t('restoreColumns.status'),
        primary: true,
        cell: (r) => <RestoreStatusCell status={r.status} error={r.error} />,
      },
      {
        id: 'new',
        header: t('restoreColumns.newVolume'),
        cell: (r) => (
          <span className="font-mono text-xs text-foreground">
            {r.new_volume_name}
          </span>
        ),
      },
      {
        id: 'backup',
        header: t('restoreColumns.fromBackup'),
        priority: 2,
        cell: (r) => (
          <span className="text-muted-foreground">{r.backup_history_id}</span>
        ),
      },
      {
        id: 'started',
        header: t('restoreColumns.started'),
        priority: 2,
        cell: (r) => (
          <span className="text-muted-foreground">
            {formatDate(r.started_at, '-')}
          </span>
        ),
      },
      {
        id: 'finished',
        header: t('restoreColumns.finished'),
        priority: 3,
        cell: (r) => (
          <span className="text-muted-foreground">
            {formatDate(r.finished_at, '-')}
          </span>
        ),
      },
      {
        id: 'use',
        header: t('useRestored.title'),
        cell: (r) => {
          if (r.status !== 'succeeded') return null
          if (!mountableLogicalName(appName, r.new_volume_name)) {
            return (
              <span className="text-xs text-muted-foreground">
                {t('useRestored.wrongName', {
                  prefix: appVolumePrefix(appName),
                })}
              </span>
            )
          }
          return (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                setChosen(r)
              }}
            >
              {t('useRestored.confirm')}
            </Button>
          )
        },
      },
    ],
    [appName, t],
  )

  const dialog = chosen ? (
    <Suspense fallback={null}>
      <VolumeSwitchDialog
        app={appName}
        volume={volumeName}
        restored={chosen.new_volume_name}
        restoreId={chosen.id}
        onSwitched={() => {
          setSwitched(true)
        }}
        onClose={() => {
          setChosen(undefined)
          // The section above keeps the detached volume selected, so start it afresh.
          if (switched) window.location.reload()
        }}
      />
    </Suspense>
  ) : null

  // A failed load must not look like "nothing was ever restored".
  const failure =
    error && !dialog ? (
      <p role="alert" className="text-sm text-destructive">
        {t('volumeRestore.loadError', { error: error.message })}
      </p>
    ) : null

  // Only the newest attempt: an older failure may already be superseded.
  const latest = history[0]
  const retryBackup =
    latest?.status === 'failed'
      ? backups?.find(
          (b) => b.id === latest.backup_history_id && b.status === 'succeeded',
        )
      : undefined

  // The dialog outlives the list: once switched, the old volume has no history to read.
  if (isLoading || history.length === 0) {
    return failure ?? dialog
  }

  return (
    <div className="flex flex-col gap-2">
      {failure}
      <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
        {t('restoreColumns.asNewVolume')}
      </h3>
      <ResponsiveTable
        rows={history}
        columns={columns}
        getRowId={(r) => r.id}
        ariaLabel={t('tables.cloneVolumes')}
        renderActions={
          retryBackup
            ? (r) =>
                r.id === latest?.id ? (
                  <VolumeCloneRestoreDialog
                    appName={appName}
                    volumeName={volumeName}
                    backup={retryBackup}
                  />
                ) : null
            : undefined
        }
      />
      {dialog}
    </div>
  )
}
