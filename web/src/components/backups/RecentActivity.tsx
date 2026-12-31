import { LoadError } from '@/components/LoadError'
import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatBytes, formatDate } from '../../lib/format'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import {
  ALL_BACKUP_HISTORY_PAGE_SIZE,
  allBackupHistoryKeys,
  fetchAllBackupHistory,
  useAllBackupHistory,
} from '../../queries/allBackupHistory'
import { useTriggerBackup } from '../../queries/backupHistory'
import { useTriggerVolumeBackup } from '../../queries/volumeBackupHistory'
import { useAbilities } from '@/hooks/useAbilities'
import { RetryBackupButton } from '../BackupsSection'
import { RestoreStatusCell } from '../RestoreStatusCell'
import { CancelRunButton } from './CancelRunButton'
import {
  AnyBackupDeleteDialog,
  AnyBackupDownloadLink,
  AnyBackupVerificationBadge,
} from '../AnyBackupActions'
import type { BackupHistoryRecord } from '../../types/backupHistory'

function ResourceLink({ backup }: { backup: BackupHistoryRecord }) {
  if (backup.resource_kind === 'volume') {
    return (
      <Link
        to="/apps/$name/volumes"
        params={{ name: backup.service_name ?? '' }}
        className="text-foreground underline-offset-2 hover:underline"
      >
        {backup.service_name}/{backup.volume_name}
      </Link>
    )
  }
  return (
    <Link
      to="/databases/$name/overview"
      params={{ name: backup.database_name ?? '' }}
      className="text-foreground underline-offset-2 hover:underline"
    >
      {backup.database_name}
    </Link>
  )
}

const resourceKey = (b: BackupHistoryRecord) =>
  b.resource_kind === 'volume'
    ? `volume/${b.service_name ?? ''}/${b.volume_name ?? ''}`
    : `database/${b.database_name ?? ''}`

// Size change against the previous successful run of the same resource.
function sizeChange(
  history: BackupHistoryRecord[],
  b: BackupHistoryRecord,
): number | undefined {
  if (b.status !== 'succeeded' || !b.size_bytes) return undefined
  const prev = history
    .slice(history.indexOf(b) + 1)
    .find((p) => resourceKey(p) === resourceKey(b) && p.status === 'succeeded')
  if (!prev?.size_bytes) return undefined
  return (b.size_bytes - prev.size_bytes) / prev.size_bytes
}

function RetryRow({
  backup,
  trigger,
}: {
  backup: BackupHistoryRecord
  trigger: ReturnType<typeof useTriggerBackup>
}) {
  const queryClient = useQueryClient()
  useEffect(() => {
    if (trigger.isSuccess) {
      void queryClient.invalidateQueries({
        queryKey: allBackupHistoryKeys.list(),
      })
    }
  }, [trigger.isSuccess, queryClient])
  return <RetryBackupButton targetId={backup.target_id} trigger={trigger} />
}

function DatabaseRetry({ backup }: { backup: BackupHistoryRecord }) {
  const trigger = useTriggerBackup(backup.database_name ?? '')
  return <RetryRow backup={backup} trigger={trigger} />
}

function VolumeRetry({ backup }: { backup: BackupHistoryRecord }) {
  const trigger = useTriggerVolumeBackup(
    backup.service_name ?? '',
    backup.volume_name ?? '',
  )
  return <RetryRow backup={backup} trigger={trigger} />
}

const PREVIEW_ROWS = 5

