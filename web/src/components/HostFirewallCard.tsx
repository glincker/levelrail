import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { FlameGlassIcon } from '@thesvg/ui-react'
import { CardLoading, RailRow } from '@/components/account/AccountCardStates'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { GlassTile } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
import { SectionCard } from '@/components/ui/section-card'
import { RuntimeSettingsButton } from './settingsKit/RuntimeSettingsButton'
import { HostFirewallToggle } from './HostFirewallToggle'
import { hostFacts } from './hostfirewall/firewallState'
import { useHostFirewall } from '../queries/hostFirewall'

const SSH_KEYS = ['firewall.ssh_ports'] as const

export function HostFirewallCard() {
  const { t } = useTranslation('settings')
  const { t: ti } = useTranslation('inlineSettings')
  const { data, isPending, refetch } = useHostFirewall()
  // A failed read is reported once, by the next step card, with a retry.
  if (!data) return isPending ? <CardLoading rows={3} /> : null
  const { managed, backend } = hostFacts(data)
  const statusKey = managed
    ? data.active
      ? 'hostFirewall.statusOn'
      : 'hostFirewall.statusOff'
    : backend === 'none'
      ? 'hostFirewall.statusNone'
      : 'hostFirewall.statusUnmanaged'
  const detail = !managed ? data.detail : undefined

  return (
    <SectionCard
      title={t('hostFirewall.title')}
      help={
        managed || detail ? (
          <InfoTip label={t('hostFirewall.title')}>
            {managed ? t('hostFirewall.description') : detail}
          </InfoTip>
        ) : null
      }
      actions={
        <Badge variant={data.active ? 'success' : 'muted'}>
          {t(statusKey, { backend })}
        </Badge>
      }
    >
      <div className="space-y-3 text-sm">
        <div className="space-y-1.5">
          <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
            {t('hostFirewall.required')}
            <InfoTip label={t('hostFirewall.required')}>
              {t('hostFirewall.keptOpenHelp')}
            </InfoTip>
          </div>
          <ul
            aria-label={t('hostFirewall.required')}
            className="flex flex-wrap gap-1.5"
          >
            {(data.required ?? []).map((p) => (
              <li key={`${p.port}/${p.protocol}`}>
                <Badge variant="outline" className="font-mono">
                  {p.port}/{p.protocol}
                </Badge>
              </li>
            ))}
          </ul>
        </div>
        {managed ? (
          <>
            <p className="text-xs text-muted-foreground">
              {t('hostFirewall.sshNote')}
            </p>
            <div className="flex flex-wrap items-center gap-2">
              <HostFirewallToggle />
              <RuntimeSettingsButton
                title={ti('titles.sshPorts')}
                settingKeys={SSH_KEYS}
                onClosed={() => void refetch()}
              />
            </div>
          </>
        ) : null}
      </div>
    </SectionCard>
  )
}

/** Points at the other firewall: the one that filters requests to apps. */
export function WebFirewallLink() {
  const { t } = useTranslation('settings')
  return (
    <SectionCard title={t('hostFirewall.webFirewall')}>
      <RailRow
        icon={
          <GlassTile tone="accent">
            <FlameGlassIcon />
          </GlassTile>
        }
        title={t('hostFirewall.webFirewallHint')}
        control={
          <Link
            to="/firewall"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('hostFirewall.open')}
          </Link>
        }
      />
    </SectionCard>
  )
}
