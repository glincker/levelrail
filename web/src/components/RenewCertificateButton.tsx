import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { acmeFailureKey, acmeRetryAfter } from '../lib/acmeFailureKey'
import { certificatesQueryOptions } from '../queries/certificates'
import { useRenewDomainCertificate } from '../queries/domainTlsCert'
import type { RenewCertificateResult } from '../queries/domainTlsCert'

// "Renew now" for one domain's automatically managed certificate. The server
// removes the stored certificate before a new one exists, so it asks first.
export function RenewCertificateButton({
  appName,
  domain,
  className,
}: {
  appName: string
  domain: string
  className?: string
}) {
  const renew = useRenewDomainCertificate(appName, domain)
  const { t } = useTranslation('https')
  const [confirming, setConfirming] = useState(false)

  function run() {
    setConfirming(false)
    renew.mutate(undefined, {
      onSuccess: (result: RenewCertificateResult) => {
        toast.add({
          title: t('certHub.renewToast.requested', { domain }),
          description: [
            result.had_stored_certificate
              ? t('certHub.renewToast.cleared')
              : t('certHub.renewToast.none'),
            result.previous_error
              ? lastError(t, result.previous_error, result.explanation)
              : '',
          ]
            .filter(Boolean)
            .join(' '),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('certHub.renewToast.failed', { domain }),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className={className}
        disabled={renew.isPending}
        title={t('certHub.renewToast.hint')}
        onClick={() => {
          setConfirming(true)
        }}
      >
        <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
        {renew.isPending ? t('certHub.renew.pending') : t('certHub.renew.now')}
      </Button>
      {confirming ? (
        <RenewConfirm
          domain={domain}
          onClose={() => {
            setConfirming(false)
          }}
          onConfirm={run}
        />
      ) : null}
    </>
  )
}

// The server's explanation is English, so it is only used for unknown errors.
function lastError(
  t: TFunction<'https'>,
  raw: string,
  explanation?: string,
): string {
  const key = acmeFailureKey(raw)
  const time = key === 'rate_limit' ? acmeRetryAfter(raw) : undefined
  const reason =
    key === 'unknown'
      ? explanation || raw
      : time
        ? t('certHub.acmeFail.rate_limit_at', { time })
        : t(`certHub.acmeFail.${key}`)
  return t('certHub.renewToast.lastError', { reason })
}

// Mounted only while open, so the CA's last error is read only when asked.
function RenewConfirm({
  domain,
  onClose,
  onConfirm,
}: {
  domain: string
  onClose: () => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('https')
  const { data } = useQuery({ ...certificatesQueryOptions(), retry: false })
  const failure = data?.find((c) => c.domain === domain)?.acme_failure
  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      tone="destructive"
      title={t('certHub.renewConfirm.title', { domain })}
      description={t('certHub.renewConfirm.description')}
      consequences={failure ? [lastError(t, failure.error)] : undefined}
      confirmLabel={t('certHub.renewConfirm.confirm')}
      onConfirm={onConfirm}
    />
  )
}
