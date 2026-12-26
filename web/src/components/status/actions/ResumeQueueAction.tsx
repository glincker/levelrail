import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useBuildQueue, useQueueAction } from '@/queries/buildQueue'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ResumeQueueAction() {
  // The queue is only read for someone who may resume it.
  return useAbilities().can('write:sensitive') ? <ResumeQueue /> : null
}

function ResumeQueue() {
  const { t } = useTranslation('statusFix')
  const queue = useBuildQueue().data
  const resume = useQueueAction()
  const refresh = useRefreshFeed()
  return (
    <>
      {queue?.actor ? (
        <span className="text-xs wrap-anywhere text-muted-foreground">
          {queue.reason
            ? t('queue.byWithReason', {
                actor: queue.actor,
                reason: queue.reason,
              })
            : t('queue.by', { actor: queue.actor })}
        </span>
      ) : null}
      <Button
        size="sm"
        disabled={resume.isPending}
        onClick={() => {
          resume.mutate({ action: 'resume' }, { onSuccess: refresh })
        }}
      >
        {t('queue.button')}
      </Button>
      <ActionError error={resume.error} />
    </>
  )
}

// ref: 87b6e2252fb7
