import { ExportCsvButton } from '@/components/export/ExportCsvButton'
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
import { Textarea } from '@/components/ui/textarea'
import {
  fetchScheduledTasks,
  JOB_RUNS_MAX,
  JOB_RUNS_PAGE,
  useJobRun,
  useJobRuns,
  useRerunJobRun,
} from '../queries/scheduledTasks'
import { useCancelJobRun } from '../queries/jobRunCancel'
import { RunScheduledTaskButton } from './RunScheduledTaskButton'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import type {
  JobRun,
  ScheduledTask,
  ScheduledTaskRunStatus,
} from '../types/scheduledTasks'
import { JobStatusBadge } from './JobStatusBadge'
import { activeClient } from '../lib/cliCommand'
import { commandToDisplay, shellScript } from '../lib/jobForm'
import { formatDateTime } from '@/lib/formatDate'
import { formatShortMs } from '@/lib/format'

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
  'skipped_stopped',
  'replaced',
]

export function LoadError({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  const { t } = useTranslation('common')
  return (
    <div role="alert" className="flex flex-col items-start gap-2">
      <p className="text-sm text-destructive">{message}</p>
      <Button type="button" size="sm" variant="outline" onClick={onRetry}>
        {t('actions.retry')}
      </Button>
    </div>
  )
}

const ALL = 'all'
// The API filters on one status only, so this one is applied to the fetched page.
const FAILURES = 'any_failure'
const FAILURE_STATUSES: ScheduledTaskRunStatus[] = [
  'failed',
  'timeout',
  'missed',
  'interrupted',
  'container_not_running',
]
const SINCE_OPTIONS = ['1d', '7d', '30d']

// RerunDialog re-runs one past run once with a changed command or variables;
// the job itself is never changed.
function RerunDialog({ appName, run }: { appName: string; run: JobRun }) {
  const { t } = useTranslation('jobs')
  const [open, setOpen] = useState(false)
  const [command, setCommand] = useState<string | null>(null)
  const [vars, setVars] = useState<{ key: string; value: string }[]>([])
  const rerun = useRerunJobRun()
  const { data: tasks } = useQuery({
    queryKey: ['job-rerun-tasks', appName],
    queryFn: ({ signal }) => fetchScheduledTasks(appName, signal),
    enabled: open,
  })
  const stored = tasks?.find((x) => x.id === run.task_id)?.command ?? []
  const script = shellScript(stored)
  const original = commandToDisplay(stored)
  const shown = command ?? original

  // A shell job's edit stays one script, so operators like && keep working.
  function editedCommand(): string[] {
    const text = shown.trim()
    return script === null ? text.split(/\s+/) : [...stored.slice(0, 2), text]
  }

  // A one line input would silently drop a script's newlines.
  const CommandField = original.includes('\n') ? Textarea : Input

  function setVar(index: number, patch: { key?: string; value?: string }) {
    setVars((all) => all.map((v, i) => (i === index ? { ...v, ...patch } : v)))
  }

  function submit() {
    const env = Object.fromEntries(
      vars.filter((v) => v.key.trim()).map((v) => [v.key.trim(), v.value]),
    )
    const changed = shown.trim() !== original.trim()
    rerun.mutate(
      {
        appName,
        taskId: run.task_id,
        runId: run.id,
        command: changed ? editedCommand() : undefined,
        env: Object.keys(env).length > 0 ? env : undefined,
      },
      {
        onSuccess: () => {
          setVars([])
          setOpen(false)
        },
      },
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
          <CommandField
            value={shown}
            onChange={(e) => setCommand(e.target.value)}
            className="font-mono"
          />
        </label>
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-xs text-muted-foreground">
            {t('history.rerunEnv')}
          </legend>
          {vars.map((v, i) => (
            <div key={i} className="flex gap-2">
              <Input
                value={v.key}
                onChange={(e) => setVar(i, { key: e.target.value })}
                aria-label={`${t('history.rerunEnvName')} ${i + 1}`}
                placeholder={t('history.rerunEnvName')}
                className="font-mono"
              />
              <Input
                value={v.value}
                onChange={(e) => setVar(i, { value: e.target.value })}
                aria-label={`${t('history.rerunEnvValue')} ${i + 1}`}
                placeholder={t('history.rerunEnvValue')}
                autoComplete="off"
                className="font-mono"
              />
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={`${t('history.rerunEnvRemove')} ${i + 1}`}
                onClick={() => setVars((all) => all.filter((_, j) => j !== i))}
              >
                {t('history.rerunEnvRemove')}
              </Button>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="justify-self-start"
            onClick={() => setVars((all) => [...all, { key: '', value: '' }])}
          >
            {t('history.rerunEnvAdd')}
          </Button>
        </fieldset>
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
              <title>{`${formatDateTime(new Date(r.started_at))}: ${formatShortMs(r.duration_ms, { minutes: true })}`}</title>
            </rect>
          )
        })}
      </svg>
      <figcaption className="text-xs text-muted-foreground">
        {t('history.trendCaption', {
          max: formatShortMs(max, { minutes: true }),
        })}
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
  const { data, isLoading, error, refetch } = useJobRun(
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
        ) : error && !data ? (
          <LoadError message={error.message} onRetry={() => void refetch()} />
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

function StopRunButton({ appName, run }: { appName: string; run: JobRun }) {
  const { t } = useTranslation('wireJobs')
  const [open, setOpen] = useState(false)
  const cancel = useCancelJobRun()
  return (
    <>
      <RoleGate ability="root">
        <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
          {t('stop')}
        </Button>
      </RoleGate>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('stopTitle')}
        description={t('stopBody')}
        confirmLabel={t('stopConfirm')}
        pendingLabel={t('stopping')}
        pending={cancel.isPending}
        error={cancel.error?.message}
        onConfirm={() => {
          cancel.mutate(
            { appName, taskId: run.task_id, runId: run.id },
            { onSuccess: () => setOpen(false) },
          )
        }}
      />
    </>
  )
}

// JobRunsPanel is the app-wide run history: newest first, filterable by
// status, with a per-run log view. It asks for at most JOB_RUNS_PAGE rows,
// so it never needs virtualizing.
export function JobRunsPanel({
  appName,
  jobs = [],
  jobId = '',
  onJobChange,
}: {
  appName: string
  jobs?: { id: string; label: string; task?: ScheduledTask }[]
  jobId?: string
  onJobChange?: (id: string) => void
}) {
  const { t } = useTranslation('jobs')
  const [status, setStatus] = useState<string>(ALL)
  const [grepDraft, setGrepDraft] = useState('')
  const [grep, setGrep] = useState('')
  const [since, setSince] = useState<string>(ALL)
  const [limit, setLimit] = useState(JOB_RUNS_PAGE)
  // A deleted job falls back to all jobs instead of a 404.
  const selectedJob = jobs.find((j) => j.id === jobId)
  const selected = selectedJob?.id ?? ''
  const unfiltered = status === ALL && !grep && since === ALL
  const { data, isLoading, error, refetch } = useJobRuns(
    appName,
    selected,
    status === ALL || status === FAILURES ? '' : status,
    { grep, since: since === ALL ? '' : since, limit },
  )
  const hasOlder = (data?.length ?? 0) >= limit && limit < JOB_RUNS_MAX
  const runs = (data ?? []).filter(
    (r) => status !== FAILURES || FAILURE_STATUSES.includes(r.status),
  )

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
        <span className="text-xs">
          {run.status === 'running'
            ? '-'
            : formatShortMs(run.duration_ms, { minutes: true })}
        </span>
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
          {jobs.length > 1 ? (
            <Select<string>
              value={selected || ALL}
              onValueChange={(value) =>
                onJobChange?.(!value || value === ALL ? '' : value)
              }
            >
              <SelectTrigger
                className="w-44"
                aria-label={t('history.jobFilter')}
              >
                <SelectValue>
                  {jobs.find((j) => j.id === selected)?.label ??
                    t('history.allJobs')}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>{t('history.allJobs')}</SelectItem>
                {jobs.map((j) => (
                  <SelectItem key={j.id} value={j.id}>
                    {j.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : null}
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
              <SelectItem value={FAILURES}>
                {t('history.filterFailures')}
              </SelectItem>
              {STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {t(`status.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </form>
      </div>

      {runs.length > 0 ? (
        <div className="mt-3 flex justify-end">
          <ExportCsvButton
            filename={`${appName}-job-runs.csv`}
            rows={() => [
              [
                t('history.columns.job'),
                t('history.columns.status'),
                t('history.columns.started'),
                t('history.columns.trigger'),
                t('history.columns.duration'),
                t('history.columns.exit'),
                t('history.columns.attempts'),
                t('history.columns.node'),
              ],
              ...runs.map((r) => [
                r.job_name || r.task_id,
                t(`status.${r.status}`),
                r.started_at,
                t(`trigger.${r.trigger}`),
                r.status === 'running'
                  ? ''
                  : formatShortMs(r.duration_ms, { minutes: true }),
                r.exit_code === undefined ? '' : String(r.exit_code),
                String(r.attempts),
                r.node_id || t('localNode'),
              ]),
            ]}
          />
        </div>
      ) : null}

      <DurationTrend runs={runs} />

      <div className="mt-3">
        {isLoading ? (
          <TableSkeleton columnCount={8} rowCount={3} />
        ) : error && !data ? (
          <LoadError message={error.message} onRetry={() => void refetch()} />
        ) : runs.length === 0 ? (
          <EmptyState
            kind="no-results"
            icon={<ClockGlassIcon className="size-5" aria-hidden="true" />}
            title={t('history.emptyTitle')}
            description={
              status === FAILURES
                ? t('history.emptyFailures')
                : unfiltered
                  ? t('history.empty')
                  : t('history.emptyFiltered')
            }
            action={
              unfiltered && selectedJob?.task ? (
                <RunScheduledTaskButton
                  key={selectedJob.id}
                  appName={appName}
                  task={selectedJob.task}
                />
              ) : undefined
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
                {run.status === 'running' ? (
                  <StopRunButton appName={appName} run={run} />
                ) : null}
              </div>
            )}
          />
        )}
      </div>
      {hasOlder ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="mt-3"
          onClick={() =>
            setLimit((n) => Math.min(n + JOB_RUNS_PAGE, JOB_RUNS_MAX))
          }
        >
          {t('history.older')}
        </Button>
      ) : null}
      <p className="mt-3 text-xs text-muted-foreground">
        {t('history.alertsHint')}
      </p>
    </section>
  )
}
