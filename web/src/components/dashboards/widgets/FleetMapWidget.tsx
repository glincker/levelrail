import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { TONE, type Tone } from '@/components/kit/tone'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError } from '@/lib/apiError'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { cn } from '@/lib/utils'
import { appKeys, fetchApps } from '@/queries/apps'
import { databaseKeys, fetchDatabases } from '@/queries/databases'
import { useFleetResourceUsage } from '@/queries/fleetResourceUsage'
import { useNodeListOptional } from '@/queries/nodes'
import {
  buildServers,
  groupByCloud,
  serverHealth,
  type ServerHealth,
} from '../../canvas/zones/zoneModel'
import { fleetEntries } from '../../fleetMap/fleetMapModel'
import { plainServers, serversOnline } from '../../fleetMap/leadershipModel'
import { Muted, WidgetSkeleton } from './parts'

const MAX_SERVERS = Number(import.meta.env.VITE_FLEET_MINI_MAX_SERVERS) || 40

const HEALTH_TONE: Record<ServerHealth, Tone> = {
  healthy: 'success',
  attention: 'warning',
  cordoned: 'warning',
  offline: 'danger',
  pending: 'neutral',
  unknown: 'neutral',
}

/** Every server by cloud and region, read only; the full map is one click away. */
export function FleetMapWidget() {
  const { t } = useTranslation('dashboards')
  const tc = useUntypedNamespaceT('canvas')
  // Unscoped on purpose: the header's environment filter must not hide placement.
  const apps = useQuery({
    queryKey: appKeys.list('', ''),
    queryFn: () => fetchApps('', ''),
  })
  const databases = useQuery({
    queryKey: databaseKeys.list('', ''),
    queryFn: () => fetchDatabases('', ''),
  })
  const nodes = useNodeListOptional()
  const usage = useFleetResourceUsage()

  if (apps.isPending || databases.isPending || nodes.isPending)
    return <WidgetSkeleton />
  if (nodes.error instanceof ApiError && nodes.error.status === 403)
    return <Muted>{t('fleet.map.noAccess')}</Muted>
  if (apps.error || databases.error || nodes.error)
    return (
      <LoadError
        title={t('fleet.loadFailed')}
        error={apps.error ?? databases.error ?? nodes.error}
        onRetry={() => {
          void apps.refetch()
          void databases.refetch()
          void nodes.refetch()
        }}
      />
    )

  const entries = fleetEntries(apps.data ?? [], databases.data ?? [])
  const built = buildServers(nodes.data ?? [], entries, usage.data?.nodes).map(
    (s, i) =>
      // Without the node list only an id is known, which names nothing.
      !s.node && !s.isLocal
        ? { ...s, name: t('fleet.map.server', { index: i + 1 }) }
        : { ...s, name: s.name || tc('zones.thisServer') },
  )
  // Leadership readers get no addresses.
  const servers = plainServers(built, (index) =>
    t('fleet.map.server', { index }),
  )
  if (servers.length === 0) return <Muted>{t('fleet.map.empty')}</Muted>
  // Unhealthy servers first, so the cap never hides a problem.
  const visible = new Set(
    [...servers]
      .sort(
        (a, b) =>
          Number(serverHealth(a) === 'healthy') -
          Number(serverHealth(b) === 'healthy'),
      )
      .slice(0, MAX_SERVERS),
  )

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
        <span className="tabular-nums">
          {t('fleet.map.online', {
            online: serversOnline(servers),
            total: servers.length,
          })}
        </span>
        <span className="tabular-nums text-muted-foreground">
          {t('fleet.map.workloads', { total: entries.length })}
        </span>
        <Link
          to="/map"
          className="ml-auto rounded-sm underline underline-offset-4 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
        >
          {t('fleet.map.open')}
        </Link>
      </div>
      <div className="flex flex-wrap items-stretch gap-3">
        {groupByCloud(servers).map((zone) => {
          const brand = nodeProviderBrand(zone.provider)
          const label = zone.provider || tc('zones.unlabeledCloud')
          return (
            <section
              key={zone.provider}
              aria-label={label}
              className="max-w-full space-y-2 rounded-lg border border-border p-3"
            >
              <h4 className="flex items-center gap-2 text-sm font-medium">
                {isBrandIconName(brand) ? (
                  <BrandIcon name={brand} className="size-5" aria-hidden />
                ) : (
                  <CloudGlassIcon className="size-5" aria-hidden="true" />
                )}
                <span className="capitalize">{label}</span>
              </h4>
              {zone.regions.map((region) => (
                <div key={region.region} className="space-y-1">
                  {region.region ? (
                    <p className="text-xs text-muted-foreground">
                      {region.region}
                    </p>
                  ) : null}
                  <ul className="flex flex-wrap gap-1.5">
                    {region.servers
                      .filter((s) => visible.has(s))
                      .map((s) => {
                        const health = serverHealth(s)
                        const tone = TONE[HEALTH_TONE[health]]
                        return (
                          <li
                            key={s.id}
                            className={cn(
                              'flex max-w-full items-center gap-1.5 rounded-md border px-2 py-1 text-xs',
                              tone.border,
                            )}
                          >
                            <span
                              aria-hidden="true"
                              className={cn(
                                'size-2 shrink-0 rounded-full',
                                tone.solid,
                              )}
                            />
                            <TruncatedText
                              as="span"
                              text={s.name}
                              className="max-w-40"
                            />
                            <span
                              className={
                                health === 'healthy' ? 'sr-only' : tone.text
                              }
                            >
                              {tc(`zones.health.${health}`)}
                            </span>
                          </li>
                        )
                      })}
                  </ul>
                </div>
              ))}
            </section>
          )
        })}
      </div>
      {servers.length > visible.size ? (
        <Muted>
          {t('fleet.map.more', { total: servers.length - visible.size })}
        </Muted>
      ) : null}
    </div>
  )
}

// ref: 870420fbbcfc
