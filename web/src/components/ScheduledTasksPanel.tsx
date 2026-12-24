import { lazy, Suspense, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CountdownGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { nextRunDisplay } from '../lib/nextRun'
import { jobErrorMessage } from '../lib/jobAccess'
import { HistoryKeptCard } from './HistoryKeptCard'
import { JobDialog } from './JobDialog'
import { JobRunDots } from './JobRunDots'
import { JobRunsPanel } from './JobRunsPanel'
import { guardsSummaryParts } from '../lib/jobGuards'
import { JobStatusBadge } from './JobStatusBadge'
import { DeleteScheduledTaskDialog } from './DeleteScheduledTaskDialog'
import { RunScheduledTaskButton } from './RunScheduledTaskButton'
import {
  useScheduledTasks,
  useSetScheduledTaskEnabled,
} from '../queries/scheduledTasks'
import type { BulkJobsMode } from './schedules/JobsBulkToggleDialog'
import type { ScheduledTask } from '../types/scheduledTasks'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Spark section loads on demand to stay inside the route chunk budget.
const SparkJobsPanel = lazy(() => import('./SparkJobsPanel'))
const JobsBulkToggleDialog = lazy(() =>
  import('./schedules/JobsBulkToggleDialog').then((m) => ({
    default: m.JobsBulkToggleDialog,
  })),
)

function jobTarget(task: ScheduledTask): string {
  if (task.mode === 'http' && task.http) {
    return `${task.http.method ?? 'POST'} ${task.http.path}${task.http.background ? ' (background)' : ''}`
  }
  return task.command.join(' ')
}

function jobLabel(task: ScheduledTask): string {
  return task.name || jobTarget(task)
}

function GuardsSummary({ task }: { task: ScheduledTask }) {
  const { t } = useTranslation('jobs')
  const parts = guardsSummaryParts(task)
  if (parts.length === 0) return null
  return (
    <span className="text-xs text-muted-foreground">
      {parts
        .map((p) =>
          t(`guards.summary.${p.key}`, { seconds: p.seconds, count: p.count }),
        )
        .join(' · ')}
    </span>
  )
}

function LastRunCell({ task }: { task: ScheduledTask }) {
  const { t } = useTranslation('jobs')
  if (task.running_since) {
    return <JobStatusBadge status="running" />
  }
  if (!task.last_run_at || !task.last_run_status) {
    return (
      <div className="flex flex-col gap-1">
        <span className="text-muted-foreground">{t('neverRun')}</span>
        <GuardsSummary task={task} />
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-1">
      <JobStatusBadge status={task.last_run_status} />
      <span className="text-xs text-muted-foreground">
        {formatDateTime(new Date(task.last_run_at))}
      </span>
      {task.consecutive_failures > 0 ? (
        <span className="text-xs text-destructive">
          {t('failedInARow', { count: task.consecutive_failures })}
        </span>
      ) : null}
      {(task.consecutive_missed ?? 0) > 0 ? (
        <span className="text-xs text-warning">
          {t('missedInARow', { count: task.consecutive_missed })}
        </span>
      ) : null}
      <GuardsSummary task={task} />
    </div>
  )
}

function NextRunCell({ task }: { task: ScheduledTask }) {
  const { t } = useTranslation('jobs')
  if (task.after_job) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('chain.onSuccess')}
      </span>
    )
  }
  if (!task.enabled || !task.next_run_at) {
    return <span className="text-xs text-muted-foreground">-</span>
  }
  const shown = nextRunDisplay(task.next_run_at)
  if (shown) {
    return <span className="text-xs text-muted-foreground">{shown}</span>
  }
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            tabIndex={0}
            className="cursor-help text-xs text-muted-foreground underline decoration-dotted underline-offset-4"
          >
            {t('nextRunNever')}
          </span>
        }
      />
      <TooltipContent>{t('nextRunNeverHint')}</TooltipContent>
    </Tooltip>
  )
}

// EnabledToggle uses the enable and disable actions, not the edit PUT, so
// pausing a job needs only write access.
function EnabledToggle({
  appName,
  task,
}: {
  appName: string
  task: ScheduledTask
}) {
  const { t } = useTranslation('jobs')
  const setEnabled = useSetScheduledTaskEnabled(appName)

  return (
    <Switch
      aria-label={t('toggle.label', { name: jobLabel(task) })}
      checked={task.enabled}
      disabled={setEnabled.isPending}
      onCheckedChange={(checked) => {
        setEnabled.mutate(
          { id: task.id, enabled: checked },
          {
            onError: (error) => {
              toast.add({
                title: jobErrorMessage(error, t('accessRule')),
                type: 'error',
              })
            },
          },
        )
      }}
    />
  )
}

