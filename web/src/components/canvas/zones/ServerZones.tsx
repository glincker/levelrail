import { useMemo, useState, type ReactNode } from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  CloudGlassIcon,
  MapPinGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { brandOfNode } from '@/lib/infraCanvasLayout'
import { cn } from '@/lib/utils'
import { useCanvasHud } from '../../canvasShell/hudContext'
import { HudSlot } from '../../canvasShell/HudSlot'
import { nodeProviderBrand } from '../../../lib/providerBrands'
import { useBackupCoverage } from '../../../queries/backupCoverage'
import { useFleetResourceUsage } from '../../../queries/fleetResourceUsage'
import { appKeys, fetchApps } from '../../../queries/apps'
import { databaseKeys, fetchDatabases } from '../../../queries/databases'
import {
  movePreviewQueryOptions,
  useMeshConnectivity,
  useRunningNodeMoves,
} from '../../../queries/nodeMoves'
import { useNodeDomains } from '../../../queries/nodeOnboarding'
import { useNodeListOptional } from '../../../queries/nodes'
import { useNodeAllocations } from '../../../queries/placementDecision'
import type { ProjectTopologyNode } from '../../../types/projectTopology'
import { MoveServerDialog } from './MoveServerDialog'
import { ServerCard, type DropVerdict, type ServerLink } from './ServerCard'
import { WhatIfDialog } from './WhatIfDialog'
import {
  buildServers,
  groupByCloud,
  hasMoveTarget,
  zoneRisks,
  type ZoneServer,
  type ZoneWorkload,
} from './zoneModel'
import { ZoneHeadline } from './ZoneHeadline'
import { ZoneStage } from './ZoneStage'

