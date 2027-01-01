import { useMemo, type ReactNode } from 'react'
import { ExportCsvButton } from '@/components/export/ExportCsvButton'
import { RestoreBackupDialog } from './RestoreBackupDialog'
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

// A failed load must not look like "nothing was ever restored".
export function HistoryLoadError({
  what,
  error,
}: {
  what: 'restores' | 'clones' | 'pitr' | 'baseBackups' | 'status'
  error: Error
}) {
  const { t } = useTranslation('restoreVerification')
  return (
    <p role="alert" className="text-sm text-destructive">
      {t(`load.${what}`, { error: error.message })}
    </p>
  )
}

// Shared by a database's restore attempts and AppVolumeBackupsSection's volume
// restores; rendered only once a restore has ever been triggered.
export function RestoreHistoryTableView({
  history,
  isLoading,
  error,
  databaseName,
  backups,
  renderRetry,
}: {
  databaseName?: string
  backups?: BackupHistoryRecord[]
  history: RestoreHistoryRecord[]
  isLoading: boolean
  error: Error | null
  renderRetry?: (backup: BackupHistoryRecord) => ReactNode
}) {
  const { t: tp } = useTranslation('panelCopy')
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

  const failure = error ? (
    <HistoryLoadError what="restores" error={error} />
  ) : null
  if (isLoading || history.length === 0) {
    return failure
  }

  // Only the newest attempt: an older failure may already be superseded.
  const latest = history[0]
  const retryBackup =
    renderRetry &&
    (latest?.status === 'failed' || latest?.status === 'canceled')
      ? backups?.find(
          (b) => b.id === latest.backup_history_id && b.status === 'succeeded',
        )
      : undefined
  const running = history.some((r) => r.status === 'running')

  return (
    <div className="flex flex-col gap-2">
      {failure}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {tp('more.restores')}
        </h3>
        <ExportCsvButton
          filename={
            databaseName ? `${databaseName}-restores.csv` : 'restores.csv'
          }
          rows={() => [
            ['Status', 'From backup', 'Started', 'Finished'],
            ...history.map((r) => [
              r.status,
              r.backup_history_id,
              r.started_at ?? '',
              r.finished_at ?? '',
            ]),
          ]}
        />
      </div>
      <ResponsiveTable
        rows={history}
        columns={columns}
        getRowId={(r) => r.id}
        ariaLabel={t('tables.restores')}
        renderActions={
          running || retryBackup
            ? (r) => {
                if (r.status === 'running') {
                  return <CancelRunButton kind="restore" id={r.id} />
                }
                return retryBackup && r.id === latest?.id
                  ? renderRetry?.(retryBackup)
                  : null
              }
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
      renderRetry={(backup) => (
        <RestoreBackupDialog databaseName={databaseName} backup={backup} />
      )}
    />
  )
}
