import { useTranslation } from 'react-i18next'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { useJobRuns } from '../queries/scheduledTasks'
import type {
  ScheduledTask,
  ScheduledTaskRunStatus,
} from '../types/scheduledTasks'
import { RunLogsDialog } from './JobRunsPanel'

const DEFAULT_DOTS = 20

function dotCount(): number {
  const raw = Number(import.meta.env.VITE_JOB_RUN_DOTS ?? DEFAULT_DOTS)
  return Number.isInteger(raw) && raw > 0 ? raw : DEFAULT_DOTS
}

// Skipped and replaced runs are expected policy outcomes, so they stay muted.
const DOT_CLASS: Partial<Record<ScheduledTaskRunStatus, string>> = {
  running: 'bg-primary motion-safe:animate-pulse',
  success: 'bg-emerald-500',
  failed: 'bg-destructive',
  timeout: 'bg-warning',
  missed: 'bg-warning',
  interrupted: 'bg-warning',
}

export function JobRunDots({
  appName,
  task,
}: {
  appName: string
  task: ScheduledTask
}) {
  const { t } = useTranslation('jobs')
  const { data } = useJobRuns(appName, task.id, '')
  const runs = (data ?? []).slice(0, dotCount()).reverse()
  if (runs.length === 0) {
    return <span className="text-xs text-muted-foreground">-</span>
  }
  return (
    <ul
      className="relative z-10 flex max-w-60 flex-wrap"
      aria-label={t('dots.label', { name: task.name || t('unnamed') })}
    >
      {runs.map((run) => {
        const label = t('dots.run', {
          status: t(`status.${run.status}`),
          time: formatDateTime(new Date(run.started_at)),
        })
        return (
          <li key={run.id}>
            <RunLogsDialog
              appName={appName}
              run={run}
              trigger={
                <button
                  type="button"
                  aria-label={label}
                  title={label}
                  className="flex h-6 w-3 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      'size-2 rounded-full',
                      DOT_CLASS[run.status] ?? 'bg-muted-foreground/40',
                    )}
                  />
                </button>
              }
            />
          </li>
        )
      })}
    </ul>
  )
}

// ref: 93ad8f120ee5