function ActivityTable() {
  const { t, i18n } = useTranslation('backups')
  const first = useAllBackupHistory()
  const [more, setMore] = useState<BackupHistoryRecord[]>([])
  const [loadingMore, setLoadingMore] = useState(false)
  const [exhausted, setExhausted] = useState(false)
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null)
  const targets = useBackupTargetsOptional().data ?? []
  const history = [...(first.data ?? []), ...more]
  const [failedOnly, setFailedOnly] = useState(false)
  const [showAll, setShowAll] = useState(false)
  const { can } = useAbilities()
  const rows = failedOnly
    ? history.filter((b) => b.status === 'failed')
    : history
  // Only a resource's newest attempt is retryable, so old failures do not re-run.
  const canRetry = (b: BackupHistoryRecord) =>
    b.status === 'failed' &&
    can('write:sensitive') &&
    targets.some((x) => x.id === b.target_id) &&
    history.find((h) => resourceKey(h) === resourceKey(b)) === b
  const percent = new Intl.NumberFormat(i18n.language, {
    style: 'percent',
    signDisplay: 'exceptZero',
    maximumFractionDigits: 0,
  })
  const targetName = (id: string) =>
    targets.find((x) => x.id === id)?.name ?? t('activity.deletedTarget')

  async function loadMore() {
    const oldest = history[history.length - 1]
    if (!oldest) return
    setLoadingMore(true)
    setLoadMoreError(null)
    try {
      const next = await fetchAllBackupHistory({ before: oldest.started_at })
      setMore((prev) => [...prev, ...next])
      if (next.length < ALL_BACKUP_HISTORY_PAGE_SIZE) setExhausted(true)
    } catch (err) {
      setLoadMoreError(
        err instanceof Error ? err.message : t('activity.loadFailed'),
      )
    } finally {
      setLoadingMore(false)
    }
  }

  const columns: ResponsiveColumn<BackupHistoryRecord>[] = [
    {
      id: 'resource',
      header: t('activity.resource'),
      primary: true,
      cell: (b) => <ResourceLink backup={b} />,
    },
    {
      id: 'status',
      header: t('activity.status'),
      cell: (b) => <RestoreStatusCell status={b.status} error={b.error} />,
    },
    {
      id: 'kind',
      header: t('activity.kind'),
      priority: 2,
      cell: (b) => (
        <Badge variant="outline">
          {t(
            `row.kind.${b.resource_kind === 'volume' ? 'volume' : 'database'}`,
          )}
        </Badge>
      ),
    },
    {
      id: 'target',
      header: t('activity.target'),
      priority: 2,
      cell: (b) => targetName(b.target_id),
    },
    {
      id: 'size',
      header: t('activity.size'),
      priority: 3,
      cell: (b) => {
        const change = sizeChange(history, b)
        return (
          <span className="text-muted-foreground">
            {b.status === 'running' ? '-' : formatBytes(b.size_bytes)}
            {change !== undefined ? (
              <span className="block text-xs">
                {t('activity.sizeChange', { change: percent.format(change) })}
              </span>
            ) : null}
          </span>
        )
      },
    },
    {
      id: 'started',
      header: t('activity.started'),
      priority: 3,
      cell: (b) => (
        <span className="text-muted-foreground">
          {formatDate(b.started_at, '-')}
        </span>
      ),
    },
    {
      id: 'verification',
      header: t('activity.verification'),
      priority: 3,
      cell: (b) =>
        b.status === 'succeeded' ? (
          <AnyBackupVerificationBadge backup={b} />
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
  ]

  if (first.isPending) return <TableSkeleton columnCount={8} rowCount={4} />
  if (first.isError) {
    return (
      <LoadError error={first.error} onRetry={() => void first.refetch()} />
    )
  }
  if (history.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t('activity.empty')}</p>
    )
  }
  const canLoadMore =
    !exhausted && first.data.length >= ALL_BACKUP_HISTORY_PAGE_SIZE

  return (
    <div className="space-y-3">
      <Button
        type="button"
        size="sm"
        variant={failedOnly ? 'default' : 'outline'}
        aria-pressed={failedOnly}
        onClick={() => {
          setFailedOnly((v) => !v)
        }}
      >
        {t('activity.failedOnly')}
      </Button>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('activity.noFailed')}
        </p>
      ) : null}
      <ResponsiveTable
        rows={showAll ? rows : rows.slice(0, PREVIEW_ROWS)}
        columns={columns}
        getRowId={(b) => b.id}
        ariaLabel={t('tables.activity')}
        renderActions={(b) => (
          <div className="flex items-center gap-2">
            {canRetry(b) ? (
              b.resource_kind === 'volume' ? (
                <VolumeRetry backup={b} />
              ) : (
                <DatabaseRetry backup={b} />
              )
            ) : null}
            {b.status === 'succeeded' ? (
              <AnyBackupDownloadLink backup={b} />
            ) : null}
            {b.status === 'running' ? (
              <CancelRunButton kind="backup" id={b.id} />
            ) : (
              <AnyBackupDeleteDialog backup={b} />
            )}
          </div>
        )}
      />
      {loadMoreError ? (
        <p className="text-sm text-destructive">{loadMoreError}</p>
      ) : null}
      {rows.length > PREVIEW_ROWS || canLoadMore ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={showAll}
          onClick={() => {
            setShowAll((v) => !v)
          }}
        >
          {showAll ? t('activity.showLatest') : t('activity.showAll')}
        </Button>
      ) : null}
      {showAll && canLoadMore ? (
        <Button
          type="button"
          variant="outline"
          disabled={loadingMore}
          onClick={() => {
            void loadMore()
          }}
        >
          {loadingMore ? t('activity.loading') : t('activity.loadOlder')}
        </Button>
      ) : null}
    </div>
  )
}

/** RecentActivity is the every-attempt history, latest rows first. */
export function RecentActivity() {
  const { t } = useTranslation('backups')
  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-baseline gap-2">
        <h2 className="text-base font-medium">{t('activity.title')}</h2>
        <p className="text-sm text-muted-foreground">
          {t('activity.subtitle')}
        </p>
      </div>
      <ActivityTable />
    </section>
  )
}
