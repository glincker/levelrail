import { useTranslation } from 'react-i18next'
import { Share2GlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { useAppDeclaredNetworks } from '../../queries/appDeclaredNetworks'
import type {
  DeclaredNetwork,
  DeclaredNetworkStatus,
} from '../../types/appNetworks'

const STATUS_VARIANT = {
  applied: 'success',
  pending: 'warning',
  blocked: 'destructive',
  unknown: 'outline',
} as const satisfies Record<DeclaredNetworkStatus, string>

function NetworkRow({ network }: Readonly<{ network: DeclaredNetwork }>) {
  const { t } = useTranslation('appContainers')
  const facts = [
    { label: t('declaredNetworks.subnet'), value: network.subnet },
    { label: t('declaredNetworks.gateway'), value: network.gateway },
    { label: t('declaredNetworks.address'), value: network.ipv4_address },
    {
      label: t('declaredNetworks.aliases'),
      value: network.aliases.join(', '),
    },
  ].filter((f) => f.value)

  return (
    <li className="space-y-2 border-t border-border pt-3 first:border-t-0 first:pt-0">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-sm font-medium">{network.name}</span>
        <Badge variant={STATUS_VARIANT[network.status]}>
          {t(`declaredNetworks.status.${network.status}`)}
        </Badge>
        <span className="break-all font-mono text-xs text-muted-foreground">
          {network.docker_name}
        </span>
      </div>
      {facts.length > 0 ? (
        <dl className="flex flex-wrap gap-x-8 gap-y-2">
          {facts.map((f) => (
            <div key={f.label}>
              <dt className="text-xs text-muted-foreground">{f.label}</dt>
              <dd className="font-mono text-sm">{f.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
      {network.attachments.length > 0 ? (
        <ul className="space-y-1 text-sm">
          {network.attachments.map((a) => (
            <li key={a.container} className="break-all font-mono">
              {a.container}:{' '}
              {a.detached ? t('declaredNetworks.detached') : a.ip}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

// Compose networks this service declares. Renders nothing when it declares none.
export function AppDeclaredNetworksCard({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('appContainers')
  const { data, error } = useAppDeclaredNetworks(appName)

  if (!data) return error ? <ApiErrorAlert error={error} /> : null
  if (data.networks.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Share2GlassIcon className="size-5" />
          {t('declaredNetworks.title')}
        </CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('declaredNetworks.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {data.blocked_reason ? (
          <p role="alert" className="text-sm text-destructive">
            {t('declaredNetworks.blocked', { reason: data.blocked_reason })}
          </p>
        ) : null}
        <ul className="space-y-3">
          {data.networks.map((n) => (
            <NetworkRow key={n.name} network={n} />
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: dca8d5c9b7ab
