import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Skeleton } from '@/components/ui/skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import {
  HUBS,
  hubStatusFromHealth,
  type HubDefinition,
  type HubStatus,
} from '@/lib/hubRegistry'
import { formatNumber } from '@/lib/formatDate'
import { findHub, useHubs, type HubHealth } from '@/queries/hubs'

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

function HubCard({
  hub,
  status,
  error,
  features,
}: {
  hub: HubDefinition
  status: HubStatus
  error?: string
  features?: number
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
            />
          ) : (
            <ProbedHubCard key={hub.id} hub={hub} />
          )
        })}
      </ul>
    </PageTemplate>
  )
}

// ref: 978c52cf9765
