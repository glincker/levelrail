import { ListKeyboardHint } from './ListKeyboardHint'
import { useListKeyboard } from '../hooks/useListKeyboard'
import { lazy, Suspense, useMemo, useRef, useState, useCallback } from 'react'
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
import { cronWords } from '../lib/cronWords'
import { jobErrorMessage } from '../lib/jobAccess'
import { ExportCsvButton } from './export/ExportCsvButton'
import { HistoryKeptCard } from './HistoryKeptCard'
import { JobDialog } from './JobDialog'
import { JobCreatedNotice } from './JobDialogExtras'
import { JobRunDots } from './JobRunDots'
import { JobRunsPanel, LoadError } from './JobRunsPanel'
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

const CrontabImportDialog = lazy(() =>
  import('./CrontabImportDialog').then((m) => ({
    default: m.CrontabImportDialog,
  })),
)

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

function LastRunCell({
  task,
  onOpenHistory,
}: {
  task: ScheduledTask
  onOpenHistory: () => void
}) {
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
        <button
          type="button"
          className="w-fit cursor-pointer rounded-sm text-left text-xs text-destructive underline underline-offset-2 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          onClick={onOpenHistory}
        >
          {t('failedInARow', { count: task.consecutive_failures })}
        </button>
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

function ScheduleCell({ task }: { task: ScheduledTask }) {
  const { t, i18n } = useTranslation('jobs')
  const words = cronWords(task.schedule, i18n.language)
  return (
    <span className="text-xs text-muted-foreground">
      {words ? (
        <span className="block text-foreground">
          {t(`cronWords.${words.key}`, words.values)}
        </span>
      ) : null}
      <span className="block font-mono">{task.schedule}</span>
      <span className="block">{task.timezone || 'UTC'}</span>
    </span>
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
  const { t: tImport } = useTranslation('cronImport')
  const [importing, setImporting] = useState<string>()
  const { data, isLoading, error, refetch } = useScheduledTasks(appName)
  const tasks = data ?? []
  // Keyed by app, so an open dialog never carries over to another one.
  const [bulk, setBulk] = useState<{ app: string; mode: BulkJobsMode }>()
  const runsRef = useRef<HTMLDivElement>(null)
  // Held here, so the notice survives the empty state's dialog unmounting.
  const [created, setCreated] = useState<{
    from: string
    app: string
    task: ScheduledTask
  }>()
  const onCreated = (task: ScheduledTask, app: string) => {
    setCreated({ from: appName, app, task })
  }
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const [historyJob, setHistoryJob] = useState<{ app: string; id: string }>()
  const openHistory = useCallback(
    (id: string) => {
      setHistoryJob({ app: appName, id })
      runsRef.current?.scrollIntoView({ block: 'start' })
    },
    [appName],
  )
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
              {task.command_withheld && task.mode !== 'http'
                ? t('commandWithheld')
                : jobTarget(task)}
            </span>
          </div>
        ),
      },
      {
        id: 'lastRun',
        header: t('columns.lastRun'),
        cell: (task) => (
          <LastRunCell task={task} onOpenHistory={() => openHistory(task.id)} />
        ),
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
            <ScheduleCell task={task} />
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
    [appName, t, openHistory],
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
                <ExportCsvButton
                  filename={`${appName}-scheduled-tasks.csv`}
                  rows={() => [
                    [
                      t('columns.job'),
                      t('columns.schedule'),
                      t('columns.enabled'),
                      t('columns.lastRun'),
                    ],
                    ...tasks.map((task) => [
                      task.name || t('unnamed'),
                      task.schedule,
                      String(task.enabled),
                      task.last_run_status
                        ? t(`status.${task.last_run_status}`)
                        : '',
                    ]),
                  ]}
                />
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
            <Button
              type="button"
              variant="outline"
              onClick={() => setImporting(appName)}
            >
              {tImport('open')}
            </Button>
            <JobDialog appName={appName} jobs={tasks} onCreated={onCreated} />
          </div>
        </div>

        <div className="mt-3 space-y-3">
          {created?.from === appName ? (
            <JobCreatedNotice
              key={created.task.id}
              app={created.app}
              task={created.task}
              onSeeRuns={
                created.app === appName
                  ? () => {
                      setHistoryJob({ app: appName, id: created.task.id })
                      runsRef.current?.scrollIntoView({ block: 'start' })
                    }
                  : undefined
              }
              onDismiss={() => setCreated(undefined)}
            />
          ) : null}
          {isLoading ? (
            <TableSkeleton columnCount={7} rowCount={3} />
          ) : error && !data ? (
            <LoadError message={error.message} onRetry={() => void refetch()} />
          ) : tasks.length === 0 ? (
            <EmptyState
              icon={<CountdownGlassIcon className="size-6" />}
              title={t('empty.title')}
              description={t('empty.description')}
              action={
                <JobDialog
                  appName={appName}
                  jobs={tasks}
                  onCreated={onCreated}
                />
              }
            />
          ) : (
            <div ref={setListContainer}>
              <ListKeyboardHint open={hintOpen} onClose={closeHint} />
              <ResponsiveTable
                rows={tasks}
                columns={columns}
                getRowId={(task) => task.id}
                ariaLabel={t('title')}
                renderActions={(task) => (
                  <span className="flex flex-wrap justify-end gap-2">
                    <RunScheduledTaskButton appName={appName} task={task} />
                    <Button
                      data-row-primary
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => openHistory(task.id)}
                    >
                      {t('history.forJob')}
                    </Button>
                    <JobDialog appName={appName} task={task} jobs={tasks} />
                    <JobDialog
                      appName={appName}
                      duplicateOf={task}
                      jobs={tasks}
                      onCreated={onCreated}
                    />
                    <DeleteScheduledTaskDialog appName={appName} task={task} />
                  </span>
                )}
              />
            </div>
          )}
        </div>
      </section>

      <Suspense fallback={null}>
        <SparkJobsPanel appName={appName} />
      </Suspense>

      <HistoryKeptCard />

      {tasks.length > 0 ? (
        <div ref={runsRef}>
          <JobRunsPanel
            appName={appName}
            jobs={tasks.map((task) => ({
              id: task.id,
              label: jobLabel(task),
              task,
            }))}
            jobId={historyJob?.app === appName ? historyJob.id : ''}
            onJobChange={(id) => setHistoryJob({ app: appName, id })}
          />
        </div>
      ) : null}

      {importing === appName ? (
        <Suspense fallback={null}>
          <CrontabImportDialog
            key={appName}
            appName={appName}
            onClose={() => setImporting(undefined)}
          />
        </Suspense>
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
