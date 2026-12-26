import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useTestExistingNotificationChannel } from '@/queries/notificationChannels'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function TestChannelAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const test = useTestExistingNotificationChannel()
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('write')
  const name = feed.params?.name ?? feed.subject
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        disabled={test.isPending}
        aria-label={t('channel.label', { name })}
        onClick={() => {
          // The item's subject is the channel id.
          test.mutate(feed.subject, { onSuccess: refresh })
        }}
      >
        {t('channel.button')}
      </Button>
      {test.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('channel.sent')}
        </span>
      ) : null}
      <ActionError error={test.error} />
    </>
  )
}

// ref: 34aeb94cafec
