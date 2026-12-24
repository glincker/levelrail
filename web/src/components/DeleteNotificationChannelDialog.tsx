import { lazy, Suspense, useState } from 'react'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { NotificationChannel } from '../types/notificationChannel'

const ChannelReplacePanel = lazy(() =>
  import('./notifications/ChannelReplacePanel').then((m) => ({
    default: m.ChannelReplacePanel,
  })),
)

// Deleting is never blocked by the server, so the panel shows what would go quiet first.
export function DeleteNotificationChannelDialog({
  channel,
}: {
  channel: NotificationChannel
}) {
  const { t } = useTranslation('common')
  const [open, setOpen] = useState(false)

  return (
    <>
      <Button
        variant="destructive"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <TrashGlassIcon className="size-5" aria-hidden="true" />
        {t('confirmAction.backupTarget.trigger')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <ChannelReplacePanel
            channel={channel}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
