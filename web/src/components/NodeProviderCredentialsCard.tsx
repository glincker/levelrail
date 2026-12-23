import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useNodeProviders } from '../queries/nodeProvision'
import { useProviderCatalog } from '../queries/providerCatalog'
import { isProviderConnected } from '../lib/providerConnectionState'
import { ProviderCard } from './nodeProviders/ProviderCard'
import { ProviderEmptyState } from './nodeProviders/ProviderEmptyState'

const GRID = 'grid gap-3 @lg:grid-cols-2 @4xl:grid-cols-3'

// Instance-level cloud provider credentials for "nodes provision" and the
// Add node wizard: GET/POST /api/v1/node-providers. Cards first, then the
// empty invitation only when nothing is connected.
export function NodeProviderCredentialsCard({
  onConnect,
}: {
  onConnect?: (provider: string) => void
}) {
  const { t } = useTranslation('settings')
  const providers = useNodeProviders()
  const catalog = useProviderCatalog().data

  if (providers.isLoading) {
    return (
      <ul className={GRID} aria-hidden="true">
        {[0, 1, 2].map((i) => (
          <li key={i}>
            <Skeleton className="h-36 w-full rounded-(--glinr-radius-card)" />
          </li>
        ))}
      </ul>
    )
  }

  if (providers.isError) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
          <span>
            {t('nodeProviders.loadFailed')} {providers.error.message}
          </span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              void providers.refetch()
            }}
          >
            {t('nodeProviders.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  // Plugin providers are listed once, in their own section with the catalog trust badges.
  const data = (providers.data ?? []).filter(
    (p) =>
      !p.plugin &&
      !catalog?.some((e) => e.id === p.provider && e.source === 'plugin'),
  )
  if (data.length === 0) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-sm text-muted-foreground">
          {t('nodeProviders.empty')}
        </CardContent>
      </Card>
    )
  }

  const noneConnected = !data.some(isProviderConnected)
  return (
    <div className="@container flex flex-col gap-(--glinr-page-gap)">
      {noneConnected && onConnect ? (
        <ProviderEmptyState providers={data} onConnect={onConnect} />
      ) : null}
      <ul aria-label={t('nodeProviders.listLabel')} className={GRID}>
        {data.map((p) => (
          <ProviderCard key={p.provider} provider={p} />
        ))}
      </ul>
    </div>
  )
}
