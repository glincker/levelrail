import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes, formatDate } from '../../../lib/format'
import type { CoverageRow } from '../../../types/backupCoverage'
import type { BackupStatus } from '../../../types/backupHistory'
import { useRowHistory } from '../restore/useRowHistory'

const SHOWN = 5

const VARIANT: Record<BackupStatus, 'default' | 'muted' | 'destructive'> = {
  succeeded: 'default',
  running: 'muted',
  canceled: 'muted',
  failed: 'destructive',
}

/** RecentRuns lists the newest backup attempts of one resource. */
export function RecentRuns({ row }: { row: CoverageRow }) {
  const { t } = useTranslation('backupsToday')
  const history = useRowHistory(row)
  if (history.isError) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }
  if (!history.data) return <Skeleton className="h-16 w-full" />
  if (history.data.length === 0) return null
  return (
    <section className="space-y-1">
      <h3 className="text-sm font-medium">{t('panel.recent')}</h3>
      <ul aria-label={t('panel.recent')} className="space-y-1 text-sm">
        {history.data.slice(0, SHOWN).map((run) => (
          <li key={run.id} className="space-y-0.5">
            <div className="flex items-center gap-2">
              <Badge variant={VARIANT[run.status]}>
                {t(`panel.run.${run.status}`)}
              </Badge>
              <span className="flex-1">{formatDate(run.started_at, '-')}</span>
              {run.size_bytes ? (
                <span className="text-muted-foreground">
                  {formatBytes(run.size_bytes)}
                </span>
              ) : null}
            </div>
            {run.status === 'failed' && (run.guidance ?? run.error) ? (
              <p className="text-xs text-muted-foreground">
                {run.guidance ?? run.error}
              </p>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: a4207527bea0
