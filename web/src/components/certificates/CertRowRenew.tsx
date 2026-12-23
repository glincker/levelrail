import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { renewOutcome } from '../../lib/certExpiry'
import { formatDate } from '../../lib/formatDate'
import { certificatesKeys } from '../../queries/certificates'
import type { AcmeFailure } from '../../queries/domainCheck'
import { useRenewDomainCertificate } from '../../queries/domainTlsCert'
import { AcmeFailureHint } from '../AcmeFailureHint'

// Re-read the list while waiting, since the new certificate only exists after
// the next reconcile pass.
const POLL_MS = Number(import.meta.env.VITE_CERT_RENEW_POLL_MS ?? 4000)
const POLL_MAX = Number(import.meta.env.VITE_CERT_RENEW_POLL_MAX ?? 15)

/** Renew button plus its result on the same row, no toast. */
export function CertRowRenew({
  appName,
  domain,
  notAfter,
  failure,
}: {
  appName: string
  domain: string
  notAfter?: string
  failure?: AcmeFailure
}) {
  const { t } = useTranslation('https')
  const qc = useQueryClient()
  const renew = useRenewDomainCertificate(appName, domain)
  const [asked, setAsked] = useState<{ at: number; before?: string } | null>(
    null,
  )
  const outcome = renewOutcome(
    renew.isSuccess ? (asked?.at ?? null) : null,
    asked?.before,
    notAfter,
    failure,
  )

  useEffect(() => {
    if (outcome.kind !== 'waiting') return
    let n = 0
    const id = window.setInterval(() => {
      n += 1
      void qc.invalidateQueries({ queryKey: certificatesKeys.all })
      if (n >= POLL_MAX) window.clearInterval(id)
    }, POLL_MS)
    return () => {
      window.clearInterval(id)
    }
  }, [outcome.kind, qc])

  return (
    <div className="flex min-w-0 flex-col items-end gap-1">
      <RoleGate ability="write:sensitive">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={renew.isPending}
          onClick={() => {
            setAsked({ at: Date.now(), before: notAfter })
            renew.mutate()
          }}
        >
          <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
          {renew.isPending
            ? t('certHub.renew.pending')
            : t('certHub.renew.now')}
        </Button>
      </RoleGate>
      <div role="status" aria-live="polite" className="max-w-full text-xs">
        {renew.isError ? (
          <p className="text-tone-danger">
            {t('certHub.renew.failed', { message: renew.error.message })}
          </p>
        ) : outcome.kind === 'waiting' ? (
          <p className="text-muted-foreground">{t('certHub.renew.waiting')}</p>
        ) : outcome.kind === 'renewed' ? (
          <p className="text-tone-success">
            {t('certHub.renew.done', { date: formatDate(outcome.until) })}
          </p>
        ) : outcome.kind === 'failed' ? (
          <AcmeFailureHint failure={outcome.failure} />
        ) : null}
      </div>
    </div>
  )
}

// ref: 69ba3f46cfd2
