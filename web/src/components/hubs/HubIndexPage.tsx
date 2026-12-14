import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { HUBS, type HubDefinition, type HubStatus } from '@/lib/hubRegistry'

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
  if (status === 'loading') return null
  if (status === 'error')
    return <Badge variant="destructive">{t('hubs.error')}</Badge>
  return <Badge variant="muted">{t('hubs.notConnected')}</Badge>
}

function HubCard({ hub }: { hub: HubDefinition }) {
  const { t } = useTranslation()
  const status = hub.useStatus()
  const body = (
    <>
      <BrandTile name={hub.brand} label={hub.name} size="md" />
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium">{hub.name}</span>
        <span className="block text-xs text-muted-foreground">
          {t(hub.summaryKey)}
        </span>
      </span>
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
  return (
    <PageTemplate
      title={t('hubs.title')}
      description={t('hubs.description')}
      width="wide"
    >
      <ul
        aria-label={t('hubs.listLabel')}
        className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3"
      >
        {HUBS.map((hub) => (
          <HubCard key={hub.id} hub={hub} />
        ))}
      </ul>
    </PageTemplate>
  )
}

// ref: 978c52cf9765
