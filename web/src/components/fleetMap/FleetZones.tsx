import { lazy, Suspense } from 'react'
import { CloudGlassIcon, MapPinGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import { providerDisplayName } from '../../lib/nodeProviders/displayName'
import { nodeProviderBrand } from '../../lib/providerBrands'
import type { MeshConnectivity } from '../../types/nodeMoves'
import type { NodeAllocation } from '../../types/placementDecision'
import { ServerCard, type ServerLink } from '../canvas/zones/ServerCard'
import type { ProviderZone, ZoneServer } from '../canvas/zones/zoneModel'

const InfraCanvasIncident = lazy(
  () => import('../topology/InfraCanvasIncident'),
)

function linksFor(
  mesh: MeshConnectivity | undefined,
  id: string,
): ServerLink[] {
  return (mesh?.pairs ?? []).flatMap((p) => {
    const other = p.a === id ? p.b : p.b === id ? p.a : null
    if (other === null) return []
    const name = mesh?.nodes.find((n) => n.id === other)?.name ?? other
    return [{ id: other, name, status: p.status }]
  })
}

const ignore = () => undefined

// Read only: moving a workload stays on the project's own servers view.
export function FleetZones({
  zones,
  allocations,
  mesh,
  onWhatIf,
}: {
  zones: ProviderZone[]
  allocations: NodeAllocation[]
  mesh?: MeshConnectivity
  onWhatIf: (server: ZoneServer) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  return zones.map((zone) => {
    const brand = nodeProviderBrand(zone.provider)
    const label = zone.provider
      ? providerDisplayName({ provider: zone.provider })
      : t('zones.unlabeledCloud')
    const count = zone.regions.reduce((n, r) => n + r.servers.length, 0)
    return (
      <section
        key={zone.provider}
        aria-label={label}
        className="max-w-full rounded-3xl border border-border bg-background/70 p-4 shadow-xl max-sm:w-full max-sm:p-2"
      >
        <h2 className="mb-3 flex items-center gap-3 text-lg font-semibold">
          <span className="flex size-11 items-center justify-center rounded-xl border border-border bg-card shadow-sm">
            {isBrandIconName(brand) ? (
              <BrandIcon name={brand} className="size-7" aria-hidden />
            ) : (
              <CloudGlassIcon className="size-7" aria-hidden="true" />
            )}
          </span>
          <span>{label}</span>
          <span className="ml-auto text-sm font-normal whitespace-nowrap text-muted-foreground">
            {t('zones.serverCount', { total: count })}
          </span>
        </h2>
        <div className="flex flex-wrap items-stretch justify-center gap-3">
          {zone.regions.map((region) => (
            <div
              key={region.region}
              className={cn(
                'max-w-full space-y-2 max-sm:w-full',
                region.region &&
                  'rounded-2xl border border-dashed border-border bg-muted/40 p-3 max-sm:p-2',
              )}
            >
              {region.region ? (
                <h3 className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
                  <MapPinGlassIcon className="size-4" aria-hidden="true" />
                  {region.region}
                </h3>
              ) : null}
              <div className="flex flex-wrap items-stretch gap-3">
                {region.servers.map((server) => (
                  <div
                    key={server.id}
                    className="flex max-w-full flex-col gap-1 max-sm:w-full [&>:first-child]:flex-1"
                  >
                    <ServerCard
                      server={server}
                      allocation={allocations.find(
                        (a) => a.node_id === server.id,
                      )}
                      links={linksFor(mesh, server.id)}
                      canMove={false}
                      canDrop={false}
                      onMove={ignore}
                      onWhatIf={onWhatIf}
                      moves={{}}
                      onDrag={ignore}
                      onDismissMove={ignore}
                    />
                    <div className="flex flex-wrap gap-1 empty:hidden">
                      <Suspense fallback={null}>
                        {server.workloads.map((w) => (
                          <InfraCanvasIncident
                            key={`${w.kind}:${w.name}`}
                            kind={w.kind}
                            name={w.name}
                            variant="chip"
                          />
                        ))}
                      </Suspense>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </section>
    )
  })
}

// ref: a124f64a8fc9