// ScheduledTasksPanel is the app's Jobs tab: the job list with its
// schedule, mode and live state, then the app-wide run history.
export function ScheduledTasksPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('jobs')
  const { data, isLoading, error } = useScheduledTasks(appName)
  const tasks = data ?? []
  // Keyed by app, so an open dialog never carries over to another one.
  const [bulk, setBulk] = useState<{ app: string; mode: BulkJobsMode }>()
  const runsRef = useRef<HTMLDivElement>(null)
  const columns = useMemo<ResponsiveColumn<ScheduledTask>[]>(
    () => [
      {
        id: 'job',
        header: t('columns.job'),
        primary: true,
        cell: (task) => (
          <div className="flex flex-col gap-0.5">
            <span className="flex flex-wrap items-center gap-1.5 text-sm font-medium text-foreground">
              {task.name || t('unnamed')}
              {task.source === 'spec' ? (
                <Badge variant="muted" title={t('specManagedHint')}>
                  {t('specManaged')}
                </Badge>
              ) : null}
            </span>
            <span className="truncate font-mono text-xs text-muted-foreground">
              <ClipReveal text={jobTarget(task)} />
              {jobTarget(task)}
            </span>
          </div>
        ),
      },
      {
        id: 'lastRun',
        header: t('columns.lastRun'),
        cell: (task) => <LastRunCell task={task} />,
      },
      {
        id: 'recent',
        header: t('columns.recent'),
        priority: 2,
        cell: (task) => <JobRunDots appName={appName} task={task} />,
      },
      {
        id: 'enabled',
        header: t('columns.enabled'),
        cell: (task) => <EnabledToggle appName={appName} task={task} />,
      },
      {
        id: 'schedule',
        header: t('columns.schedule'),
        priority: 2,
        cell: (task) =>
          task.after_job ? (
            <Badge variant="outline">
              {t('chain.after', {
                name: task.after_job_name || task.after_job,
              })}
            </Badge>
          ) : (
            <span className="font-mono text-xs text-muted-foreground">
              {task.schedule}
              {task.timezone && task.timezone !== 'UTC' ? (
                <span className="block font-sans">{task.timezone}</span>
              ) : null}
            </span>
          ),
      },
      {
        id: 'nextRun',
        header: t('columns.nextRun'),
        priority: 2,
        cell: (task) => <NextRunCell task={task} />,
      },
      {
        id: 'mode',
        header: t('columns.mode'),
        priority: 3,
        cell: (task) => (
          <span className="text-xs text-muted-foreground">
            {t(`mode.${task.mode ?? 'exec'}`)}
          </span>
        ),
      },
    ],
    [appName, t],
  )

  return (
    <div className="space-y-4">
      <section className="rounded-lg border border-border p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
              <CountdownGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
              {t('title')}
            </h2>
            <p className="mt-1 max-w-2xl text-xs text-muted-foreground">
              {t('description')}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {tasks.length > 0 ? (
              <>
                <Button
                  type="button"
                  variant="outline"
                  disabled={!tasks.some((task) => task.enabled)}
                  onClick={() => setBulk({ app: appName, mode: 'pause' })}
                >
                  {t('bulk.pauseAll')}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={tasks.every((task) => task.enabled)}
                  onClick={() => setBulk({ app: appName, mode: 'enable' })}
                >
                  {t('bulk.turnOn')}
                </Button>
              </>
            ) : null}
            <JobDialog appName={appName} jobs={tasks} />
          </div>
        </div>

        <div className="mt-3">
          {isLoading ? (
            <TableSkeleton columnCount={7} rowCount={3} />
          ) : error ? (
            <p className="text-sm text-destructive">{error.message}</p>
          ) : tasks.length === 0 ? (
            <EmptyState
              icon={<CountdownGlassIcon className="size-6" />}
              title={t('empty.title')}
              description={t('empty.description')}
              action={<JobDialog appName={appName} jobs={tasks} />}
            />
          ) : (
            <ResponsiveTable
              rows={tasks}
              columns={columns}
              getRowId={(task) => task.id}
              ariaLabel={t('title')}
              renderActions={(task) => (
                <span className="flex flex-wrap justify-end gap-2">
                  <RunScheduledTaskButton appName={appName} task={task} />
                  <JobDialog appName={appName} task={task} jobs={tasks} />
                  <DeleteScheduledTaskDialog appName={appName} task={task} />
                </span>
              )}
            />
          )}
        </div>
      </section>

      <Suspense fallback={null}>
        <SparkJobsPanel appName={appName} />
      </Suspense>

      <HistoryKeptCard />

      {tasks.length > 0 ? (
        <div ref={runsRef}>
          <JobRunsPanel appName={appName} />
        </div>
      ) : null}

      {bulk?.app === appName ? (
        <Suspense fallback={null}>
          <JobsBulkToggleDialog
            key={appName}
            appName={appName}
            initialMode={bulk.mode}
            jobLabel={jobLabel}
            onClose={() => setBulk(undefined)}
            onSeeRuns={() => {
              setBulk(undefined)
              requestAnimationFrame(() => runsRef.current?.scrollIntoView())
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
