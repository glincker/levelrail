import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import type { Tone } from '@/components/kit/tone'
import { formatDateTime } from '@/lib/formatDate'
import {
  isUnclearRun,
  useSqlScheduleRuns,
  type SqlRun,
  type SqlRunStatus,
} from '../../queries/sqlSchedules'
import { ResultGrid } from './ResultGrid'

const RUN_TONE: Record<SqlRunStatus, Tone> = {
  running: 'info',
  succeeded: 'success',
  failed: 'danger',
  timed_out: 'danger',
  unknown: 'warning',
  interrupted: 'warning',
  skipped: 'neutral',
  missed: 'neutral',
}

export function SqlRunBadge({ status }: { status: SqlRunStatus }) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  return (
    <StatusBadge
      tone={RUN_TONE[status]}
      label={t(`sqlSchedules:status.${status}`)}
    />
  )
}

function RunRow({ run, writes }: { run: SqlRun; writes: boolean }) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  const [open, setOpen] = useState(false)
  const sample = run.first_rows
  return (
    <li className="space-y-1.5 px-3 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <time dateTime={run.due_at} className="tabular-nums">
          {formatDateTime(run.due_at)}
        </time>
        <SqlRunBadge status={run.status} />
        {run.status === 'running' ? null : (
          <span className="text-xs text-muted-foreground tabular-nums">
            {t('viewer.console.elapsed', { ms: run.duration_ms })}
          </span>
        )}
        {run.row_count === undefined ? null : (
          <span className="text-xs text-muted-foreground tabular-nums">
            {t(
              run.truncated ? 'sqlSchedules:rowsAtLeast' : 'sqlSchedules:rows',
              { rows: run.row_count },
            )}
          </span>
        )}
        {sample ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="ml-auto"
            aria-expanded={open}
            onClick={() => {
              setOpen((v) => !v)
            }}
          >
            {open ? t('sqlSchedules:hideRows') : t('sqlSchedules:showRows')}
          </Button>
        ) : null}
      </div>
      {run.reason ? (
        <p className="text-xs text-muted-foreground">{run.reason}</p>
      ) : null}
      {writes && isUnclearRun(run) ? (
        <p className="text-xs text-warning">{t('sqlSchedules:checkData')}</p>
      ) : null}
      {open && sample ? (
        <ResultGrid
          columns={sample.columns}
          rows={sample.rows ?? []}
          className="max-h-60"
        />
      ) : null}
    </li>
  )
}

/** The kept runs of one schedule, newest first, with the first rows of each on request. */
export function SqlRunHistory({
  databaseName,
  scheduleId,
  writes,
}: {
  databaseName: string
  scheduleId: string
  writes: boolean
}) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  const runs = useSqlScheduleRuns(databaseName, scheduleId)
  if (runs.isPending) return <Skeleton className="h-16 w-full" />
  if (runs.isError) {
    return (
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <p role="alert" className="text-destructive">
          {runs.error.message}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void runs.refetch()
          }}
        >
          {t('sqlSchedules:retryLoad')}
        </Button>
      </div>
    )
  }
  if (runs.data.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('sqlSchedules:noRuns')}
      </p>
    )
  }
  return (
    <ul
      aria-label={t('sqlSchedules:history')}
      className="max-h-96 divide-y divide-border/60 overflow-auto rounded-lg border border-border"
    >
      {runs.data.map((run) => (
        <RunRow key={run.id} run={run} writes={writes} />
      ))}
    </ul>
  )
}

// ref: 4dba5b4dfa92
