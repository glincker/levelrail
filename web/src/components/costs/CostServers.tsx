import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BrandTile } from '@/components/BrandLogoBadge'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { cloudProviderFor } from '@/lib/cloudProviderBrand'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatMoney } from '../../lib/usageFormat'
import { useNodeListOptional } from '../../queries/nodes'
import type { CostExploration, CostServer } from '../../types/costExplorer'
import { SetServerPrices } from './SetServerPrices'

function ServerBlock({
  server,
  name,
  currency,
}: {
  server: CostServer
  name: string
  currency: string
}) {
  const { t } = useTranslation('costs')
  const price = server.monthly_price
  const apps = server.apps ?? []
  const hasSaving = apps.some((a) => a.monthly_saving !== null)
  return (
    <section aria-label={name} className="space-y-1">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h5 className="text-sm font-medium wrap-anywhere">{name}</h5>
        <span className="text-sm text-muted-foreground tabular-nums">
          {formatMoney(price ?? 0, currency)}
        </span>
      </div>
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">
            {t('servers.caption', { name })}
          </caption>
          <thead className="sr-only">
            <tr>
              <th scope="col">{t('servers.app')}</th>
              <th scope="col">{t('servers.share')}</th>
              {hasSaving ? <th scope="col">{t('servers.saving')}</th> : null}
            </tr>
          </thead>
          <tbody className="divide-y">
            {apps.map((a) => (
              <tr key={`${a.kind}-${a.name}`}>
                <td className="py-1.5 pr-3 wrap-anywhere">
                  {a.kind === 'app' ? (
                    <Link
                      to="/apps/$name"
                      params={{ name: a.name }}
                      className="rounded-sm underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                    >
                      {a.name}
                    </Link>
                  ) : (
                    a.name
                  )}
                </td>
                <td className="py-1.5 text-right whitespace-nowrap tabular-nums">
                  {a.share === null
                    ? null
                    : `${formatMoney(a.share, currency)}${
                        a.share_pct === null
                          ? ''
                          : ` (${a.share_pct.toFixed(0)}%)`
                      }`}
                </td>
                {hasSaving ? (
                  <td className="py-1.5 pl-4 text-right text-muted-foreground tabular-nums">
                    {a.monthly_saving === null
                      ? null
                      : t('servers.savingValue', {
                          amount: formatMoney(a.monthly_saving, currency),
                        })}
                  </td>
                ) : null}
              </tr>
            ))}
            {server.idle_share !== null ? (
              <tr data-testid="server-idle-row">
                <td className="py-1.5 italic text-muted-foreground">
                  {t('servers.idle')}
                </td>
                <td className="py-1.5 text-right whitespace-nowrap tabular-nums">
                  {formatMoney(server.idle_share, currency)}
                </td>
                {hasSaving ? <td /> : null}
              </tr>
            ) : null}
          </tbody>
        </table>
      </div>
    </section>
  )
}

function useCloudName() {
  const { t } = useTranslation(['costs', 'cloudProvider'])
  return (provider: string) => {
    if (!provider) return t('costs:servers.noCloud')
    const known = cloudProviderFor(provider)
    return known
      ? t(`cloudProvider:providers.${known.id}.name`, {
          defaultValue: provider,
        })
      : provider
  }
}

function CloudMark({ provider }: { provider?: string }) {
  const nameOfCloud = useCloudName()
  if (!provider) return null
  const label = nameOfCloud(provider)
  return (
    <BrandTile
      name={nodeProviderBrand(provider)}
      label={label}
      size="xs"
      labelled
    />
  )
}

interface PriceGroup {
  key: string
  total: number
  servers: CostServer[]
}

