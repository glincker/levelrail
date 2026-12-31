import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useUpdateMonitor } from '@/queries/monitors'
import { ActionError } from './shared'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ResumeMonitorAction({ feed }: FixActionProps) {
  const id = feed.params?.monitor_id
  if (!id) return null
  return <Resume id={id} name={feed.params?.name ?? id} />
}

function Resume({ id, name }: { id: string; name: string }) {
  const { t } = useTranslation('statusFix')
  const update = useUpdateMonitor()
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={update.isPending || update.isSuccess}
        aria-label={t('pausedMonitor.label', { name })}
        onClick={() => {
          update.mutate(
            { id, input: { enabled: true } },
            { onSuccess: refresh },
          )
        }}
      >
        {t('pausedMonitor.button')}
      </Button>
      <ActionError error={update.error} />
    </>
  )
}

// ref: afb164dcd2d8
