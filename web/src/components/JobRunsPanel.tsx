import { EmptyState } from '@/components/ui/empty-state'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { useState, type ReactElement } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { CodeBlock } from '@/components/ui/code-block'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useQuery } from '@tanstack/react-query'
import { Input } from '@/components/ui/input'
import {
  fetchScheduledTasks,
  useJobRun,
  useJobRuns,
  useRerunJobRun,
} from '../queries/scheduledTasks'
import type { JobRun, ScheduledTaskRunStatus } from '../types/scheduledTasks'
import { JobStatusBadge } from './JobStatusBadge'
import { activeClient } from '../lib/cliCommand'
import { formatDateTime } from '@/lib/formatDate'

const STATUSES: ScheduledTaskRunStatus[] = [
  'running',
  'success',
  'failed',
  'timeout',
  'missed',
  'interrupted',
  'container_not_running',
  'skipped_concurrency',
  'skipped_freeze',
  'replaced',
]

const ALL = 'all'
const SINCE_OPTIONS = ['1d', '7d', '30d']

// RerunDialog re-runs one past run once with a changed command;
// the job itself is never changed.
function RerunDialog({ appName, run }: { appName: string; run: JobRun }) {
  const { t } = useTranslation('jobs')
  const [open, setOpen] = useState(false)
  const [command, setCommand] = useState<string | null>(null)
  const rerun = useRerunJobRun()
  const { data: tasks } = useQuery({
    queryKey: ['job-rerun-tasks', appName],
    queryFn: () => fetchScheduledTasks(appName),
    enabled: open,
  })
  const original = (
    tasks?.find((x) => x.id === run.task_id)?.command ?? []
  ).join(' ')
  const shown = command ?? original

  function submit() {
    const changed = shown.trim() !== original.trim()
    rerun.mutate(
      {
        appName,
        taskId: run.task_id,
        runId: run.id,
        command: changed ? shown.trim().split(/\s+/) : undefined,
      },
      { onSuccess: () => setOpen(false) },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          {t('history.rerun')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('history.rerunTitle')}</DialogTitle>
          <DialogDescription>{t('history.rerunHint')}</DialogDescription>
        </ModalHeader>
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('history.rerunCommand')}
          <Input
            value={shown}
            onChange={(e) => setCommand(e.target.value)}
            className="font-mono"
          />
        </label>
        {rerun.error ? (
          <p className="text-sm text-destructive">{rerun.error.message}</p>
        ) : null}
        <Button
          onClick={submit}
          disabled={rerun.isPending || shown.trim() === ''}
        >
          {t('history.rerunSubmit')}
        </Button>
      </div>
    </ModalShell>
  )
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  const s = ms / 1000
  if (s < 60) return `${s.toFixed(1)} s`
  return `${Math.floor(s / 60)} m ${Math.round(s % 60)} s`
}

const BAR_WIDTH = 8
const BAR_GAP = 3
const TREND_HEIGHT = 40

const BAR_CLASS: Partial<Record<ScheduledTaskRunStatus, string>> = {
  success: 'fill-primary',
  failed: 'fill-destructive',
  timeout: 'fill-destructive',
  interrupted: 'fill-destructive',
}

// DurationTrend draws one bar per finished run, oldest to newest, scaled to
// the slowest run in view, so a slowdown after a deploy shows as a step.
function DurationTrend({ runs }: { runs: JobRun[] }) {
  const { t } = useTranslation('jobs')
  const finished = runs
    .filter((r) => r.status !== 'running' && r.duration_ms > 0)
    .slice()
    .reverse()
  if (finished.length < 2) return null
  const max = Math.max(...finished.map((r) => r.duration_ms))
  const width = finished.length * (BAR_WIDTH + BAR_GAP)
  return (
    <figure className="mt-3">
      <svg
        role="img"
        aria-label={t('history.trendLabel', { count: finished.length })}
        viewBox={`0 0 ${width} ${TREND_HEIGHT}`}
        className="h-10 w-full max-w-md"
        preserveAspectRatio="none"
      >
        {finished.map((r, i) => {
          const h = Math.max(2, (r.duration_ms / max) * TREND_HEIGHT)
          return (
            <rect
              key={r.id}
              x={i * (BAR_WIDTH + BAR_GAP)}
              y={TREND_HEIGHT - h}
              width={BAR_WIDTH}
              height={h}
              className={BAR_CLASS[r.status] ?? 'fill-muted-foreground'}
            >
              <title>{`${formatDateTime(new Date(r.started_at))}: ${formatDuration(r.duration_ms)}`}</title>
            </rect>
          )
        })}
      </svg>
      <figcaption className="text-xs text-muted-foreground">
        {t('history.trendCaption', { max: formatDuration(max) })}
      </figcaption>
    </figure>
  )
}

