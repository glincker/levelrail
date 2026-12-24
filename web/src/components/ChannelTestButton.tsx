import { useTranslation } from 'react-i18next'
import { SendGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useTestExistingNotificationChannel } from '../queries/notificationChannels'

// Sends a real test message through a saved channel and keeps the outcome
// next to the button, so a broken destination is found before a deploy.
export default function ChannelTestButton({
  channelId,
}: {
  channelId: string
}) {
  const { t } = useTranslation('deploys')
  const test = useTestExistingNotificationChannel()

  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={test.isPending}
        onClick={() => {
          test.mutate(channelId)
        }}
      >
        <SendGlassIcon className="size-5" aria-hidden="true" />
        {test.isPending ? t('notifyTest.sending') : t('notifyTest.send')}
      </Button>
      <span role="status" className="text-xs">
        {test.isSuccess ? (
          <span className="text-muted-foreground">{t('notifyTest.ok')}</span>
        ) : test.isError ? (
          <span className="break-all text-destructive">
            {t('notifyTest.failed', { message: test.error.message })}
          </span>
        ) : null}
      </span>
    </span>
  )
}

// ref: 9c9989384a18
