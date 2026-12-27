import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useIsRoot } from '@/hooks/useIsRoot'
import { BrandTile } from '../BrandLogoBadge'
import { dnsProviderBrand } from '../../lib/providerBrands'
import {
  useDisableLanDomain,
  useLanDomainSetup,
  useLanDomainStatus,
  type LanDomainStatus,
} from '../../queries/lanDomain'

export const LAN_DOMAIN_ANCHOR = 'lan-domain'
const POLL_MS = Number(import.meta.env.VITE_LAN_DOMAIN_POLL_MS ?? 10_000)

export function LanDomainCard({ id }: { id?: string } = {}) {
  const { t } = useTranslation('lanDomain')
  const status = useLanDomainStatus(POLL_MS)
  const isRoot = useIsRoot()
  return (
    <SettingsSection
      id={id}
      icon={<GlobeGlassIcon size="1.2em" />}
      title={t('title')}
      description={t('description')}
      summary={t('description')}
    >
      <div className="px-4 py-3 space-y-3">
        {isRoot ? null : (
          <p className="text-sm text-muted-foreground">{t('readOnly')}</p>
        )}
        {status.isPending ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('loading')}
          </p>
        ) : status.isError ? (
          <LoadError
            error={status.error}
            onRetry={() => void status.refetch()}
          />
        ) : status.data.enabled ? (
          <LanDomainOn status={status.data} canEdit={isRoot} />
        ) : (
          <LanDomainSetupForm
            detected={status.data.address ?? ''}
            canEdit={isRoot}
          />
        )}
      </div>
    </SettingsSection>
  )
}

function LanDomainOn({
  status,
  canEdit,
}: {
  status: LanDomainStatus
  canEdit: boolean
}) {
  const { t } = useTranslation('lanDomain')
  const disable = useDisableLanDomain()
  const provider = status.provider ?? ''
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-sm">
          {t('on.record', {
            domain: status.domain,
            address: status.record_value ?? status.address ?? '',
          })}
        </span>
        <Badge variant={status.certificate === 'ok' ? 'success' : 'muted'}>
          {t(`certificate.${status.certificate}`)}
        </Badge>
        {provider ? (
          <BrandTile
            name={dnsProviderBrand(provider)}
            label={provider}
            size="xs"
          />
        ) : null}
      </div>
      <ul className="list-disc pl-5 text-sm text-muted-foreground">
        {status.next_actions.map((a) => (
          <li key={a}>{a}</li>
        ))}
      </ul>
      <p className="text-sm text-muted-foreground">{t('rebindingNote')}</p>
      <Button
        type="button"
        variant="outline"
        disabled={!canEdit || disable.isPending}
        onClick={() => {
          disable.mutate()
        }}
      >
        {t('on.disable')}
      </Button>
      {disable.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {disable.error.message}
        </p>
      ) : null}
    </div>
  )
}

function LanDomainSetupForm({
  detected,
  canEdit,
}: {
  detected: string
  canEdit: boolean
}) {
  const { t } = useTranslation('lanDomain')
  const [domain, setDomain] = useState('')
  const [address, setAddress] = useState('')
  const setup = useLanDomainSetup()
  const plan = setup.data
  const record = plan?.dns.record
  const conflict = plan?.dns.planned === 'conflict'

  function run(confirm: boolean, replace: boolean) {
    setup.mutate({
      domain: domain.trim().toLowerCase(),
      address: address.trim(),
      confirm,
      replace,
    })
  }

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        run(false, false)
      }}
    >
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1.5">
          <Label htmlFor="lan-domain-input">{t('domainLabel')}</Label>
          <Input
            id="lan-domain-input"
            className="w-64 font-mono"
            value={domain}
            placeholder={t('domainPlaceholder')}
            disabled={!canEdit}
            onChange={(e) => {
              setDomain(e.target.value)
              setup.reset()
            }}
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="lan-address-input">{t('addressLabel')}</Label>
          <Input
            id="lan-address-input"
            className="w-44 font-mono"
            value={address}
            placeholder={detected}
            disabled={!canEdit}
            onChange={(e) => {
              setAddress(e.target.value)
              setup.reset()
            }}
          />
        </div>
        <Button
          type="submit"
          disabled={!canEdit || domain.trim() === '' || setup.isPending}
        >
          {t('preview')}
        </Button>
      </div>
      {record ? (
        <p className="font-mono text-sm" aria-live="polite">
          {t('plan', {
            type: record.type,
            name: record.name,
            value: record.value,
          })}
        </p>
      ) : null}
      {plan?.dns.message ? (
        <p className="text-sm text-muted-foreground">{plan.dns.message}</p>
      ) : null}
      {conflict
        ? plan?.dns.replaced?.map((old) => (
            <p key={`${old.type} ${old.value}`} className="font-mono text-sm">
              {t('existing', {
                type: old.type,
                name: old.name,
                value: old.value,
              })}
            </p>
          ))
        : null}
      {record ? (
        <Button
          type="button"
          variant={conflict ? 'destructive' : 'default'}
          disabled={!canEdit || setup.isPending}
          onClick={() => {
            run(true, conflict)
          }}
        >
          {conflict ? t('replace') : t('confirm')}
        </Button>
      ) : null}
      {setup.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {setup.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: 6b0cc0e05dd4
