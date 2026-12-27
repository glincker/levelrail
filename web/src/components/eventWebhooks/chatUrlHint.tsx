import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useCreateNotificationChannel } from '../../queries/notificationChannels'
import { chatWebhookKind } from './chatWebhookKind'

const LABELS = { slack: 'Slack', discord: 'Discord' } as const

// Chat webhooks refuse the raw JSON payload, so offer a channel that formats it.
export function ChatUrlHint({
  url,
  name,
}: Readonly<{ url: string; name: string }>) {
  const { t } = useTranslation('eventWebhooks')
  const create = useCreateNotificationChannel()
  const kind = chatWebhookKind(url)
  if (!kind) return null
  const service = LABELS[kind]

  return (
    <Alert>
      <AlertDescription className="space-y-2">
        {create.isSuccess ? (
          <p>
            {t('chatHint.made', { name: create.data.name })}{' '}
            <a className="underline" href="/settings/notification-channels">
              {t('chatHint.view')}
            </a>
          </p>
        ) : (
          <>
            <p>{t('chatHint.body', { service })}</p>
            <Button
              type="button"
              variant="outline"
              disabled={create.isPending}
              onClick={() => {
                create.mutate({
                  name: name.trim() || service,
                  kind,
                  notify_url: url.trim(),
                })
              }}
            >
              {create.isPending ? t('chatHint.making') : t('chatHint.make')}
            </Button>
          </>
        )}
        {create.isError ? (
          <p className="text-destructive">{create.error.message}</p>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: 5f23a7f65e82
