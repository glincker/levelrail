import { Card } from '@/components/ui/card'
import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { SectionTitle } from '@/components/ui/typography'
import { cn } from '@/lib/utils'
import { useDomainErrorPages } from '../../queries/domainErrorPages'
import { useDomainMaintenance } from '../../queries/domainMaintenance'
import { useDomainSearchVisibility } from '../../queries/domainSearchVisibility'
import { DomainApiKeysControl } from '../DomainApiKeysControl'
import { DomainAuthGateControl } from '../DomainAuthGateControl'
import { DomainBasicAuthControl } from '../DomainBasicAuthControl'
import { DomainClientCertControl } from '../DomainClientCertControl'
import { DomainErrorPagesControl } from '../DomainErrorPagesControl'
import { DomainMaintenanceControl } from '../DomainMaintenanceControl'
import { DomainSearchVisibilityControl } from '../DomainSearchVisibilityControl'
import { DomainWafControl } from '../DomainWafControl'
import { DomainWellKnownControl } from '../DomainWellKnownControl'
import { DomainTrafficLimitsControl } from './DomainTrafficLimitsControl'
import { CompactSettingsProvider } from './compactSettings'

const DomainTuningSection = lazy(
  () => import('../domain-tuning/DomainTuningSection'),
)

// One row: the setting name on the left names the subject of its status, the control sits right.
function SettingRow({
  label,
  children,
}: {
  label: string
  children: ReactNode
}) {
  return (
    <li className="grid gap-1 py-2 first:pt-0 last:pb-0 sm:grid-cols-[9rem_minmax(0,1fr)] sm:gap-3">
      <span className="pt-1.5 text-sm font-medium text-foreground">
        {label}
      </span>
      <div className="min-w-0">{children}</div>
    </li>
  )
}

function CardShell({
  title,
  children,
}: {
  title: ReactNode
  children: ReactNode
}) {
  return (
    <Card className="px-(--card-spacing)">
      <SectionTitle as="h2">{title}</SectionTitle>
      <CompactSettingsProvider value>
        <ul className="divide-y divide-border">{children}</ul>
      </CompactSettingsProvider>
    </Card>
  )
}

export function ProtectionCard({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domains')
  const { t: tKeys } = useTranslation('domainApiKeys')
  return (
    <CardShell title={t('detail.protection')}>
      <SettingRow label={t('moreOptions.chip.basicAuth')}>
        <DomainBasicAuthControl appName={appName} domain={domain} />
      </SettingRow>
      <SettingRow label={t('moreOptions.chip.authGate')}>
        <DomainAuthGateControl appName={appName} domain={domain} />
      </SettingRow>
      <SettingRow label={tKeys('row')}>
        <DomainApiKeysControl appName={appName} domain={domain} />
      </SettingRow>
      <SettingRow label={t('moreOptions.chip.waf')}>
        <DomainWafControl appName={appName} domain={domain} />
      </SettingRow>
      <SettingRow label={t('clientCert.row')}>
        <DomainClientCertControl appName={appName} domain={domain} />
      </SettingRow>
    </CardShell>
  )
}

// Same cached queries the rows use, so "is anything on" costs no extra request.
function useDeliveryActive(appName: string, domain: string): boolean {
  const maintenance = useDomainMaintenance(appName, domain).data
  const errorPages = useDomainErrorPages(appName, domain).data
  const search = useDomainSearchVisibility(appName, domain).data
  return (
    maintenance?.enabled === true ||
    (errorPages?.pages.length ?? 0) > 0 ||
    search?.hidden === true
  )
}

// Collapsed until opened, unless an option is on; the toggle stays usable when read-only.
export function DeliveryCard({
  appName,
  domain,
  disabled,
}: {
  appName: string
  domain: string
  disabled: boolean
}) {
  const { t } = useTranslation('domains')
  const active = useDeliveryActive(appName, domain)
  const [chosen, setChosen] = useState<boolean | null>(null)
  const open = chosen ?? active
  const panelId = `delivery-${domain}`
  return (
    <Card className="px-(--card-spacing)">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => {
          setChosen(!open)
        }}
        className="flex w-full items-center justify-between gap-2 rounded-sm text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        <SectionTitle as="h2">{t('detail.delivery')}</SectionTitle>
        <ChevronDownGlassIcon
          size="1.2em"
          aria-hidden="true"
          className={cn(
            'transition-transform motion-reduce:transition-none',
            open ? 'rotate-0' : '-rotate-90',
          )}
        />
      </button>
      <div id={panelId} hidden={!open}>
        <fieldset disabled={disabled} className="m-0 min-w-0 border-0 p-0">
          <CompactSettingsProvider value>
            <ul className="divide-y divide-border">
              <SettingRow label={t('moreOptions.chip.maintenance')}>
                <DomainMaintenanceControl appName={appName} domain={domain} />
              </SettingRow>
              <SettingRow label={t('moreOptions.chip.errorPages')}>
                <DomainErrorPagesControl appName={appName} domain={domain} />
              </SettingRow>
              <SettingRow label={t('wellKnown.row')}>
                <DomainWellKnownControl appName={appName} domain={domain} />
              </SettingRow>
              <SettingRow label={t('moreOptions.chip.hidden')}>
                <DomainSearchVisibilityControl
                  appName={appName}
                  domain={domain}
                />
              </SettingRow>
              <SettingRow label={t('limits.title')}>
                <DomainTrafficLimitsControl appName={appName} domain={domain} />
              </SettingRow>
              <SettingRow label={t('tuning.title')}>
                <Suspense fallback={null}>
                  <DomainTuningSection appName={appName} domain={domain} />
                </Suspense>
              </SettingRow>
            </ul>
          </CompactSettingsProvider>
        </fieldset>
      </div>
    </Card>
  )
}
