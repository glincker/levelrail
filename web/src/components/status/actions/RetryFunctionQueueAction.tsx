import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useFunctionQueue,
  useFunctionQueueAction,
} from '@/queries/functionQueue'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RetryFunctionQueueAction({ feed }: FixActionProps) {
  const name = feed.params?.app
  return useAbilities().can('deploy') && name ? <Retry name={name} /> : null
}

function Retry({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('statusFix')
  // The server refuses a count that no longer matches, so it is read first.
  const count = useFunctionQueue(name).data?.retryable ?? 0
  const retry = useFunctionQueueAction(name)
  const refresh = useRefreshFeed()
  if (retry.data) {
    return (
      <span role="status" className="text-xs text-muted-foreground">
        {t('functionQueue.queued', { count: retry.data.calls })}
      </span>
    )
  }
  if (count < 1) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={retry.isPending}
        aria-label={t('functionQueue.label', { name })}
        onClick={() => {
          retry.mutate({ verb: 'retry', count }, { onSuccess: refresh })
        }}
      >
        {t('functionQueue.button')}
      </Button>
      <ActionError error={retry.error} />
    </>
  )
}

// ref: 8d08b13d67d0
