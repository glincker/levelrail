import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { formatDate } from '../lib/format'
import { RestoreStatusCell } from './RestoreStatusCell'
import { HistoryLoadError } from './RestoreHistoryTable'
import type { BaseBackupHistoryRecord } from '../types/pitr'

interface PITRRestoreRecord {
  id: string
  status: string
  error?: string
  target_timestamp: string
  started_at: string
  finished_at?: string
}

export function BaseBackupHistoryTableView({
  history,
  isLoading,
  error,
}: {
  history: BaseBackupHistoryRecord[]
  isLoading: boolean
  error?: Error | null
}) {
  const { t } = useTranslation('backups')
  const columns = useMemo<ResponsiveColumn<BaseBackupHistoryRecord>[]>(
    () => [
      {
        id: 'status',
        header: 'Status',
        primary: true,
        cell: (r) => <RestoreStatusCell status={r.status} error={r.error} />,
      },
      {
        id: 'size',
        header: 'Size',
        cell: (r) => (
          <span className="text-muted-foreground">
            {r.size_bytes > 0
              ? `${(r.size_bytes / 1024 / 1024).toFixed(1)} MiB`
              : '-'}
          </span>
        ),
      },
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
    [],
  )
  const failure = error ? (
    <HistoryLoadError what="baseBackups" error={error} />
  ) : null
  if (isLoading || history.length === 0) {
    return failure
  }
  return (
    <>
      {failure}
      <ResponsiveTable
        rows={history}
        columns={columns}
        getRowId={(r) => r.id}
        ariaLabel={t('tables.pitrBackups')}
      />
    </>
  )
}

export function PITRRestoreHistoryTableView({
  history,
  isLoading,
  error,
}: {
  history: PITRRestoreRecord[]
  isLoading: boolean
  error?: Error | null
}) {
  const { t } = useTranslation('backups')
  const columns = useMemo<ResponsiveColumn<PITRRestoreRecord>[]>(
    () => [
      {
        id: 'status',
        header: 'Status',
        primary: true,
        cell: (r) => (
          <RestoreStatusCell
            status={r.status as 'running' | 'succeeded' | 'failed'}
            error={r.error}
          />
        ),
      },
      {
        id: 'target',
        header: 'Target time',
        cell: (r) => (
          <span className="text-muted-foreground">
            {formatDate(r.target_timestamp, '-')}
          </span>
        ),
      },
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
    [],
  )
  const failure = error ? <HistoryLoadError what="pitr" error={error} /> : null
  if (isLoading || history.length === 0) {
    return failure
  }
  return (
    <>
      {failure}
      <ResponsiveTable
        rows={history}
        columns={columns}
        getRowId={(r) => r.id}
        ariaLabel={t('tables.pitrRestores')}
      />
    </>
  )
}
