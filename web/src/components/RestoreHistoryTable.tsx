import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { useBackupHistory } from '../queries/backupHistory'
import { useRestoreHistory } from '../queries/restoreHistory'
import { BackupSourceRef } from './BackupSourceRef'
import type { BackupHistoryRecord } from '../types/backupHistory'
import { formatDate } from '../lib/format'
import { CancelRunButton } from './backups/CancelRunButton'
import { RestoreStatusCell } from './RestoreStatusCell'
import { RestoreVerificationCell } from './RestoreVerificationCell'
import type { RestoreHistoryRecord } from '../types/restoreHistory'

// Shared by a database's restore attempts and AppVolumeBackupsSection's volume
// restores; rendered only once a restore has ever been triggered.
export function RestoreHistoryTableView({
  history,
  isLoading,
  error,
  databaseName,
  backups,
}: {
  databaseName?: string
  backups?: BackupHistoryRecord[]
  history: RestoreHistoryRecord[]
  isLoading: boolean
  error: Error | null
}) {
  const { t } = useTranslation('backups')
  const { t: tv } = useTranslation('restoreVerification')
  const columns = useMemo<ResponsiveColumn<RestoreHistoryRecord>[]>(
    () => [
      {
        id: 'status',
        header: 'Status',
        primary: true,
        cell: (r) => <RestoreStatusCell status={r.status} error={r.error} />,
      },
      {
        id: 'backup',
        header: 'From backup',
        cell: (r) => (
          <BackupSourceRef id={r.backup_history_id} backups={backups} />
        ),
      },
      ...(databaseName
        ? [
            {
              id: 'verification',
              header: tv('header'),
              cell: (r: RestoreHistoryRecord) => (
                <RestoreVerificationCell
                  databaseName={databaseName}
                  restoreId={r.id}
                  finished={r.status === 'succeeded'}
                />
              ),
            },
          ]
        : []),
      {
        id: 'started',
        header: 'Started',
        priority: 2,
        cell: (r) => (
          <span className="text-muted-foreground">
            {formatDate(r.started_at, '-')}
          </span>
        ),
      },
      {
        id: 'finished',
        header: 'Finished',
        priority: 3,
        cell: (r) => (
          <span className="text-muted-foreground">
            {formatDate(r.finished_at, '-')}
          </span>
        ),
      },
    ],
    [databaseName, tv, backups],
  )

  if (isLoading || history.length === 0) {
    return null
  }
  if (error) {
    return <p className="text-sm text-destructive">{error.message}</p>
  }

  return (
    <div className="flex flex-col gap-2">
      <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
        Restores
      </h3>
      <ResponsiveTable
        rows={history}
        columns={columns}
        getRowId={(r) => r.id}
        ariaLabel={t('tables.restores')}
        renderActions={
          history.some((r) => r.status === 'running')
            ? (r) =>
                r.status === 'running' ? (
                  <CancelRunButton kind="restore" id={r.id} />
                ) : null
            : undefined
        }
      />
    </div>
  )
}

export function RestoreHistoryTable({
  databaseName,
}: {
  databaseName: string
}) {
  const { data, isLoading, error } = useRestoreHistory(databaseName)
  const { data: backups } = useBackupHistory(databaseName)
  return (
    <RestoreHistoryTableView
      history={data ?? []}
      databaseName={databaseName}
      backups={backups}
      isLoading={isLoading}
      error={error}
    />
  )
}
