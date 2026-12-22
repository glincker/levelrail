import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import type { CloudflareTunnelSettings } from '@/queries/cloudflareTunnel'
import { Summary } from '@/components/ui/summary'
import { ConnectorGuide } from './ConnectorGuide'
import { lanServiceUrl } from './connectorCommands'

const DASHBOARD_URL = 'https://dash.cloudflare.com/?to=/:account/tunnels'
const INGRESS_SERVICE_URL = 'https://host.docker.internal:443'
const DASHBOARD_SERVICE_URL = 'http://host.docker.internal:8080'
const FIREWALL_PORTS = [443, 8080] as const

function firewallCommand(network: string, port: number): string {
  const subnet = `$(docker network inspect ${network} -f '{{(index .IPAM.Config 0).Subnet}}')`
  return `sudo ufw allow from "${subnet}" to any port ${String(port)} proto tcp`
}

export function TunnelBlockedNotice({
  settings,
}: Readonly<{
  settings: Pick<CloudflareTunnelSettings, 'network' | 'subnet' | 'commands'>
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <div
      role="alert"
      className="space-y-2 rounded-lg border border-tone-warning-border bg-tone-warning-soft p-3 text-sm"
    >
      <p className="font-medium text-foreground">{t('blocked.title')}</p>
      <p className="break-words text-foreground">
        {t('blocked.body', {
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

function Disclosure({
  title,
  defaultOpen,
  children,
}: Readonly<{ title: string; defaultOpen: boolean; children: ReactNode }>) {
  return (
    <details open={defaultOpen} className="rounded-lg border border-border">
      <Summary className="rounded-lg px-3 py-2 text-sm font-medium text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
        {title}
      </Summary>
      <div className="space-y-3 px-3 pb-3 text-sm text-muted-foreground">
        {children}
      </div>
    </details>
  )
}

export function TunnelSetupSteps({
  defaultOpen,
}: Readonly<{ defaultOpen: boolean }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const lan = lanServiceUrl()
  return (
    <Disclosure title={t('steps.title')} defaultOpen={defaultOpen}>
      <ol className="list-decimal space-y-2 pl-5">
        <li>
          {t('steps.create')}{' '}
          <a
            href={DASHBOARD_URL}
            target="_blank"
            rel="noreferrer"
            className="text-foreground underline underline-offset-2"
          >
            {t('steps.openCloudflare')}
          </a>
        </li>
        <li>{t('steps.copy')}</li>
        <li>{t('steps.paste')}</li>
        <li className="space-y-2">
          <p>{t('steps.route')}</p>
          <dl className="grid gap-x-3 gap-y-1 sm:grid-cols-[auto_1fr]">
            <dt>{t('steps.appsLabel')}</dt>
            <dd className="font-mono text-xs break-all text-foreground">
              {INGRESS_SERVICE_URL}
            </dd>
            <dt>{t('steps.dashboardLabel')}</dt>
            <dd className="font-mono text-xs break-all text-foreground">
              {DASHBOARD_SERVICE_URL}
            </dd>
          </dl>
          <p>{t('steps.originNote')}</p>
          {lan ? <p>{t('steps.lanNote', { url: lan })}</p> : null}
        </li>
      </ol>
    </Disclosure>
  )
}

export function TunnelElsewhere() {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <Disclosure title={t('guide.elsewhere')} defaultOpen={false}>
      <ConnectorGuide />
    </Disclosure>
  )
}

export function TunnelFirewallHelp({
  network,
  defaultOpen,
}: Readonly<{ network?: string; defaultOpen: boolean }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <Disclosure title={t('firewall.title')} defaultOpen={defaultOpen}>
      <p>{t('firewall.body')}</p>
      {network
        ? FIREWALL_PORTS.map((port) => (
            <CommandBlock
              key={port}
              code={firewallCommand(network, port)}
              wrap
            />
          ))
        : null}
    </Disclosure>
  )
}

// ref: d124450d63b3
