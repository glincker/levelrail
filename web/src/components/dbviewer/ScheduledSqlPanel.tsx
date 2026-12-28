import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  PauseGlassIcon,
  PencilGlassIcon,
  PlayGlassIcon,
  RotateCwGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  isUnclearRun,
  mayHaveStarted,
  sqlScheduleKeys,
  useDeleteSqlSchedule,
  useRunSqlSchedule,
  useSqlSchedules,
  useSwitchSqlSchedule,
  type SqlSchedule,
} from '../../queries/sqlSchedules'
import { ScheduleSqlDialog } from './ScheduleSqlDialog'
import { SqlRunBadge, SqlRunHistory } from './SqlRunHistory'
import { SqlReportButton } from '../databases/SqlReportFields'

/** The scheduled statements of this database: last result, next run, why one paused, and its runs. */
export function ScheduledSqlPanel({
  databaseName,
  canScheduleWrites,
}: {
  databaseName: string
  canScheduleWrites: boolean
}) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  const schedules = useSqlSchedules(databaseName)

  return (
    <section
      aria-labelledby="scheduled-sql-title"
      className="space-y-2 border-t border-border pt-4"
    >
      <h2 id="scheduled-sql-title" className="text-sm font-medium">
        {t('sqlSchedules:title')}
      </h2>
      {schedules.isPending ? (
        <Skeleton className="h-20 w-full" />
      ) : schedules.isError ? (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <p role="alert" className="text-destructive">
            {schedules.error.message}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              void schedules.refetch()
            }}
          >
            {t('sqlSchedules:retryLoad')}
          </Button>
        </div>
      ) : schedules.data.length === 0 ? (
        <p className="rounded-md border border-dashed border-border p-4 text-sm text-muted-foreground">
          {t('sqlSchedules:empty')}
        </p>
      ) : (
        <ul className="divide-y divide-border/60 rounded-lg border border-border">
          {schedules.data.map((s) => (
            <ScheduleRow
              key={s.id}
              databaseName={databaseName}
              schedule={s}
              canScheduleWrites={canScheduleWrites}
            />
          ))}
        </ul>
      )}
    </section>
  )
}

type OpenDialog = 'run' | 'resume' | 'edit' | 'delete' | null

