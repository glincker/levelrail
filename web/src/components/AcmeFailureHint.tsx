import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { acmeFailureKey, acmeRetryAfter } from '../lib/acmeFailureKey'
import type { AcmeFailure } from '../queries/domainCheck'
import { BriefText } from '@/components/ui/brief-text'

// Why a certificate is missing or stuck, in the CA's own words, with the
// one concrete step that usually fixes it.
export function AcmeFailureHint({
  failure,
  compact = false,
}: {
  failure: AcmeFailure
  compact?: boolean
}) {
  const { t } = useTranslation(['domains', 'https'])
  const raw = failure.error || failure.reason
  const key = acmeFailureKey(raw)
  const retryAfter = key === 'rate_limit' ? acmeRetryAfter(raw) : undefined
  // The server's generic action cannot name a refused DNS token or a retry time.
  const next =
    key === 'dns_permission'
      ? t('https:certHub.acmeFail.dns_permission')
      : retryAfter
        ? t('https:certHub.acmeFail.rate_limit_at', { time: retryAfter })
        : t(`acme.action.${failure.action}`)
  return (
    <div
      role="status"
      className="space-y-1 rounded-md border border-destructive/30 bg-destructive/5 p-2 text-sm"
    >
      <p className="flex items-center gap-1.5 font-medium text-foreground">
        <CircleAlertGlassIcon
          className="size-5 shrink-0 text-tone-danger"
          aria-hidden="true"
        />
        {failure.renewal ? t('acme.renewalTitle') : t('acme.title')}
      </p>
      {compact || !failure.error ? null : (
        <div className="break-words text-muted-foreground">
          <p className="text-xs">{t('acme.caError')}</p>
          <code className="block max-h-40 overflow-y-auto font-mono">
            {failure.error}
          </code>
        </div>
      )}
      <BriefText text={next} className="text-foreground" />
    </div>
  )
}