// The project's apps and databases on the servers and clouds that run them.
export function ServerZones({
  nodes: graphNodes,
  canMove,
  toolbar,
}: {
  nodes: ProjectTopologyNode[]
  canMove: boolean
  toolbar?: ReactNode
}) {
  const t = useUntypedNamespaceT('canvas')
  const hud = useCanvasHud()
  const nodeList = useNodeListOptional()
  // Unscoped on purpose: the header's environment filter must not hide placement.
  const apps = useQuery({
    queryKey: appKeys.list('', ''),
    queryFn: () => fetchApps('', ''),
  })
  const databases = useQuery({
    queryKey: databaseKeys.list('', ''),
    queryFn: () => fetchDatabases('', ''),
  })
  const allocations = useNodeAllocations()
  const mesh = useMeshConnectivity()
  const domains = useNodeDomains()
  const usage = useFleetResourceUsage()
  const coverage = useBackupCoverage()
  const [moving, setMoving] = useState<{
    workload: ZoneWorkload
    targetId?: string
  } | null>(null)
  const [simulating, setSimulating] = useState<ZoneServer | null>(null)

  const workloads = useMemo(() => {
    const out: ZoneWorkload[] = []
    for (const n of graphNodes) {
      if (n.draft || n.ghost) continue
      if (n.kind !== 'app' && n.kind !== 'database') continue
      const row =
        n.kind === 'app'
          ? apps.data?.find((a) => a.name === n.label)
          : databases.data?.find((d) => d.name === n.label)
      // An app on a Kubernetes cluster runs on none of these servers.
      if (row && 'target' in row && row.target) continue
      const chosen = row && 'icon' in row ? row.icon : undefined
      const engines = new Map(
        (databases.data ?? []).map((d) => [d.name, d.engine]),
      )
      out.push({
        brand:
          chosen && isBrandIconName(chosen) ? chosen : brandOfNode(n, engines),
        kind: n.kind,
        name: n.label,
        status: row?.status ?? n.status,
        nodeId: row?.node_id ?? '',
      })
    }
    return out
  }, [graphNodes, apps.data, databases.data])

  const localTotal = [
    ...(apps.data ?? []).filter((a) => !a.target),
    ...(databases.data ?? []),
  ].filter((r) => r.node_is_local || !r.node_id).length
  const servers = useMemo(
    () =>
      buildServers(
        nodeList.data ?? [],
        workloads,
        usage.data?.nodes,
        localTotal,
      ),
    [nodeList.data, workloads, usage.data, localTotal],
  )
  const zones = useMemo(() => groupByCloud(servers), [servers])

  const [dragging, setDragging] = useState<ZoneWorkload | null>(null)
  const dropTargets = dragging
    ? servers.filter(
        (s) =>
          s.node &&
          !s.workloads.some(
            (w) => w.kind === dragging.kind && w.name === dragging.name,
          ),
      )
    : []
  const checks = useQueries({
    queries: dropTargets.map((s) =>
      movePreviewQueryOptions(
        dragging?.kind ?? 'app',
        dragging?.name ?? '',
        s.id,
      ),
    ),
  })
  const verdictFor = (id: string): DropVerdict | undefined => {
    const check = checks[dropTargets.findIndex((s) => s.id === id)]
    if (!check) return undefined
    if (check.data) return check.data.allowed ? 'accepts' : 'refuses'
    return check.isError ? 'unknown' : 'checking'
  }

  // An empty id marks a finished move the user dismissed.
  const [started, setStarted] = useState<Record<string, string>>({})
  const running = useRunningNodeMoves(canMove && servers.length > 1)
  const moves: Record<string, string> = {
    ...Object.fromEntries(
      (running.data ?? []).map((m) => [`${m.kind}:${m.resource}`, m.id]),
    ),
    ...started,
  }

  if (
    nodeList.isPending ||
    apps.isPending ||
    databases.isPending ||
    usage.isPending
  ) {
    return (
      <div className="flex h-full flex-col gap-3 p-3">
        {toolbar}
        <p role="status" className="text-sm text-muted-foreground">
          {t('zones.loading')}
        </p>
      </div>
    )
  }

  const linksFor = (id: string): ServerLink[] =>
    (mesh.data?.pairs ?? []).flatMap((p) => {
      const other = p.a === id ? p.b : p.b === id ? p.a : null
      if (other === null) return []
      const name = mesh.data?.nodes.find((n) => n.id === other)?.name ?? other
      return [{ id: other, name, status: p.status }]
    })

  const stats = [
    { id: 'servers', value: servers.length },
    { id: 'clouds', value: zones.filter((z) => z.provider).length },
    {
      id: 'regions',
      value: zones.flatMap((z) => z.regions.filter((r) => r.region)).length,
    },
    { id: 'workloads', value: workloads.length },
  ]
  const risks = [
    ...zoneRisks(servers, coverage.data?.resources ?? []),
    ...(domains.data?.risks ?? [])
      .filter((r) => workloads.some((w) => w.name === r.name))
      .map((r) => ({
        key: `${r.kind}:${r.name}`,
        id: r.kind,
        name: r.name,
        replicas: r.replicas,
      })),
  ]
  const loadError =
    nodeList.error?.message ?? apps.error?.message ?? databases.error?.message

  const summary = (
    <>
      <ZoneHeadline stats={stats} risks={risks} />
      {loadError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('zones.loadError', { reason: loadError })}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  )

  return (
    <div className="flex h-full flex-col bg-muted/20">
      {hud ? (
        <>
          <HudSlot name="top-center">{toolbar}</HudSlot>
          <HudSlot name="notice">{summary}</HudSlot>
        </>
      ) : (
        <div className="space-y-2 p-3 pb-0">
          {toolbar ? <div className="flex">{toolbar}</div> : null}
          {summary}
        </div>
      )}

      <ZoneStage>
        {zones.map((zone) => {
          const brand = nodeProviderBrand(zone.provider)
          const label = zone.provider || t('zones.unlabeledCloud')
          const count = zone.regions.reduce((n, r) => n + r.servers.length, 0)
          return (
            <section
              key={zone.provider}
              aria-label={label}
              className="max-w-full rounded-3xl border border-border bg-background/70 p-4 shadow-xl max-sm:w-full max-sm:p-3"
            >
              <h2 className="mb-3 flex items-center gap-3 text-lg font-semibold">
                <span className="flex size-11 items-center justify-center rounded-xl border border-border bg-card shadow-sm">
                  {isBrandIconName(brand) ? (
                    <BrandIcon name={brand} className="size-7" aria-hidden />
                  ) : (
                    <CloudGlassIcon className="size-7" aria-hidden="true" />
                  )}
                </span>
                <span className="capitalize">{label}</span>
                <span className="ml-auto text-sm font-normal text-muted-foreground">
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
                        <MapPinGlassIcon
                          className="size-4"
                          aria-hidden="true"
                        />
                        {region.region}
                      </h3>
                    ) : null}
                    <div className="flex flex-wrap items-stretch gap-3">
                      {region.servers.map((server) => (
                        <ServerCard
                          key={server.id}
                          server={server}
                          allocation={allocations.data?.nodes.find(
                            (a) => a.node_id === server.id,
                          )}
                          links={linksFor(server.id)}
                          canMove={canMove && hasMoveTarget(servers, server.id)}
                          canDrop={canMove && servers.length > 1}
                          onMove={(workload, targetId) => {
                            setDragging(null)
                            setMoving({ workload, targetId })
                          }}
                          onWhatIf={setSimulating}
                          verdict={verdictFor(server.id)}
                          moves={moves}
                          onDrag={setDragging}
                          onDismissMove={(key) =>
                            setStarted((prev) => ({ ...prev, [key]: '' }))
                          }
                        />
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </section>
          )
        })}

        <div className="flex w-64 max-w-full flex-col items-center gap-2 self-start rounded-2xl border-2 border-dashed border-border bg-background/40 p-4 text-center max-sm:w-full">
          <Button render={<Link to="/nodes" search={{ add: 1 }} />}>
            <PlusGlassIcon className="size-4" aria-hidden="true" />
            {t('zones.addServer')}
          </Button>
          <p className="text-sm text-muted-foreground">
            {t(servers.length < 2 ? 'zones.singleServer' : 'zones.addHint')}
          </p>
        </div>
      </ZoneStage>

      {moving ? (
        <MoveServerDialog
          workload={moving.workload}
          targetId={moving.targetId}
          servers={servers}
          onStarted={(id) =>
            setStarted((prev) => ({
              ...prev,
              [`${moving.workload.kind}:${moving.workload.name}`]: id,
            }))
          }
          onClose={() => setMoving(null)}
        />
      ) : null}
      {simulating ? (
        <WhatIfDialog server={simulating} onClose={() => setSimulating(null)} />
      ) : null}
    </div>
  )
}

// ref: 55a3be53a4e6