export function RunLogsDialog({
  appName,
  run,
  trigger,
}: {
  appName: string
  run: JobRun
  trigger?: ReactElement
}) {
  const { t } = useTranslation('jobs')
  const [open, setOpen] = useState(false)
  const { data, isLoading } = useJobRun(
    appName,
    open ? run.task_id : '',
    run.id,
  )
  const output = data?.output ?? ''

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        trigger ? (
          <DialogTrigger render={trigger} />
        ) : (
          <DialogTrigger render={<Button variant="outline" size="sm" />}>
            {t('history.viewLogs')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('history.logsTitle')}</DialogTitle>
          <DialogDescription>
            {run.job_name || run.task_id} {'· '}
            {formatDateTime(new Date(run.started_at))}
            {' · '}
            {t('history.logsRedacted')}
          </DialogDescription>
        </ModalHeader>
        {data?.message ? (
          <p className="text-sm text-muted-foreground">{data.message}</p>
        ) : null}
        {data?.driver_log_path ? (
          <div className="space-y-1">
            <p className="text-xs text-muted-foreground">
              {t('history.driverLog', { path: data.driver_log_path })}
            </p>
            <CodeBlock
              code={`${activeClient()} apps exec ${appName} -- cat ${data.driver_log_path}`}
              wrap
            />
          </div>
        ) : null}
        {isLoading ? (
          <p className="text-sm text-muted-foreground">
            {t('history.logsLoading')}
          </p>
        ) : data?.output_withheld ? (
          <p className="text-sm text-muted-foreground">
            {t('history.outputWithheld')}
          </p>
        ) : output ? (
          <CodeBlock code={output} wrap maxHeight="lg" />
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('history.logsEmpty')}
          </p>
        )}
      </div>
    </ModalShell>
  )
}

// JobRunsPanel is the app-wide run history: newest first, filterable by
// status, with a per-run log view. It asks for at most JOB_RUNS_PAGE rows,
// so it never needs virtualizing.
export function JobRunsPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('jobs')
  const [status, setStatus] = useState<string>(ALL)
  const [grepDraft, setGrepDraft] = useState('')
  const [grep, setGrep] = useState('')
  const [since, setSince] = useState<string>(ALL)
  const { data, isLoading, error } = useJobRuns(
    appName,
    '',
    status === ALL ? '' : status,
    { grep, since: since === ALL ? '' : since },
  )
  const runs = data ?? []

  const columns: ResponsiveColumn<JobRun>[] = [
    {
      id: 'job',
      header: t('history.columns.job'),
      primary: true,
      cell: (run) => (
        <span className="text-xs">{run.job_name || run.task_id}</span>
      ),
    },
    {
      id: 'status',
      header: t('history.columns.status'),
      cell: (run) => <JobStatusBadge status={run.status} />,
    },
    {
      id: 'started',
      header: t('history.columns.started'),
      priority: 2,
      cell: (run) => (
        <span className="text-xs text-muted-foreground">
          {formatDateTime(new Date(run.started_at))}
        </span>
      ),
    },
    {
      id: 'trigger',
      header: t('history.columns.trigger'),
      priority: 2,
      cell: (run) => (
        <Badge variant="muted">{t(`trigger.${run.trigger}`)}</Badge>
      ),
    },
    {
      id: 'duration',
      header: t('history.columns.duration'),
      priority: 3,
      cell: (run) => (
        <span className="text-xs">{formatDuration(run.duration_ms)}</span>
      ),
    },
    {
      id: 'exit',
      header: t('history.columns.exit'),
      priority: 3,
      cell: (run) => (
        <span className="font-mono text-xs">
          {run.exit_code === undefined
            ? '-'
            : run.mode === 'http'
              ? t('history.httpStatus', { code: run.exit_code })
              : run.exit_code}
        </span>
      ),
    },
    {
      id: 'attempts',
      header: t('history.columns.attempts'),
      priority: 3,
      cell: (run) => <span className="text-xs">{run.attempts}</span>,
    },
    {
      id: 'node',
      header: t('history.columns.node'),
      priority: 3,
      cell: (run) => (
        <span className="text-xs text-muted-foreground">
          {run.node_id || t('localNode')}
        </span>
      ),
    },
  ]

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <RestoreGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('history.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('history.description')}
          </p>
        </div>
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            setGrep(grepDraft.trim())
          }}
        >
          <Input
            value={grepDraft}
            onChange={(e) => setGrepDraft(e.target.value)}
            placeholder={t('history.searchOutput')}
            aria-label={t('history.searchOutput')}
            className="w-44"
          />
          <Select<string>
            value={since}
            onValueChange={(value) => setSince(value ?? ALL)}
          >
            <SelectTrigger className="w-36" aria-label={t('history.since')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>{t('history.sinceAny')}</SelectItem>
              {SINCE_OPTIONS.map((d) => (
                <SelectItem key={d} value={d}>
                  {t('history.sinceLast', { age: d })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select<string>
            value={status}
            onValueChange={(value) => {
              setStatus(value ?? ALL)
            }}
          >
            <SelectTrigger className="w-52" aria-label={t('history.filter')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>{t('history.filterAll')}</SelectItem>
              {STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {t(`status.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </form>
      </div>

      <DurationTrend runs={runs} />

      <div className="mt-3">
        {isLoading ? (
          <TableSkeleton columnCount={8} rowCount={3} />
        ) : error ? (
          <p className="text-sm text-destructive">{error.message}</p>
        ) : runs.length === 0 ? (
          <EmptyState
            kind="no-results"
            icon={<ClockGlassIcon className="size-5" aria-hidden="true" />}
            title={t('history.emptyTitle')}
            description={
              status === ALL && !grep && since === ALL
                ? t('history.empty')
                : t('history.emptyFiltered')
            }
          />
        ) : (
          <ResponsiveTable
            rows={runs}
            columns={columns}
            getRowId={(run) => run.id}
            ariaLabel={t('history.title')}
            renderActions={(run) => (
              <div className="flex gap-2">
                <RunLogsDialog appName={appName} run={run} />
                <RerunDialog appName={appName} run={run} />
              </div>
            )}
          />
        )}
      </div>
      <p className="mt-3 text-xs text-muted-foreground">
        {t('history.alertsHint')}
      </p>
    </section>
  )
}
