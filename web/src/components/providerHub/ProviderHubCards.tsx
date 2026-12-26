import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BrandTile } from '@/components/BrandLogoBadge'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '@/lib/apiError'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { HUBS } from '@/lib/hubRegistry'
import { formatMicros } from '@/lib/providerHub'
import { nodeProviderBrand } from '@/lib/providerBrands'
import type { ProviderCatalogEntry } from '@/lib/nodeProviders/catalog'
import { useProviderCatalog } from '@/queries/providerCatalog'
import { useProviderHubSummary } from '@/queries/providerHub'
import { ConnectionChip } from './ProviderHubPage'

const CARD_LINK =
  'flex min-w-0 items-center gap-3 rounded-lg border border-border bg-card p-3 text-left transition-colors hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none'

function ProviderHubCard({ entry }: { entry: ProviderCatalogEntry }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const q = useProviderHubSummary(entry.id)
  const hub = q.data
  return (
    <li>
      <Link
        to="/hubs/provider/$providerId"
        params={{ providerId: entry.id }}
        className={CARD_LINK}
      >
        <BrandTile
          name={nodeProviderBrand(entry.id) || entry.logo}
          label={entry.name}
          size="md"
        />
        <span className="min-w-0 flex-1">
          <span className="block text-sm font-medium">
            <TruncatedText text={entry.name} />
          </span>
          {entry.summary ? (
            <span className="block text-xs text-muted-foreground">
              <TruncatedText text={entry.summary} />
            </span>
          ) : null}
        </span>
        {q.isPending ? (
          <Skeleton decorative className="h-5 w-20" />
        ) : hub ? (
          <span className="flex shrink-0 flex-col items-end gap-1">
            <ConnectionChip hub={hub} />
            <Badge variant="muted">
              {hub.spend.hourlyBurnMicros > 0
                ? t('index.spend', {
                    price: formatMicros(
                      hub.spend.hourlyBurnMicros,
                      hub.spend.currency,
                      { precise: true },
                    ),
                  })
                : t('index.noSpend')}
            </Badge>
          </span>
        ) : (
          <Badge variant="muted">{t('conn.notConnected')}</Badge>
        )}
      </Link>
    </li>
  )
}

const CUSTOM = new Set(HUBS.map((h) => h.id))

/** Installed providers without a hand built hub open the generic hub. */
export function ProviderHubCards() {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const query = useProviderCatalog()
  const catalog = query.data ?? []
  const entries = catalog.filter((e) => e.installed && !CUSTOM.has(e.id))
  // A failed catalog is not "nothing installed". 403 and 501 stay hidden.
  if (query.isError && !query.data) {
    const { error } = query
    const status = error instanceof ApiError ? error.status : 0
    return status === 403 || status === 501 ? null : (
      <div className="mt-6">
        <LoadError
          title={t('index.title')}
          error={error}
          onRetry={() => void query.refetch()}
        />
      </div>
    )
  }
  if (entries.length === 0) return null
  return (
    <section aria-labelledby="provider-hubs" className="mt-6 space-y-2">
      <h2 id="provider-hubs" className="text-sm font-medium">
        {t('index.title')}
      </h2>
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {entries.map((e) => (
          <ProviderHubCard key={e.id} entry={e} />
        ))}
      </ul>
    </section>
  )
}

// ref: f9cb122f83fc
