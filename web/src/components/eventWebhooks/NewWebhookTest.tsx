import { useTranslation } from 'react-i18next'
import { SendGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useTestEventWebhook } from '../../queries/eventWebhooks'
import type { EventWebhook } from '../../types/eventWebhooks'

// Lets the receiver be verified while the signing secret is still on screen.
export default function NewWebhookTest({ webhook }: { webhook: EventWebhook }) {
  const { t } = useTranslation('eventWebhooks')
  const test = useTestEventWebhook()
  const failure = test.error?.message ?? test.data?.error ?? ''

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={test.isPending}
        onClick={() => {
          test.mutate(webhook.id)
        }}
      >
        <SendGlassIcon className="size-5" aria-hidden="true" />
        {test.isPending ? t('card.testing') : t('card.test')}
      </Button>
      <p role="status" className="text-xs break-all">
        {test.data?.ok ? (
          <span className="text-muted-foreground">
            {t('card.testOk', { name: webhook.name })}
          </span>
        ) : test.isError || test.data ? (
          <span className="text-destructive">
            {t('card.testFailed', { name: webhook.name, message: failure })}
          </span>
        ) : null}
      </p>
    </div>
  )
}

// ref: 6268669098b0