function ScheduleRow({
  databaseName,
  schedule: s,
  canScheduleWrites,
}: {
  databaseName: string
  schedule: SqlSchedule
  canScheduleWrites: boolean
}) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  const queryClient = useQueryClient()
  const isRoot = useIsRoot()
  const [dialog, setDialog] = useState<OpenDialog>(null)
  const [showRuns, setShowRuns] = useState(false)
  const [runProblem, setRunProblem] = useState<string | null>(null)
  const run = useRunSqlSchedule(databaseName)
  const change = useSwitchSqlSchedule(databaseName)
  const remove = useDeleteSqlSchedule(databaseName)

  const inDoubt = s.writes && !s.enabled && isUnclearRun(s.last_run)
  const mayChange = !s.writes || isRoot
  const running = s.last_run?.status === 'running'
  const closeDialog = (open: boolean) => {
    if (!open) setDialog(null)
  }

  function runNow() {
    setRunProblem(null)
    run.mutate(
      { id: s.id, writes: s.writes },
      {
        onSuccess: () => {
          toast.add({
            title: t('sqlSchedules:started', { name: s.name }),
            type: 'success',
          })
        },
        onError: (err) => {
          setRunProblem(
            mayHaveStarted(err) ? t('sqlSchedules:lostAnswer') : err.message,
          )
          // Read what the server has instead of sending the statement a second time.
          void queryClient.invalidateQueries({
            queryKey: sqlScheduleKeys.all(databaseName),
          })
        },
        onSettled: () => {
          setShowRuns(true)
          setDialog(null)
        },
      },
    )
  }

  return (
    <li className="space-y-2 px-3 py-2.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-56 space-y-0.5">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <TruncatedText text={s.name} className="text-sm font-medium" />
            {s.writes ? (
              <Badge variant="warning">{t('sqlSchedules:changesBadge')}</Badge>
            ) : null}
            {s.last_run ? <SqlRunBadge status={s.last_run.status} /> : null}
          </div>
          <p className="text-xs text-muted-foreground">
            {s.enabled
              ? t('sqlSchedules:next', {
                  when: s.next_run_at ? formatDateTime(s.next_run_at) : '-',
                  cron: s.cron,
                  zone: s.timezone,
                })
              : t('sqlSchedules:paused', {
                  reason: s.paused_reason ?? '',
                })}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-1">
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-expanded={showRuns}
            onClick={() => {
              setShowRuns((v) => !v)
            }}
          >
            {t('sqlSchedules:history')}
          </Button>
          {isRoot && !s.writes ? (
            <SqlReportButton databaseName={databaseName} scheduleId={s.id} />
          ) : null}
          {mayChange && !inDoubt ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              writeAction
              disabled={run.isPending || running}
              onClick={() => {
                if (s.writes) setDialog('run')
                else runNow()
              }}
            >
              <PlayGlassIcon className="size-4" aria-hidden="true" />
              {t('sqlSchedules:runNow')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant={inDoubt ? 'default' : 'outline'}
            writeAction
            disabled={change.isPending}
            onClick={() => {
              if (inDoubt) setDialog('resume')
              else change.mutate({ id: s.id, on: !s.enabled })
            }}
          >
            {s.enabled ? (
              <PauseGlassIcon className="size-4" aria-hidden="true" />
            ) : (
              <RotateCwGlassIcon className="size-4" aria-hidden="true" />
            )}
            {s.enabled ? t('sqlSchedules:pause') : t('sqlSchedules:resume')}
          </Button>
          {mayChange ? (
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              writeAction
              title={t('sqlSchedules:edit')}
              aria-label={t('sqlSchedules:edit')}
              onClick={() => {
                setDialog('edit')
              }}
            >
              <PencilGlassIcon className="size-5" aria-hidden="true" />
            </Button>
          ) : null}
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            writeAction
            title={t('sqlSchedules:delete')}
            aria-label={t('sqlSchedules:delete')}
            onClick={() => {
              setDialog('delete')
            }}
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
          </Button>
        </div>
      </div>
      {inDoubt ? (
        <p className="text-sm text-warning">{t('sqlSchedules:checkData')}</p>
      ) : null}
      {/* The history repeats the reason, so it only shows while that is closed. */}
      {!showRuns && s.last_run?.reason && s.last_run.status !== 'succeeded' ? (
        <p className="text-sm break-words text-destructive">
          {s.last_run.reason}
        </p>
      ) : null}
      {runProblem ? (
        <p role="alert" className="text-sm text-destructive">
          {runProblem}
        </p>
      ) : null}
      {showRuns ? (
        <SqlRunHistory
          databaseName={databaseName}
          scheduleId={s.id}
          writes={s.writes}
        />
      ) : null}

      {/* Mounted per use, so the typed name never carries over to the next run. */}
      {dialog === 'run' ? (
        <ConfirmDialog
          open
          onOpenChange={closeDialog}
          title={t('sqlSchedules:runTitle', { name: s.name })}
          consequences={[t('sqlSchedules:runBody')]}
          confirmLabel={t('sqlSchedules:runNow')}
          tone="destructive"
          requireTyped={databaseName}
          pending={run.isPending}
          onConfirm={runNow}
        >
          <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/40 p-2 font-mono text-xs">
            {s.sql}
          </pre>
        </ConfirmDialog>
      ) : null}
      <ConfirmDialog
        open={dialog === 'resume'}
        onOpenChange={closeDialog}
        title={t('sqlSchedules:resumeTitle', { name: s.name })}
        consequences={[t('sqlSchedules:resumeBody')]}
        confirmLabel={t('sqlSchedules:resumeConfirm')}
        focusCancel
        pending={change.isPending}
        onConfirm={() => {
          change.mutate(
            { id: s.id, on: true },
            {
              onSettled: () => {
                setDialog(null)
              },
            },
          )
        }}
      />
      <ConfirmDialog
        open={dialog === 'delete'}
        onOpenChange={closeDialog}
        title={t('sqlSchedules:deleteTitle', { name: s.name })}
        consequences={[t('sqlSchedules:deleteBody')]}
        confirmLabel={t('sqlSchedules:delete')}
        tone="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          remove.mutate(s.id, {
            onSettled: () => {
              setDialog(null)
            },
          })
        }}
      />
      <ScheduleSqlDialog
        databaseName={databaseName}
        open={dialog === 'edit'}
        onOpenChange={closeDialog}
        sql={s.sql}
        schedule={s}
        canScheduleWrites={canScheduleWrites}
      />
    </li>
  )
}

// ref: a7499f73acfa
