import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import type {
  CloudflareTunnelSettings,
  TunnelServices,
} from '@/queries/cloudflareTunnel'
import { InfoTip } from '@/components/kit'
import { Summary } from '@/components/ui/summary'
import { ConnectorGuide } from './ConnectorGuide'
import { ServiceUrl } from './ServiceUrl'

// The ports the service URLs really use.
function firewallPorts(services?: TunnelServices): number[] {
  const ports = [services?.apps, services?.dashboard].flatMap((url) => {
    const port = url ? /:(\d+)$/.exec(url)?.[1] : undefined
    return port ? [Number(port)] : []
  })
  return [...new Set(ports)]
}

function firewallCommand(network: string, port: number): string {
  const subnet = `$(docker network inspect ${network} -f '{{(index .IPAM.Config 0).Subnet}}')`
  return `sudo ufw allow from "${subnet}" to any port ${String(port)} proto tcp`
}

export function TunnelBlockedNotice({
  settings,
}: Readonly<{
  settings: Pick<
    CloudflareTunnelSettings,
    'network' | 'subnet' | 'commands' | 'dsm'
  >
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <div role="alert" className="space-y-3 text-sm">
      <p className="break-words text-foreground">
        {t(settings.dsm ? 'blocked.dsm' : 'blocked.body', {
          network: settings.network,
          subnet: settings.subnet,
        })}
      </p>
      {settings.commands?.map((command) => (
        <CommandBlock key={command} code={command} wrap />
      ))}
    </div>
  )
}

/** One row of the More list; rows share a border so the list reads as one block. */
export function HelpRow({
  title,
  defaultOpen = false,
  children,
}: Readonly<{ title: string; defaultOpen?: boolean; children: ReactNode }>) {
  return (
    <details open={defaultOpen}>
      <Summary className="min-h-11 text-sm font-medium text-foreground">
        {title}
      </Summary>
      <div className="space-y-3 pt-1 pb-4 pl-5.5 text-sm text-foreground">
        {children}
      </div>
    </details>
  )
}

/** The addresses a Cloudflare route has to point at. */
export function TunnelServiceUrls({
  services,
}: Readonly<{ services: TunnelServices }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-1.5 text-sm text-foreground">
        {t('setup.route')}
        <InfoTip compact>{t('steps.originNote')}</InfoTip>
      </div>
      <ServiceUrl url={services.apps} label={t('steps.appsLabel')} />
      {services.dashboard ? (
        <ServiceUrl
          url={services.dashboard}
          label={t('steps.dashboardLabel')}
        />
      ) : null}
    </div>
  )
}

export function TunnelElsewhere({ dsm }: Readonly<{ dsm: boolean }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <HelpRow title={t('guide.elsewhere')}>
      <ConnectorGuide dsm={dsm} />
    </HelpRow>
  )
}

export function TunnelFirewallHelp({
  network,
  services,
  dsm,
}: Readonly<{
  network?: string
  services?: TunnelServices
  dsm?: boolean
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <HelpRow title={t('firewall.title')}>
      <p>
        {dsm
          ? t('firewall.dsm', { ports: firewallPorts(services).join(', ') })
          : t('firewall.body')}
      </p>
      {network && !dsm
        ? firewallPorts(services).map((port) => (
            <CommandBlock
              key={port}
              code={firewallCommand(network, port)}
              wrap
            />
          ))
        : null}
    </HelpRow>
  )
}

// ref: d124450d63b3
