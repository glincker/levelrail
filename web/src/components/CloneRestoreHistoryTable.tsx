import { Suspense, lazy, useMemo, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { useBackupHistory } from '../queries/backupHistory'
import { useCloneRestores } from '../queries/cloneRestore'
import { BackupSourceRef } from './BackupSourceRef'
import { formatDate } from '../lib/format'
import { RestoreStatusCell } from './RestoreStatusCell'
import { HistoryLoadError } from './RestoreHistoryTable'
import { CloneRestoreDialog } from './CloneRestoreDialog'
import type { CloneRestoreRecord } from '../types/cloneRestore'

const DatabaseSwitchDialog = lazy(() =>
  import('./databases/DatabaseSwitchDialog').then((m) => ({
    default: m.DatabaseSwitchDialog,
  })),
)

// Rendered only once a clone-restore has been triggered. The new database row
// exists as soon as the attempt starts, so its link is never dead.
export function CloneRestoreHistoryTable({
  databaseName,
}: {
  databaseName: string
}) {
  const { t } = useTranslation('backups')
  const { t: tDb } = useTranslation(['databases', 'databaseSwitch'])
  const [target, setTarget] = useState<string>()
  const { data, isLoading, error } = useCloneRestores(databaseName)
  const history = data ?? []
  const { data: backups } = useBackupHistory(databaseName)

  const columns = useMemo<ResponsiveColumn<CloneRestoreRecord>[]>(
    () => [
      {
        id: 'status',
        header: t('restoreColumns.status'),
        primary: true,
        cell: (r) => <RestoreStatusCell status={r.status} error={r.error} />,
      },
      {
        id: 'new',
        header: t('restoreColumns.newDatabase'),
        cell: (r) => (
          <Link
            to="/databases/$name"
            params={{ name: r.new_database_name }}
            className="text-primary underline underline-offset-2"
          >
            {r.new_database_name}
          </Link>
        ),
      },
      {
        id: 'backup',
        header: t('restoreColumns.fromBackup'),
        priority: 2,
        cell: (r) => (
          <BackupSourceRef id={r.backup_history_id} backups={backups} />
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
        id: 'move',
        header: tDb('databaseSwitch:column'),
        cell: (r) =>
          r.status === 'succeeded' ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                setTarget(r.new_database_name)
              }}
            >
              {tDb('databaseSwitch:open')}
            </Button>
          ) : null,
      },
    ],
    [backups, tDb, t],
  )

  const failure = error ? (
    <HistoryLoadError what="clones" error={error} />
  ) : null
  // Only the newest attempt: an older failure may already be superseded.
  const latest = history[0]
  const retryBackup =
    latest?.status === 'failed'
      ? backups?.find(
          (b) => b.id === latest.backup_history_id && b.status === 'succeeded',
        )
      : undefined

  let content: ReactNode = failure
  if (!isLoading && history.length > 0) {
    content = (
      <div className="flex flex-col gap-2">
        {failure}
        <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('restoreColumns.asNewDatabase')}
        </h3>
        <ResponsiveTable
          rows={history}
          columns={columns}
          getRowId={(r) => r.id}
          ariaLabel={t('tables.cloneDatabases')}
          renderActions={
            retryBackup
              ? (r) =>
                  r.id === latest?.id ? (
                    <CloneRestoreDialog
                      databaseName={databaseName}
                      backup={retryBackup}
                    />
                  ) : null
              : undefined
          }
        />
      </div>
    )
  }

  // The dialog stays mounted whatever a refetch returns: it may be moving apps.
  return (
    <>
      {content}
      {target ? (
        <Suspense fallback={null}>
          <DatabaseSwitchDialog
            from={databaseName}
            to={target}
            onClose={() => {
              setTarget(undefined)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
