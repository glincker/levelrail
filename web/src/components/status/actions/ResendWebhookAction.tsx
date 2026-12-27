import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

const ResendFailedDialog = lazy(() =>
  import('@/components/eventWebhooks/ResendFailedDialog').then((m) => ({
    default: m.ResendFailedDialog,
  })),
)

/** The dialog lists the failed deliveries and sends nothing until confirmed. */
export function ResendWebhookAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('root')
  const [open, setOpen] = useState(false)
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('webhook.label', {
          name: feed.params?.name ?? feed.subject,
        })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('webhook.button')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          {/* The item's subject is the webhook id. */}
          <ResendFailedDialog
            webhookId={feed.subject}
            onClose={() => {
              setOpen(false)
              refresh()
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: e93c15a0a477
