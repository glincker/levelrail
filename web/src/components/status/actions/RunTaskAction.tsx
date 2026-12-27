import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useJobRuns, useRunScheduledTaskNow } from '@/queries/scheduledTasks'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RunTaskAction(props: FixActionProps) {
  const task = props.item.task
  // canRun is the server's answer: exec is on and the caller is root.
  if (!task?.canRun || !task.id) return null
  return <RunTask app={task.app} id={task.id} />
}

function RunTask({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation('statusFix')
  const runs = useJobRuns(app, id, 'failed')
  const run = useRunScheduledTaskNow(app)
  const refresh = useRefreshFeed()
  const last = runs.data?.[0]
  const lastError =
    last?.message || last?.output?.trim().split('\n').slice(-3).join('\n')
  return (
    <>
      {lastError ? (
        <p className="w-full text-xs wrap-anywhere whitespace-pre-wrap text-muted-foreground">
          {t('task.lastError', { error: lastError })}
        </p>
      ) : null}
      <Button
        size="sm"
        disabled={run.isPending || run.isSuccess}
        aria-label={t('task.label', { name: app })}
        onClick={() => {
          run.mutate(id, { onSuccess: refresh })
        }}
      >
        {t('task.button')}
      </Button>
      {run.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('task.started')}
        </span>
      ) : null}
      <ActionError error={run.error} />
    </>
  )
}

// ref: 482020e01af5
