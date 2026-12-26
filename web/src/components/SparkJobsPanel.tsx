import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ZapIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { CodeBlock } from '@/components/ui/code-block'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  useJobRun,
  useJobRuns,
  useScheduledTasks,
} from '../queries/scheduledTasks'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import type { JobRun, ScheduledTask } from '../types/scheduledTasks'
import {
  driverHeapMb,
  isSparkTask,
  sparkSettingsFrom,
  SPARK_SETTING_KEYS,
  type SparkSettings,
} from '../lib/sparkJob'
import { JobStatusBadge } from './JobStatusBadge'
import { RunScheduledTaskButton } from './RunScheduledTaskButton'
import { SparkJobDialog } from './SparkJobDialog'
import { SparkTerm } from './SparkTerm'
import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from './LoadError'

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  const s = ms / 1000
  if (s < 60) return `${s.toFixed(1)} s`
  return `${Math.floor(s / 60)} m ${Math.round(s % 60)} s`
}

function SparkLogDialog({
  appName,
  run,
  retentionDays,
}: {
  appName: string
  run: JobRun
  retentionDays: number
}) {
  const { t } = useTranslation('jobs')
  const [open, setOpen] = useState(false)
  const { data, isLoading } = useJobRun(
    appName,
    open ? run.task_id : '',
    run.id,
  )
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('spark.viewLog')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={
          <>
            <SparkTerm term="driverLog">{t('spark.logTitle')}</SparkTerm>
          </>
        }
        subtitle={
          <>
            {run.job_name || run.task_id} {'· '}
            {formatDateTime(new Date(run.started_at))} {'· '}
            {retentionDays > 0
              ? t('spark.retention', { count: retentionDays })
              : t('spark.retentionForever')}
          </>
        }
        focusBody
      >
        <div className="grid gap-4">
          {data?.driver_log_path ? (
            <p className="font-mono text-xs text-muted-foreground">
              {data.driver_log_path}
            </p>
          ) : null}
          {isLoading ? (
            <p className="text-sm text-muted-foreground">
              {t('history.logsLoading')}
            </p>
          ) : data?.output_withheld ? (
            <p className="text-sm text-muted-foreground">
              {t('history.outputWithheld')}
            </p>
          ) : data?.output ? (
            <CodeBlock code={data.output} wrap maxHeight="lg" />
          ) : (
            <p className="text-sm text-muted-foreground">
              {t('history.logsEmpty')}
            </p>
          )}
        </div>
      </ModalShell>
    </>
  )
}

function SparkRuns({
  appName,
  jobIds,
  settings,
}: {
  appName: string
  jobIds: Set<string>
  settings: SparkSettings
}) {
  const { t } = useTranslation('jobs')
  const { data, isLoading, isError, error, refetch } = useJobRuns(
    appName,
    '',
    '',
  )
  const runs = (data ?? []).filter((r) => jobIds.has(r.task_id))
  const columns: ResponsiveColumn<JobRun>[] = [
    {
      id: 'job',
      header: t('history.columns.job'),
      primary: true,
      cell: (r) => <span className="text-xs">{r.job_name || r.task_id}</span>,
    },
    {
      id: 'status',
      header: t('history.columns.status'),
      cell: (r) => <JobStatusBadge status={r.status} />,
    },
    {
      id: 'started',
      header: t('history.columns.started'),
      priority: 2,
      cell: (r) => (
        <span className="text-xs text-muted-foreground">
          {formatDateTime(new Date(r.started_at))}
        </span>
      ),
    },
    {
      id: 'duration',
      header: t('history.columns.duration'),
      priority: 2,
      cell: (r) => (
        <span className="text-xs">{formatDuration(r.duration_ms)}</span>
      ),
    },
  ]
  if (isLoading) return <TableSkeleton columnCount={4} rowCount={2} />
  if (isError) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (runs.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('spark.noRuns')}</p>
  }
  return (
    <ResponsiveTable
      rows={runs}
      columns={columns}
      getRowId={(r) => r.id}
      ariaLabel={t('spark.runsTitle')}
      renderActions={(r) => (
        <SparkLogDialog
          appName={appName}
          run={r}
          retentionDays={settings.logRetentionDays}
        />
      )}
    />
  )
}