// Largest first; servers without the key (no cloud, no region) go last.
function groupByPrice(
  servers: CostServer[],
  keyOf: (s: CostServer) => string,
): PriceGroup[] {
  const groups = new Map<string, PriceGroup>()
  for (const s of servers) {
    const key = keyOf(s)
    const group = groups.get(key) ?? { key, total: 0, servers: [] }
    group.total += s.monthly_price ?? 0
    group.servers.push(s)
    groups.set(key, group)
  }
  return [...groups.values()].sort(
    (a, b) =>
      Number(!a.key) - Number(!b.key) ||
      b.total - a.total ||
      a.key.localeCompare(b.key),
  )
}

function CloudSection({
  group,
  nameOf,
  currency,
}: {
  group: PriceGroup
  nameOf: (id: string) => string
  currency: string
}) {
  const { t } = useTranslation('costs')
  const nameOfCloud = useCloudName()
  const name = nameOfCloud(group.key)
  const regions = groupByPrice(group.servers, (s) => s.region ?? '')
  return (
    <section aria-label={name} className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 border-b pb-1">
        <CloudMark provider={group.key} />
        <h3 className="text-sm font-semibold">{name}</h3>
        <span
          data-testid="cloud-total"
          className="ms-auto text-sm font-semibold tabular-nums"
        >
          {formatMoney(group.total, currency)}
        </span>
      </div>
      {regions.map((r) => {
        const region = r.key || t('servers.noRegion')
        return (
          <section key={r.key} aria-label={`${name}, ${region}`}>
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <h4 className="text-sm text-muted-foreground">{region}</h4>
              <span
                data-testid="region-total"
                className="text-sm text-muted-foreground tabular-nums"
              >
                {formatMoney(r.total, currency)}
              </span>
            </div>
            <div className="mt-2 grid gap-4 lg:grid-cols-2">
              {r.servers.map((s) => (
                <ServerBlock
                  key={s.node_id}
                  server={s}
                  name={nameOf(s.node_id)}
                  currency={currency}
                />
              ))}
            </div>
          </section>
        )
      })}
    </section>
  )
}

/** Server bills by cloud and region; unknown prices are listed apart and not counted. */
export function CostServers({ data }: { data: CostExploration }) {
  const { t } = useTranslation('costs')
  const { data: nodes } = useNodeListOptional()
  const priced = (data.servers ?? []).filter((s) => s.monthly_price !== null)
  const unpriced = (data.servers ?? []).filter((s) => s.monthly_price === null)
  if (priced.length === 0 && unpriced.length === 0) return null
  const total = priced.reduce((sum, s) => sum + (s.monthly_price ?? 0), 0)
  const nameOf = (id: string) => nodes?.find((n) => n.id === id)?.name ?? id
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('servers.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('servers.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-6">
        {priced.length > 0 ? (
          <p className="flex flex-wrap items-baseline justify-between gap-2 text-sm font-medium">
            {t('servers.total')}
            <span data-testid="servers-total" className="tabular-nums">
              {formatMoney(total, data.currency)}
            </span>
          </p>
        ) : null}
        {groupByPrice(priced, (s) => s.provider ?? '').map((g) => (
          <CloudSection
            key={g.key}
            group={g}
            nameOf={nameOf}
            currency={data.currency}
          />
        ))}
        {unpriced.length > 0 ? (
          <section aria-label={t('servers.unknownTitle')} className="space-y-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-medium">
                {t('servers.unknownTitle')}
              </h3>
              <SetServerPrices />
            </div>
            <ul className="divide-y text-sm">
              {unpriced.map((s) => (
                <li
                  key={s.node_id}
                  className="flex flex-wrap items-center gap-2 py-1.5"
                >
                  <CloudMark provider={s.provider} />
                  {nameOf(s.node_id)}
                  <span className="ms-auto text-muted-foreground tabular-nums">
                    {s.list_price === undefined || !s.list_currency
                      ? t('servers.unknownPrice')
                      : t('servers.otherCurrency', {
                          amount: formatMoney(s.list_price, s.list_currency),
                        })}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        ) : null}
      </CardContent>
    </Card>
  )
}
