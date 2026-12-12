import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { useRenewCertificate } from '../../queries/domainCert'

// Renew drops the stored certificate before reissuing, so it asks first.
export function RenewCertButton({
  app,
  domain,
}: Readonly<{ app: string; domain: string }>) {
  const { t } = useTranslation('domains')
  const renew = useRenewCertificate(app, domain)
  return (
    <ConfirmAction
      title={t('page.cert.renewTitle', { domain })}
      consequences={[t('page.cert.renewConsequence')]}
      confirmLabel={t('page.cert.renew')}
      pending={renew.isPending}
      error={renew.error?.message}
      onOpenChange={() => {
        renew.reset()
      }}
      onConfirm={(close) => {
        renew.mutate(undefined, {
          onSuccess: () => {
            toast.add({ title: t('page.cert.renewRequested', { domain }) })
            close()
          },
        })
      }}
      trigger={(open) => (
        <RoleGate ability="root">
          <Button
            type="button"
            size="xs"
            variant="outline"
            aria-label={t('page.cert.renewLabel', { domain })}
            onClick={open}
          >
            <RefreshCwGlassIcon className="size-4" aria-hidden="true" />
            {t('page.cert.renew')}
          </Button>
        </RoleGate>
      )}
    />
  )
}

// ref: 84b7a9a442cb
