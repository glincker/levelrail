import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useQueries } from '@tanstack/react-query'
import { Link, useLocation } from '@tanstack/react-router'
import {
  ClockGlassIcon,
  CloudGlassIcon,
  MapPinGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import { useCanvasHud } from '../../canvasShell/hudContext'
import { HudSlot } from '../../canvasShell/HudSlot'
import { providerDisplayName } from '../../../lib/nodeProviders/displayName'
import { nodeProviderBrand } from '../../../lib/providerBrands'
import {
  movePreviewQueryOptions,
  useMeshConnectivity,
  useRunningNodeMoves,
} from '../../../queries/nodeMoves'
import type { ProjectTopologyNode } from '../../../types/projectTopology'
import { MoveToast } from './MoveProgress'
import { MoveServerDialog } from './MoveServerDialog'
import { ServerCard, type DropVerdict, type ServerLink } from './ServerCard'
import { AreaWhatIfButton } from './AreaWhatIfButton'
import type { FailureArea } from './AreaWhatIfDialog'
import {
  hasMoveTarget,
  zoneRisks,
  type ZoneServer,
  type ZoneWorkload,
} from './zoneModel'
import { ZoneHeadline } from './ZoneHeadline'
import { useArrivingServer } from './useArrivingServer'
import { useZoneModel } from './useZoneModel'
import { ZoneStage } from './ZoneStage'

const MeshLines = lazy(() =>
  import('./MeshLines').then((m) => ({ default: m.MeshLines })),
)

const WhatIfDialog = lazy(() =>
  import('./WhatIfDialog').then((m) => ({ default: m.WhatIfDialog })),
)

const MoveManyDialog = lazy(() =>
  import('./MoveManyDialog').then((m) => ({ default: m.MoveManyDialog })),
)

const AreaWhatIfDialog = lazy(() => import('./AreaWhatIfDialog'))

const MoveHistory = lazy(() =>
  import('./MoveHistory').then((m) => ({ default: m.MoveHistory })),
)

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
  const {
    coverage,
    allocations,
    workloads,
    servers,
    zones,
    domainRisks,
    pending,
    loadError,
  } = useZoneModel(graphNodes)
  const mesh = useMeshConnectivity()
  const arrived = useArrivingServer(servers)
  const mapHref = useLocation({ select: (l) => l.href })
  const [moving, setMoving] = useState<{
    workload: ZoneWorkload
    targetId?: string
  } | null>(null)
  const [simulating, setSimulating] = useState<ZoneServer | null>(null)

  const [lostArea, setLostArea] = useState<FailureArea | null>(null)

  const [historyOpen, setHistoryOpen] = useState(false)

  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  // Stays mounted while hidden, so a running queue carries on.
  const [many, setMany] = useState<{
    items: ZoneWorkload[]
    open: boolean
  } | null>(null)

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

  if (pending) {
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

  const select = (key: string, on: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (on) next.add(key)
      else next.delete(key)
      return next
    })
  const picked = workloads.filter((w) => selected.has(`${w.kind}:${w.name}`))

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
    ...domainRisks,
  ]

  const summary = (
    <>
      <ZoneHeadline stats={stats} risks={risks} />
      <div className="flex flex-wrap gap-2 empty:hidden">
        {servers.length > 1 ? (
          <Button
            variant="outline"
            size="sm"
            className="pointer-events-auto"
            title={t('zones.addHint')}
            render={<Link to="/nodes" search={{ add: 1, return: mapHref }} />}
          >
            <PlusGlassIcon className="size-4" aria-hidden="true" />
            {t('zones.addServer')}
          </Button>
        ) : null}
        {canMove && servers.length > 1 ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="pointer-events-auto"
            onClick={() => setHistoryOpen(true)}
          >
            <ClockGlassIcon className="size-4" aria-hidden="true" />
            {t('zones.follow.history')}
          </Button>
        ) : null}
        {many && !many.open ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="pointer-events-auto"
            onClick={() => setMany({ ...many, open: true })}
          >
            {t('zones.many.view')}
          </Button>
        ) : null}
      </div>
      {!many && picked.length > 0 ? (
        <div
          role="group"
          aria-label={t('zones.many.title')}
          className="pointer-events-auto flex flex-wrap items-center gap-2"
        >
          <span role="status" className="text-sm font-medium">
            {t('zones.many.selected', { total: picked.length })}
          </span>
          <Button
            type="button"
            size="sm"
            onClick={() => setMany({ items: picked, open: true })}
          >
            {t('zones.many.move')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setSelected(new Set())}
          >
            {t('zones.many.clear')}
          </Button>
        </div>
      ) : null}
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

      <ZoneStage linked={Boolean(mesh.data?.pairs.length)}>
        {mesh.data?.pairs.length ? (
          <Suspense fallback={null}>
            <MeshLines mesh={mesh.data} />
          </Suspense>
        ) : null}
        {zones.map((zone) => {
          const brand = nodeProviderBrand(zone.provider)
          const label = zone.provider
            ? providerDisplayName({ provider: zone.provider })
            : t('zones.unlabeledCloud')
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
                <span>{label}</span>
                <span className="ml-auto text-sm font-normal whitespace-nowrap text-muted-foreground">
                  {t('zones.serverCount', { total: count })}
                </span>
                {zone.provider ? (
                  <AreaWhatIfButton
                    name={label}
                    onClick={() =>
                      setLostArea({
                        name: label,
                        servers: zone.regions.flatMap((r) => r.servers),
                      })
                    }
                  />
                ) : null}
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
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
                          <MapPinGlassIcon
                            className="size-4"
                            aria-hidden="true"
                          />
                          {region.region}
                        </h3>
                        <AreaWhatIfButton
                          name={region.region}
                          onClick={() =>
                            setLostArea({
                              name: region.region,
                              servers: region.servers,
                            })
                          }
                        />
                      </div>
                    ) : null}
                    <div className="flex flex-wrap items-stretch gap-3">
                      {region.servers.map((server) => (
                        <ServerCard
                          key={server.id}
                          server={server}
                          arrived={server.id === arrived}
                          allocation={allocations.data?.nodes.find(
                            (a) => a.node_id === server.id,
                          )}
                          links={linksFor(server.id)}
                          canMove={canMove && hasMoveTarget(servers, server.id)}
                          canDrop={canMove && servers.length > 1}
                          canManage={canMove}
                          rttMs={
                            mesh.data?.nodes.find((n) => n.id === server.id)
                              ?.control_rtt_ms
                          }
                          onMove={(workload, targetId) => {
                            setDragging(null)
                            setMoving({ workload, targetId })
                          }}
                          onWhatIf={setSimulating}
                          verdict={verdictFor(server.id)}
                          moves={moves}
                          onDrag={setDragging}
                          selected={selected}
                          onSelect={
                            canMove && servers.length > 1 ? select : undefined
                          }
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

        {servers.length < 2 ? (
          <div className="flex w-64 max-w-full flex-col items-center gap-2 self-start rounded-2xl border-2 border-dashed border-border bg-background/40 p-4 text-center max-sm:w-full">
            <Button
              render={<Link to="/nodes" search={{ add: 1, return: mapHref }} />}
            >
              <PlusGlassIcon className="size-4" aria-hidden="true" />
              {t('zones.addServer')}
            </Button>
            <p className="text-sm text-muted-foreground">
              {t('zones.singleServer')}
            </p>
          </div>
        ) : null}
      </ZoneStage>

      {Object.values(moves)
        .filter(Boolean)
        .map((id) => (
          <MoveToast key={id} moveId={id} />
        ))}
      {historyOpen ? (
        <Suspense fallback={null}>
          <MoveHistory
            servers={servers}
            onClose={() => setHistoryOpen(false)}
          />
        </Suspense>
      ) : null}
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
      {many ? (
        <Suspense fallback={null}>
          <MoveManyDialog
            open={many.open}
            items={many.items}
            servers={servers}
            onStarted={(key, id) => {
              setSelected(new Set())
              setStarted((prev) => ({ ...prev, [key]: id }))
            }}
            onClose={(running) =>
              setMany(running ? { ...many, open: false } : null)
            }
          />
        </Suspense>
      ) : null}
      {simulating ? (
        <Suspense fallback={null}>
          <WhatIfDialog
            server={simulating}
            onClose={() => setSimulating(null)}
          />
        </Suspense>
      ) : null}
      {lostArea ? (
        <Suspense fallback={null}>
          <AreaWhatIfDialog
            area={lostArea}
            servers={servers}
            onClose={() => setLostArea(null)}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: 55a3be53a4e6