// SparkJobsPanel is the Spark section of the Jobs tab: jobs, resources from
// the live jobs.spark_* settings, run history and the driver log.
export default function SparkJobsPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('jobs')
  const tasksQuery = useScheduledTasks(appName)
  const settingsQuery = useRuntimeSettings(SPARK_SETTING_KEYS)
  const settings = sparkSettingsFrom(settingsQuery.data?.settings)
  const sparkTasks: ScheduledTask[] = (tasksQuery.data ?? []).filter(
    isSparkTask,
  )
  const jobIds = new Set(sparkTasks.map((x) => x.id))

  const columns: ResponsiveColumn<ScheduledTask>[] = [
    {
      id: 'name',
      header: t('columns.job'),
      primary: true,
      cell: (x) => (
        <span className="text-sm font-medium">{x.name || t('unnamed')}</span>
      ),
    },
    {
      id: 'schedule',
      header: t('columns.schedule'),
      cell: (x) => (
        <span className="font-mono text-xs text-muted-foreground">
          {x.schedule}
        </span>
      ),
    },
    {
      id: 'memory',
      header: t('spark.memory'),
      priority: 2,
      cell: (x) => (
        <span className="text-xs text-muted-foreground">
          {x.memory_limit_mb ? `${x.memory_limit_mb} MB` : '-'}
        </span>
      ),
    },
    {
      id: 'timeout',
      header: t('spark.timeout'),
      priority: 3,
      cell: (x) => (
        <span className="text-xs text-muted-foreground">
          {x.timeout_seconds ? `${x.timeout_seconds} s` : '-'}
        </span>
      ),
    },
  ]

  // Hidden until the settings load so the form never starts from invented values.
  if (settingsQuery.isError) {
    return (
      <LoadError
        title={t('spark.title')}
        error={settingsQuery.error}
        onRetry={() => void settingsQuery.refetch()}
      />
    )
  }
  if (!settings) return null

  return (
    <section
      className="rounded-lg border border-border p-4"
      aria-labelledby="spark-jobs-title"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2
            id="spark-jobs-title"
            className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground"
          >
            <ZapIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('spark.title')}
          </h2>
          <p className="mt-1 max-w-2xl text-xs text-muted-foreground">
            {t('spark.presetSummary', {
              memory: settings.memoryMb,
              heap: driverHeapMb(settings.memoryMb, settings.driverPercent),
              timeout: settings.timeoutSeconds,
            })}
          </p>
        </div>
        <SparkJobDialog appName={appName} settings={settings} />
      </div>
      <div className="mt-3 space-y-4">
        {tasksQuery.isLoading ? (
          <TableSkeleton columnCount={4} rowCount={2} />
        ) : tasksQuery.isError ? (
          <LoadError
            error={tasksQuery.error}
            onRetry={() => void tasksQuery.refetch()}
          />
        ) : sparkTasks.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('spark.empty')}</p>
        ) : (
          <>
            <ResponsiveTable
              rows={sparkTasks}
              columns={columns}
              getRowId={(x) => x.id}
              ariaLabel={t('spark.title')}
              renderActions={(x) => (
                <span className="flex flex-wrap justify-end gap-2">
                  <RunScheduledTaskButton appName={appName} task={x} />
                  <SparkJobDialog
                    appName={appName}
                    task={x}
                    settings={settings}
                  />
                </span>
              )}
            />
            <h3 className="text-sm font-medium">{t('spark.runsTitle')}</h3>
            <SparkRuns appName={appName} jobIds={jobIds} settings={settings} />
          </>
        )}
      </div>
    </section>
  )
}
