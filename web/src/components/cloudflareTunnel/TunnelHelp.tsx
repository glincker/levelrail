import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'

const DASHBOARD_URL = 'https://dash.cloudflare.com/?to=/:account/tunnels'
const INGRESS_SERVICE_URL = 'https://host.docker.internal:443'
const DASHBOARD_SERVICE_URL = 'http://host.docker.internal:8080'
const FIREWALL_COMMANDS = [
  'sudo ufw allow in on docker0 to any port 443 proto tcp',
  'sudo ufw allow in on docker0 to any port 8080 proto tcp',
] as const

function Disclosure({
  title,
  defaultOpen,
  children,
}: Readonly<{ title: string; defaultOpen: boolean; children: ReactNode }>) {
  return (
    <details open={defaultOpen} className="rounded-lg border border-border">
      <summary className="cursor-pointer rounded-lg px-3 py-2 text-sm font-medium text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
        {title}
      </summary>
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
        </li>
      </ol>
    </Disclosure>
  )
}

export function TunnelFirewallHelp({
  defaultOpen,
}: Readonly<{ defaultOpen: boolean }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <Disclosure title={t('firewall.title')} defaultOpen={defaultOpen}>
      <p>{t('firewall.body')}</p>
      {FIREWALL_COMMANDS.map((command) => (
        <CommandBlock key={command} code={command} wrap />
      ))}
    </Disclosure>
  )
}

// ref: d124450d63b3
