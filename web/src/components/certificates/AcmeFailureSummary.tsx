import { useTranslation } from 'react-i18next'
import { CopyButton } from '@/components/ui/copy-button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '@/hooks/useAbilities'
import { acmeFailureKey, acmeRetryAfter } from '../../lib/acmeFailureKey'
import type { AcmeFailure } from '../../queries/domainCheck'
import { RenewCertificateButton } from '../RenewCertificateButton'

/**
 * One plain sentence for a failed certificate request, the raw CA text on one
 * line with copy, and one retry that is only offered when it can succeed.
 */
export function AcmeFailureSummary({
  failure,
  appName,
  domain,
  canRetry,
}: {
  failure: AcmeFailure
  appName?: string
  domain: string
  canRetry: boolean
}) {
  const { t } = useTranslation('https')
  const { can } = useAbilities()
  const raw = failure.error || failure.reason
  const key = acmeFailureKey(raw)
  const retryAfter = key === 'rate_limit' ? acmeRetryAfter(raw) : undefined
  const sentence =
    key === 'rate_limit' && retryAfter
      ? t('certHub.acmeFail.rate_limit_at', { time: retryAfter })
      : t(`certHub.acmeFail.${key}`)
  const showRetry =
    canRetry &&
    Boolean(appName) &&
    key !== 'rate_limit' &&
    can('write:sensitive')

  return (
    <div
      role="alert"
      className="space-y-1.5 rounded-md border border-tone-danger-border bg-tone-danger-soft px-3 py-2 text-xs"
    >
      <p className="text-tone-danger">{sentence}</p>
      <div className="flex flex-wrap items-center justify-between gap-2">
        {raw ? (
          <div className="flex min-w-0 flex-1 items-center gap-2 text-muted-foreground">
            <TruncatedText text={raw} className="flex-1 font-mono" />
            <CopyButton value={raw} variant="ghost" />
          </div>
        ) : null}
        {showRetry && appName ? (
          <RenewCertificateButton
            appName={appName}
            domain={domain}
            className="max-sm:min-h-8"
          />
        ) : null}
      </div>
    </div>
  )
}

// ref: 9aaf821aebd5
