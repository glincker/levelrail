import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { GitSourceCopyField } from './GitSourceCopyField'
import { ManualWebhookSteps } from './ManualWebhookSteps'

// Shown when a source connected but no webhook could be registered for it.
export function GitSourceWebhookBanner({
  repoUrl,
  webhookUrl,
  webhookSecret,
  webhookError,
}: Readonly<{
  repoUrl: string | undefined
  webhookUrl: string
  webhookSecret: string
  webhookError?: string
}>) {
  const { t } = useTranslation('gitSource')
  return (
    <Alert>
      <AlertDescription className="space-y-2">
        <p>
          {t('manualWebhook.connected')}{' '}
          {webhookError ?? t('manualWebhook.noAuto')}
        </p>
        <GitSourceCopyField
          id="git-banner-webhook-url"
          label={t('justConnected.webhookUrl')}
          value={webhookUrl}
        />
        <GitSourceCopyField
          id="git-banner-webhook-secret"
          label={t('justConnected.webhookSecret')}
          value={webhookSecret}
        />
        <ManualWebhookSteps repoUrl={repoUrl} />
      </AlertDescription>
    </Alert>
  )
}
