import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useOnboardingFlow } from './onboardingContext'
import type { ServerAttention } from './useServerAttention'

/** ServerAttentionPanel names each failed check and opens the server step, where its fix is. */
export function ServerAttentionPanel({
  attention: { failed, unanswered, needed },
}: {
  attention: ServerAttention
}) {
  const { t } = useTranslation('onboarding')
  const { intent, update, goTo } = useOnboardingFlow()
  if (!needed) return null
  return (
    <div className="space-y-3 rounded-2xl bg-tone-warning-soft p-4 text-left">
      <ul className="space-y-2">
        {failed.map((check) => (
          <li key={`${check.code}-${check.name}`} className="flex gap-2.5">
            <CircleAlertGlassIcon
              aria-hidden="true"
              className="mt-0.5 size-5 shrink-0 text-tone-warning"
            />
            <div className="min-w-0 text-sm">
              <p className="font-medium wrap-anywhere">{check.name}</p>
              <p className="wrap-anywhere text-muted-foreground">
                {check.message}
              </p>
            </div>
          </li>
        ))}
      </ul>
      {unanswered ? <p className="text-sm">{t('server.failed')}</p> : null}
      <Button
        type="button"
        size="sm"
        onClick={() => {
          // Only looking around leaves the server step out of the path.
          if (intent === 'look') update({ intent: 'ready' })
          goTo('server')
        }}
      >
        {t('finish.fixServer')}
        <ArrowRightGlassIcon aria-hidden="true" />
      </Button>
    </div>
  )
}

// ref: 2684cc3e1091
