import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  isUnclearRun,
  mayHaveStarted,
  sqlScheduleKeys,
  useRunSqlSchedule,
  useSqlSchedules,
  type SqlSchedule,
} from '@/queries/sqlSchedules'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RunSqlScheduleAction({ feed }: FixActionProps) {
  const database = feed.params?.database
  const id = feed.params?.schedule_id
  return useAbilities().can('read:sensitive') && database && id ? (
    <Lookup database={database} id={id} />
  ) : null
}

function Lookup({ database, id }: Readonly<{ database: string; id: string }>) {
  const isRoot = useIsRoot()
  const schedules = useSqlSchedules(database)
  const s = schedules.data?.find((row) => row.id === id)
  // Same gate as the console panel: changes need root, unclear changes need a check first.
  if (!s) return <ActionError error={schedules.error} />
  if (s.writes && (!isRoot || (!s.enabled && isUnclearRun(s.last_run)))) {
    return null
  }
  return <Run database={database} schedule={s} />
}

function Run({
  database,
  schedule,
}: Readonly<{ database: string; schedule: SqlSchedule }>) {
  const { t } = useTranslation(['runNowFix', 'sqlSchedules'])
  const queryClient = useQueryClient()
  const run = useRunSqlSchedule(database)
  const refresh = useRefreshFeed()
  const [confirming, setConfirming] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const runNow = () => {
    setProblem(null)
    run.mutate(
      { id: schedule.id, writes: schedule.writes },
      {
        onSuccess: () => {
          toast.add({
            title: t('sqlSchedules:started', { name: schedule.name }),
            type: 'success',
          })
          refresh()
        },
        onError: (err) => {
          setProblem(
            mayHaveStarted(err) ? t('sqlSchedules:lostAnswer') : err.message,
          )
          void queryClient.invalidateQueries({
            queryKey: sqlScheduleKeys.all(database),
          })
        },
        onSettled: () => {
          setConfirming(false)
        },
      },
    )
  }
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={run.isPending || schedule.last_run?.status === 'running'}
        aria-label={t('runNowFix:label', { name: schedule.name })}
        onClick={() => {
          if (schedule.writes) setConfirming(true)
          else runNow()
        }}
      >
        {t('runNowFix:button')}
      </Button>
      {confirming ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setConfirming(false)
          }}
          title={t('sqlSchedules:runTitle', { name: schedule.name })}
          consequences={[t('sqlSchedules:runBody')]}
          confirmLabel={t('sqlSchedules:runNow')}
          tone="destructive"
          requireTyped={database}
          pending={run.isPending}
          onConfirm={runNow}
        >
          <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/40 p-2 font-mono text-xs">
            {schedule.sql}
          </pre>
        </ConfirmDialog>
      ) : null}
      {problem ? (
        <p
          role="alert"
          className="w-full text-xs wrap-anywhere text-destructive"
        >
          {problem}
        </p>
      ) : null}
    </>
  )
}
