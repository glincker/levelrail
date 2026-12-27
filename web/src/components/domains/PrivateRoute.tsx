import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { recheckDomain } from '../../queries/domainCheck'
import { useSetDomainReach } from '../../queries/domainReach'
import { CopyRow } from './CopyRow'

/** PrivateRoute points a domain at the tailnet address and keeps it off the public internet. */
export function PrivateRoute({
  app,
  domain,
  address,
  onBack,
  onDone,
}: {
  app: string
  domain: string
  address: string
  onBack: () => void
  onDone: () => void
}) {
  const { t } = useTranslation('domainAttach')
  const { t: tDomains } = useTranslation('domains')
  const qc = useQueryClient()
  const save = useSetDomainReach(domain)
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">{t('private.body')}</p>
      <div className="space-y-1">
        <CopyRow
          label={tDomains('addWizard.step2.type')}
          value={address.includes(':') ? 'AAAA' : 'A'}
        />
        <CopyRow label={tDomains('addWizard.step2.name')} value={domain} />
        <CopyRow label={tDomains('addWizard.step2.value')} value={address} />
      </div>
      {save.error ? (
        <p className="text-sm text-tone-danger" role="alert">
          {save.error.message}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('private.back')}
        </Button>
        <Button
          type="button"
          disabled={save.isPending}
          onClick={() => {
            save.mutate(
              { mode: 'tailnet', confirm: false },
              {
                onSuccess: () => {
                  void recheckDomain(qc, app, domain)
                  onDone()
                },
              },
            )
          }}
        >
          {save.isPending ? t('private.saving') : t('private.apply')}
        </Button>
      </div>
    </div>
  )
}

// ref: be52002e42cf
