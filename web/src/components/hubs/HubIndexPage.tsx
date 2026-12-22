import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Skeleton } from '@/components/ui/skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { ProviderHubCards } from '@/components/providerHub/ProviderHubCards'
import {
  HUBS,
  hubStatusFromHealth,
  type HubDefinition,
  type HubStatus,
} from '@/lib/hubRegistry'
import { formatNumber } from '@/lib/formatDate'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  findHub,
  useHubs,
  type HubHealth,
  type HubSummary,
} from '@/queries/hubs'

const CARD =
  'flex items-center gap-3 rounded-lg border border-border bg-card p-3 text-left'
const CARD_LINK = `${CARD} transition-colors hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none`

function StatusLabel({
  status,
  comingSoon,
}: {
  status: HubStatus
  comingSoon: boolean
}) {
  const { t } = useTranslation()
  if (comingSoon) return <Badge variant="muted">{t('hubs.comingSoon')}</Badge>
  if (status === 'connected')
    return <Badge variant="success">{t('hubs.connected')}</Badge>
  if (status === 'loading') return <Skeleton decorative className="h-5 w-20" />
  if (status === 'degraded')
    return <Badge variant="warning">{t('hubs.degraded')}</Badge>
  if (status === 'error')
    return <Badge variant="destructive">{t('hubs.error')}</Badge>
  return <Badge variant="muted">{t('hubs.notConnected')}</Badge>
}

// Only mounted when the hubs endpoint gave no row, so the probe never runs alongside it.
function ProbedHubCard({ hub }: { hub: HubDefinition }) {
  return <HubCard hub={hub} status={hub.useStatus()} />
}

function Counters({ summary }: { summary: HubSummary }) {
  const { t } = useTranslation()
  const items: string[] = []
  const n = (v: number | undefined) =>
    typeof v === 'number' ? formatNumber(v) : null
  const zones = n(summary.zones)
  if (zones) items.push(t('hubs.counters.zones', { count: zones }))
  const dns = n(summary.dns_records)
  if (dns) items.push(t('hubs.counters.dnsRecords', { count: dns }))
  const tunnels = n(summary.tunnels)
  const healthy = n(summary.tunnels_healthy)
  if (tunnels && healthy)
    items.push(t('hubs.counters.tunnelsHealthy', { count: tunnels, healthy }))
  else if (tunnels) items.push(t('hubs.counters.tunnels', { count: tunnels }))
  const instances = n(summary.instances)
  if (instances) items.push(t('hubs.counters.instances', { count: instances }))
  const groups = n(summary.security_groups)
  if (groups) items.push(t('hubs.counters.securityGroups', { count: groups }))
  const vpcs = n(summary.vpcs)
  if (vpcs) items.push(t('hubs.counters.vpcs', { count: vpcs }))
  const hostedZones = n(summary.hosted_zones)
  if (hostedZones)
    items.push(t('hubs.counters.hostedZones', { count: hostedZones }))
  const drift = n(summary.drift_open)
  if (drift) items.push(t('hubs.counters.drift', { count: drift }))
  if (items.length === 0) return null
  return (
    <ul className="mt-1 flex flex-wrap gap-x-3 text-xs text-muted-foreground">
      {items.map((text) => (
        <li key={text}>{text}</li>
      ))}
    </ul>
  )
}

function HubCard({
  hub,
  status,
  error,
  features,
  summary,
  checkedAt,
}: {
  hub: HubDefinition
  status: HubStatus
  error?: string
  features?: number
  summary?: HubSummary
  checkedAt?: string | null
}) {
  const { t } = useTranslation()
  const body = (
    <>
      <BrandTile name={hub.brand} label={hub.name} size="md" />
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium">{hub.name}</span>
        <span className="block text-xs text-muted-foreground">
          {t(hub.summaryKey)}
        </span>
        {status === 'degraded' && error ? (
          <span className="block text-xs text-tone-warning">{error}</span>
        ) : null}
        {summary ? <Counters summary={summary} /> : null}
        {checkedAt && formatRelativeTime(checkedAt) ? (
          <span className="block text-xs text-muted-foreground">
            {t('hubs.checked', { when: formatRelativeTime(checkedAt) })}
          </span>
        ) : null}
        {status === 'connected' && features ? (
          <span className="block text-xs text-muted-foreground">
            {t('hubs.features', { count: formatNumber(features) })}
          </span>
        ) : null}
      </span>
      {status === 'not-connected' && !hub.comingSoon ? (
        <span className="text-xs font-medium text-primary">
          {t('hubs.connect')}
        </span>
      ) : null}
      <StatusLabel status={status} comingSoon={Boolean(hub.comingSoon)} />
    </>
  )
  if (hub.comingSoon) return <li className={CARD}>{body}</li>
  return (
    <li>
      <Link to={hub.to} className={CARD_LINK}>
        {body}
      </Link>
    </li>
  )
}

export function HubIndexPage() {
  const { t } = useTranslation()
  const hubs = useHubs()
  return (
    <PageTemplate
      title={t('hubs.title')}
      description={t('hubs.description')}
      width="wide"
      actions={
        <Link
          to="/hubs/inventory"
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('hubs.inventoryLink')}
        </Link>
      }
    >
      {hubs.isError ? (
        <p role="status" className="mb-3 text-xs text-muted-foreground">
          {t('hubs.loadError')}
        </p>
      ) : null}
      <ul
        aria-label={t('hubs.listLabel')}
        className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3"
      >
        {HUBS.map((hub) => {
          if (hubs.isPending && !hub.comingSoon)
            return <HubCard key={hub.id} hub={hub} status="loading" />
          const row: HubHealth | undefined = findHub(hubs.data, hub.id)
          return row ? (
            <HubCard
              key={hub.id}
              hub={hub}
              status={hubStatusFromHealth(row)}
              error={row.error}
              features={row.features?.length}
              summary={row.summary}
              checkedAt={row.checked_at}
            />
          ) : (
            <ProbedHubCard key={hub.id} hub={hub} />
          )
        })}
      </ul>
      <ProviderHubCards />
    </PageTemplate>
  )
}

// ref: 978c52cf9765
