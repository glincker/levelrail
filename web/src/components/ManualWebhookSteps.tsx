import { useTranslation } from 'react-i18next'
import { providerWebhooksUrl } from '../lib/webhookOutcome'

// What to set at the Git host when the hook is added by hand.
export function ManualWebhookSteps({
  repoUrl,
}: Readonly<{ repoUrl: string | undefined }>) {
  const { t } = useTranslation('gitSource')
  const url = repoUrl ? providerWebhooksUrl(repoUrl) : null
  return (
    <p className="text-xs text-muted-foreground">
      {t('manualWebhook.steps')}{' '}
      {url ? (
        <a
          href={url}
          target="_blank"
          rel="noopener noreferrer"
          className="underline underline-offset-2"
        >
          {t('manualWebhook.open')}
        </a>
      ) : null}
    </p>
  )
}

// ref: 1bfd25874cd0
