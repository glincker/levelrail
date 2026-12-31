import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useSetScheduledTaskEnabled } from '@/queries/scheduledTasks'
import { ActionError } from './shared'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function EnableTaskAction({ feed }: FixActionProps) {
  const p = feed.params
  // can_enable is the server's answer: only root may change a task.
  if (p?.can_enable !== 'true' || !p.app || !p.task_id) return null
  return <Enable app={p.app} id={p.task_id} />
}

function Enable({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation('statusFix')
  const enable = useSetScheduledTaskEnabled(app)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={enable.isPending || enable.isSuccess}
        aria-label={t('disabledTask.label', { name: app })}
        onClick={() => {
          enable.mutate({ id, enabled: true }, { onSuccess: refresh })
        }}
      >
        {t('disabledTask.button')}
      </Button>
      <ActionError error={enable.error} />
    </>
  )
}

// ref: 64637a54628e
