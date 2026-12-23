import { useTranslation } from 'react-i18next'
import { StepList } from '@/components/cloudflareTunnel/StepList'
import { Button } from '@/components/ui/button'
import type { TunnelHostname } from '../../../queries/cloudflareTunnels'

/** Where this tunnel stands, hidden once every step is done. */
export function TunnelSteps({
  connected,
  hostnames,
  onRun,
  onHostnames,
}: Readonly<{
  connected: boolean
  hostnames: TunnelHostname[]
  onRun: () => void
  onHostnames: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const routed = hostnames.length > 0
  const dnsOk = routed && hostnames.every((h) => h.cname_ok !== false)
  if (connected && dnsOk) return null
  const action = (label: string, onClick: () => void) => (
    <Button type="button" size="sm" variant="outline" onClick={onClick}>
      {label}
    </Button>
  )
  return (
    <StepList
      label={t('tunnels.steps.label')}
      steps={[
        { key: 'created', label: t('tunnels.steps.created'), done: true },
        {
          key: 'connector',
          label: t('tunnels.steps.connector'),
          done: connected,
          next: action(t('tunnels.steps.connectorNext'), onRun),
        },
        {
          key: 'hostname',
          label: t('tunnels.steps.hostname'),
          done: routed,
          next: action(t('tunnels.steps.hostnameNext'), onHostnames),
        },
        {
          key: 'dns',
          label: t('tunnels.steps.dns'),
          done: dnsOk,
          next: action(t('tunnels.steps.dnsNext'), onHostnames),
        },
      ]}
    />
  )
}
