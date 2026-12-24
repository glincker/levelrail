import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { DataListRow } from '@/components/ui/data-list-row'
import { SectionCard } from '@/components/ui/section-card'
import { CodeBlock } from '@/components/ui/code-block'
import { RuntimeSettingsButton } from './settingsKit/RuntimeSettingsButton'
import { HostFirewallToggle } from './HostFirewallToggle'
import { useHostFirewall } from '../queries/hostFirewall'
import type { HostFirewallPublishedPort } from '../types/hostFirewall'

const SSH_KEYS = ['firewall.ssh_ports'] as const
const LOOPBACK_BINDS = new Set(['127.0.0.1', '::1', 'localhost'])

function portState(
  p: HostFirewallPublishedPort,
  managed: boolean,
): {
  variant: 'success' | 'muted' | 'warning'
  label:
    | 'hostFirewall.notFiltered'
    | 'hostFirewall.notChecked'
    | 'hostFirewall.allowed'
    | 'hostFirewall.localOnly'
    | 'hostFirewall.notAllowed'
} {
  if (p.filtered === false)
    return { variant: 'warning', label: 'hostFirewall.notFiltered' }
  if (!managed) return { variant: 'muted', label: 'hostFirewall.notChecked' }
  if (p.allowed) return { variant: 'success', label: 'hostFirewall.allowed' }
  return LOOPBACK_BINDS.has(p.bind_address)
    ? { variant: 'muted', label: 'hostFirewall.localOnly' }
    : { variant: 'warning', label: 'hostFirewall.notAllowed' }
}

export function HostFirewallCard() {
  const { t } = useTranslation('settings')
  const { t: ti } = useTranslation('inlineSettings')
  const { data, refetch } = useHostFirewall()
  if (!data) return null
  const managed = data.managed ?? data.installed
  const backend = data.backend ?? (data.installed ? 'ufw' : 'none')
  const statusKey = managed
    ? data.active
      ? 'hostFirewall.statusOn'
      : 'hostFirewall.statusOff'
    : backend === 'none'
      ? 'hostFirewall.statusNone'
      : 'hostFirewall.statusUnmanaged'

  const helpKey = managed
    ? 'hostFirewall.description'
    : backend === 'none'
      ? 'hostFirewall.noneHelp'
      : 'hostFirewall.unmanagedHelp'

  return (
    <SectionCard
      icon={<ShieldCheckGlassIcon className="size-5" />}
      title={t('hostFirewall.title')}
      description={t(helpKey)}
      actions={
        <Badge variant={data.active ? 'success' : 'muted'}>
          {t(statusKey, { backend })}
        </Badge>
      }
    >
      <div className="space-y-3 text-sm">
        {!managed && data.detail ? (
          <p className="text-xs text-muted-foreground">{data.detail}</p>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {t('hostFirewall.required')}:{' '}
          <span className="break-all font-mono">
            {data.required.map((p) => `${p.port}/${p.protocol}`).join(', ')}
          </span>
        </p>
        {data.published_ports?.length ? (
          <ul aria-label={t('hostFirewall.published')}>
            {data.published_ports.map((p) => {
              const state = portState(p, managed)
              return (
                <DataListRow
                  key={`${p.port}/${p.protocol}/${p.app}/${p.service ?? ''}`}
                  title={
                    <span className="flex items-center gap-1.5">
                      <span className="font-mono">{p.port}</span>
                      <Badge variant={p.protocol === 'udp' ? 'info' : 'muted'}>
                        {p.protocol.toUpperCase()}
                      </Badge>
                    </span>
                  }
                  subtitle={
                    <>
                      <span>
                        {p.service ? `${p.app} / ${p.service}` : p.app}
                      </span>
                      {' · '}
                      <span className="font-mono">{p.bind_address}</span>
                    </>
                  }
                  status={
                    <Badge variant={state.variant}>{t(state.label)}</Badge>
                  }
                />
              )
            })}
          </ul>
        ) : null}
        {!managed && data.commands?.length ? (
          <div className="space-y-1.5">
            <p className="text-xs text-muted-foreground">
              {t('hostFirewall.guidance')}
            </p>
            <CodeBlock code={data.commands.join('\n')} language="bash" />
          </div>
        ) : null}
        {managed ? (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-muted-foreground">
              {t('hostFirewall.sshNote')}
            </p>
            <RuntimeSettingsButton
              title={ti('titles.sshPorts')}
              settingKeys={SSH_KEYS}
              onClosed={() => void refetch()}
            />
          </div>
        ) : null}
        {managed ? <HostFirewallToggle /> : null}
      </div>
    </SectionCard>
  )
}
