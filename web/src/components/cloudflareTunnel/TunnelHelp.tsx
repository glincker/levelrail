import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import type {
  CloudflareTunnelSettings,
  TunnelServices,
} from '@/queries/cloudflareTunnel'
import { Summary } from '@/components/ui/summary'
import { ConnectorGuide } from './ConnectorGuide'
import { ServiceUrl } from './ServiceUrl'

const DASHBOARD_URL = 'https://dash.cloudflare.com/?to=/:account/tunnels'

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
    <div
      role="alert"
      className="space-y-2 rounded-lg border border-tone-warning-border bg-tone-warning-soft p-3 text-sm"
    >
      <p className="font-medium text-foreground">{t('blocked.title')}</p>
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
  services,
}: Readonly<{ defaultOpen: boolean; services?: TunnelServices }>) {
  const { t } = useTranslation('cloudflareTunnel')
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
          {services ? (
            <>
              <ServiceUrl url={services.apps} label={t('steps.appsLabel')} />
              {services.dashboard ? (
                <ServiceUrl
                  url={services.dashboard}
                  label={t('steps.dashboardLabel')}
                />
              ) : null}
            </>
          ) : null}
          <p>{t('steps.originNote')}</p>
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
  services,
  dsm,
  defaultOpen,
}: Readonly<{
  network?: string
  services?: TunnelServices
  dsm?: boolean
  defaultOpen: boolean
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <Disclosure title={t('firewall.title')} defaultOpen={defaultOpen}>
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
    </Disclosure>
  )
}

// ref: d124450d63b3
