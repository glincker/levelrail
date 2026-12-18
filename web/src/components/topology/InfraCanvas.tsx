import {
  Fragment,
  lazy,
  Suspense,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import type { PointerEvent, ReactNode } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  MinimizeGlassIcon,
  RotateCcwGlassIcon,
  ServerGlassIcon,
  MinusGlassIcon,
  PlusGlassIcon,
  MapGlassIcon,
  Maximize2GlassIcon,
  Minimize2GlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { useDatabases } from '@/queries/databases'
import { useProjectGroups } from '@/queries/projectGroups'
import { useInfraCanvas } from '../../hooks/useInfraCanvas'
import { useCanvasPinch } from '../../hooks/useCanvasPinch'
import { useCanvasDeployState } from '../../hooks/useCanvasDeployState'
import { failingPath } from '../../lib/canvasFlows'
import { InfraCanvasDeployStrip } from './InfraCanvasDeployStrip'
import { useCanvasNodeFacts } from '../../hooks/useCanvasNodeFacts'
import { usePrefersReducedMotion } from '../../hooks/usePrefersReducedMotion'
import { useScreenWakeLock, type MapMode } from '../../hooks/useMapMode'
import {
  bandLayout,
  brandOfNode,
  buildCanvasView,
  canvasHeightClass,
  collapseEdges,
  groupDefs,
  groupFrames,
  groupNodeId,
  healthOf,
  lodOf,
  nodeIntersects,
  orderForGroups,
  visibleWorldRect,
  NODE_HEIGHT,
  NODE_WIDTH,
  type CanvasPositions,
  type Insets,
  type Point,
  type Viewport,
} from '../../lib/infraCanvasLayout'
import { InfraCanvasBands } from './InfraCanvasBands'
import { InfraCanvasConnectHandle } from './InfraCanvasConnectHandle'
import { InfraCanvasEdges } from './InfraCanvasEdges'
import { InfraCanvasGroups } from './InfraCanvasGroups'
import { useCollapsedGroups } from './useCollapsedGroups'
import { InfraCanvasInspector } from './InfraCanvasInspector'
import { InfraCanvasMinimap } from './InfraCanvasMinimap'
import { InfraCanvasModeControl } from './InfraCanvasModeControl'
import { InfraCanvasNode } from './InfraCanvasNode'
import { InfraCanvasNodeMenu } from './InfraCanvasNodeMenu'
import {
  inspectorTabFromContext,
  type InspectorTab,
} from '../canvas/inspector/inspectorTabs'
import type { ViewContext } from '../../lib/viewContext'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/hooks/use-mobile'
import { narrowFitViewport } from './narrowFit'
import { SHEET_DOCK_QUERY, panToClearSheet } from '../canvasShell/sheetDock'

const SHEET_PAN_MARGIN = 24

const PAN_STEP = 80
const FLOAT_BAR =
  'flex items-center gap-0.5 max-sm:max-w-full max-sm:flex-wrap rounded-xl border border-border bg-card/95 p-1 shadow-md backdrop-blur supports-[backdrop-filter]:bg-card/80'

export const PALETTE_MIME = 'application/x-levelrail-canvas'
export const DOMAIN_MIME = 'application/x-levelrail-canvas-domain'

// Room for the Create row on top and the toolbars below; full screen adds the mini sidebar.
const INSET: Insets = { top: 64, right: 48, bottom: 72, left: 48 }
const INSET_FULLSCREEN: Insets = { ...INSET, left: 88 }

const noop = () => undefined
const noopMove: (id: string, to: Point) => void = () => undefined

const TopologyExportMenu = lazy(() => import('./TopologyExportMenu'))

export function InfraCanvas({
  projectId,
  graph: fullGraph,
  placements,
  onDropItem,
  onConnectNodes,
  onRouteDomain,
  nodeActions,
  initialSelectedId,
  viewContext,
  onOpenResource,
  fullBleed = false,
  overlay,
  fullscreen = false,
  onFullscreenChange,
  mapMode = 'edit',
  mapReadOnly = false,
  onMapModeChange,
  leftRail = false,
  dockOpen = false,
  activeResource,
}: {
  projectId: string
  graph: ProjectTopologyGraph
  // Editing hooks, only the Canvas beta passes them.
  placements?: CanvasPositions
  onDropItem?: (item: string, at: Point) => void
  onConnectNodes?: (appId: string, targetId: string, at: Point) => void
  // Routes a host to an app: a dropped domain node, or null for a new one from Create.
  onRouteDomain?: (appId: string, domainId: string | null, at: Point) => void
  nodeActions?: (node: ProjectTopologyNode) => ReactNode
  // Opens with this node selected, for links from the dashboard.
  initialSelectedId?: string
  // Lets ?tab= open the matching inspector tab.
  viewContext?: ViewContext
  // Canvas shell: an app or database click opens the resource sheet instead.
  onOpenResource?: (node: ProjectTopologyNode) => void
  // Workspace view: fills its parent instead of sizing to the graph.
  fullBleed?: boolean
  // Floating controls the host places top left (Create, full screen).
  overlay?: ReactNode
  // Omit to hide the full screen button (topology page).
  fullscreen?: boolean
  onFullscreenChange?: (on: boolean) => void
  // Edit, Locked or Wall. The host strips the edit props for Locked and Wall.
  mapMode?: MapMode
  // Caller cannot edit: the control offers no Edit.
  mapReadOnly?: boolean
  onMapModeChange?: (next: MapMode) => void
  // Canvas shell: the floating dock sits bottom left, so overlays and fit clear it.
  leftRail?: boolean
  // A resource sheet is docked on the right and the host narrows the map.
  dockOpen?: boolean
  // The open resource sheet as kind:name, so its node is ringed.
  activeResource?: string
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const containerRef = useRef<HTMLDivElement>(null)
  const layerRef = useRef<HTMLDivElement>(null)
  const [showInfra, setShowInfra] = useState(false)
  const [showMap, setShowMap] = useState(true)
  const [pinned, setPinned] = useState(false)
  const [tab, setTab] = useState<InspectorTab | null>(() =>
    viewContext ? inspectorTabFromContext(viewContext) : null,
  )
  const reducedMotion = usePrefersReducedMotion()
  const canvasView = useMemo(
    () => buildCanvasView(fullGraph, showInfra),
    [fullGraph, showInfra],
  )
  const groupList = useProjectGroups(projectId).data
  const defs = useMemo(
    () => groupDefs(groupList ?? [], canvasView.graph),
    [groupList, canvasView.graph],
  )
  const graph = useMemo(
    () => orderForGroups(canvasView.graph, defs),
    [canvasView.graph, defs],
  )
  const { collapsed, toggle: toggleGroup } = useCollapsedGroups(projectId)
  const bands = useMemo(() => bandLayout(graph).bands, [graph])
  const facts = useCanvasNodeFacts(fullGraph)
  const isMobile = useIsMobile()
  const c = useInfraCanvas(
    projectId,
    graph,
    containerRef,
    layerRef,
    placements,
    fullscreen || leftRail ? INSET_FULLSCREEN : INSET,
    {
      holdFit: dockOpen && !isMobile,
      fitWith: isMobile ? narrowFitViewport : undefined,
    },
  )
  const wall = mapMode === 'wall'
  const locked = mapMode !== 'edit'
  const [awake, setAwake] = useState(false)
  useScreenWakeLock(wall)
  const { refit, centerOn, positions } = c
  const failedIds = useMemo(
    () => graph.nodes.filter((n) => healthOf(n) === 'failed').map((n) => n.id),
    [graph.nodes],
  )
  const seenFailed = useRef<Set<string>>(new Set())
  // Wall follows failures: centre on a newly failing node, refit when all recover.
  useEffect(() => {
    const seen = seenFailed.current
    seenFailed.current = new Set(failedIds)
    if (!wall) return
    const fresh = failedIds.find((id) => !seen.has(id))
    const pos = fresh ? positions[fresh] : undefined
    if (pos) centerOn({ x: pos.x + NODE_WIDTH / 2, y: pos.y + NODE_HEIGHT / 2 })
    else if (seen.size > 0 && failedIds.length === 0) refit()
  }, [failedIds, wall, centerOn, refit, positions])
  // Refit on every graph change while on the wall.
  useEffect(() => {
    if (wall) refit()
  }, [wall, graph.nodes.length, c.size.width, c.size.height, refit])
  useEffect(() => {
    if (!wall) return
    const exit = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (document.fullscreenElement) void document.exitFullscreen()
      onMapModeChange?.('locked')
    }
    window.addEventListener('keydown', exit)
    return () => window.removeEventListener('keydown', exit)
  }, [wall, onMapModeChange])
  const [fsSeen, setFsSeen] = useState(fullscreen)
  if (fsSeen !== fullscreen) {
    setFsSeen(fullscreen)
    c.refit()
  }
  const deployStates = useCanvasDeployState(fullGraph)
  const [link, setLink] = useState<{ from: Point; to: Point } | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(
    initialSelectedId ?? null,
  )
  const pan = useRef<{ x: number; y: number } | null>(null)
  const databases = useDatabases()
  const engineByName = useMemo(
    () => new Map((databases.data ?? []).map((d) => [d.name, d.engine])),
    [databases.data],
  )

  const nodesById = useMemo(
    () => new Map(fullGraph.nodes.map((n) => [n.id, n])),
    [fullGraph.nodes],
  )
  const failing = useMemo(
    () =>
      failingPath(graph.nodes, graph.edges, (n) => healthOf(n) === 'failed'),
    [graph],
  )
  const frames = useMemo(
    () => groupFrames(defs, c.positions, nodesById, collapsed),
    [defs, c.positions, nodesById, collapsed],
  )
  const foldedIds = useMemo(() => {
    const out = new Set<string>()
    for (const d of defs)
      if (collapsed.has(d.id)) for (const id of d.memberIds) out.add(id)
    return out
  }, [defs, collapsed])
  const railEdges = useMemo(
    () => collapseEdges(graph.edges, defs, collapsed),
    [graph.edges, defs, collapsed],
  )
  // Collapsed cards take part in edge routing like nodes.
  const railPositions = useMemo(() => {
    const out: CanvasPositions = { ...c.positions }
    for (const f of frames)
      if (f.collapsed) out[groupNodeId(f.id)] = { x: f.rect.x, y: f.rect.y }
    return out
  }, [c.positions, frames])
  const visibleNodes = useMemo(
    () =>
      graph.nodes.filter((n) => {
        if (foldedIds.has(n.id)) return false
        const p = c.positions[n.id]
        return n.id === selectedId || (p && nodeIntersects(p, c.worldRect))
      }),
    [graph.nodes, c.positions, c.worldRect, selectedId, foldedIds],
  )
  const visibleIds = useMemo(() => {
    const out = new Set(visibleNodes.map((n) => n.id))
    for (const f of frames)
      if (f.collapsed && nodeIntersects(f.rect, c.worldRect))
        out.add(groupNodeId(f.id))
    return out
  }, [visibleNodes, frames, c.worldRect])
  const screenRect = useMemo(
    () => visibleWorldRect(c.view, c.size, 0),
    [c.view, c.size],
  )
  const lod = lodOf(c.view.scale)
  const hidden = graph.nodes.length - foldedIds.size - visibleNodes.length
  const selected = selectedId ? nodesById.get(selectedId) : undefined

  // The shell shrinks the map for a docked sheet: refit into what is left, restore on close.
  const before = useRef<Viewport | null>(null)
  const openedId = useRef<string | null>(null)
  const dockWait = useRef<'open' | 'close' | null>(null)
  const wasAuto = useRef(false)
  const dockPrev = useRef(dockOpen)
  useEffect(() => {
    if (dockPrev.current === dockOpen) return
    dockPrev.current = dockOpen
    if (!window.matchMedia(SHEET_DOCK_QUERY).matches) return
    dockWait.current = dockOpen
      ? 'open'
      : before.current || wasAuto.current
        ? 'close'
        : null
  }, [dockOpen])
  const { restoreView, panBy, touched } = c
  const liveView = c.view
  const sizeW = c.size.width
  useEffect(() => {
    const wait = dockWait.current
    if (!wait || sizeW === 0) return
    dockWait.current = null
    if (wait === 'open') {
      // An untouched map keeps its zoom while docked (holdFit) and refits on close.
      before.current = touched ? liveView : null
      wasAuto.current = !touched
      // Smallest pan that keeps the opened node in the narrowed map; zoom is untouched.
      const p = openedId.current ? c.positions[openedId.current] : undefined
      if (p) {
        const left = p.x * liveView.scale + liveView.x
        const dx = panToClearSheet(
          left,
          left + NODE_WIDTH * liveView.scale,
          sizeW,
          0,
          SHEET_PAN_MARGIN,
        )
        if (dx !== 0) panBy(dx, 0)
      }
    } else if (wasAuto.current) {
      refit()
      wasAuto.current = false
    } else if (before.current) {
      restoreView(before.current)
      before.current = null
    }
    // Runs on the width change a dock toggle causes, not on every pan.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sizeW])

  const selectNode = (id: string) => {
    const n = nodesById.get(id)
    if (
      onOpenResource &&
      n &&
      !n.draft &&
      (n.kind === 'app' || n.kind === 'database')
    ) {
      openedId.current = id
      onOpenResource(n)
      return
    }
    setSelectedId(id)
  }

  const open = (id: string, nextTab?: InspectorTab) => {
    setSelectedId(id)
    if (nextTab) setTab(nextTab)
  }

  const failure = (id: string): string | undefined => {
    const d = deployStates.get(id)
    if (d?.failed) return d.failedAt ?? ''
    return failing.has(id) ? '' : undefined
  }
  const routeDomainOn = (id: string, targetId: string, at: Point) => {
    if (nodesById.get(targetId)?.kind === 'app')
      onRouteDomain?.(targetId, id, at)
  }

  const pinch = useCanvasPinch(
    containerRef,
    c,
    // A second finger turns the one finger pan into a pinch.
    () => {
      pan.current = null
    },
  )
  const onBgDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 || pinch.isPinching()) return
    e.currentTarget.setPointerCapture(e.pointerId)
    pan.current = { x: e.clientX, y: e.clientY }
    c.beginPan()
    if (!pinned) setSelectedId(null)
  }
  const onBgMove = (e: PointerEvent<HTMLDivElement>) => {
    const p = pan.current
    if (!p || pinch.isPinching()) return
    c.panBy(e.clientX - p.x, e.clientY - p.y)
    pan.current = { x: e.clientX, y: e.clientY }
  }
  const onBgUp = () => {
    if (pan.current) c.endPan()
    pan.current = null
  }

  return (
    <InfraCanvasNodeMenu
      nodes={nodesById}
      onOpen={open}
      failure={failure}
      className={cn(
        'relative block overflow-hidden',
        fullBleed
          ? 'h-full bg-muted/20'
          : [
              'rounded-xl border border-border bg-muted/20',
              canvasHeightClass(c.positions, selected !== undefined),
            ],
      )}
    >
      <div
        ref={containerRef}
        role="group"
        aria-label={t('canvasLabel', { count: graph.nodes.length })}
        onPointerDown={onBgDown}
        onPointerMove={onBgMove}
        onPointerUp={onBgUp}
        onPointerCancel={onBgUp}
        {...pinch.handlers}
        onPointerMoveCapture={(e) => {
          if (wall && !awake) setAwake(true)
          pinch.handlers.onPointerMoveCapture(e)
        }}
        onKeyDown={(e) => {
          if (e.target !== e.currentTarget) return
          if (wall && !awake) setAwake(true)
          if (
            (e.key === 'l' || e.key === 'L') &&
            !mapReadOnly &&
            !wall &&
            !e.metaKey &&
            !e.ctrlKey &&
            !e.altKey
          ) {
            onMapModeChange?.(locked ? 'edit' : 'locked')
            return
          }
          if (e.key === 'Escape' && selectedId && !pinned) {
            // Marks Escape used, so full screen stays on while a panel closes.
            e.preventDefault()
            setSelectedId(null)
          } else if (e.key === 'ArrowLeft') c.panBy(PAN_STEP, 0)
          else if (e.key === 'ArrowRight') c.panBy(-PAN_STEP, 0)
          else if (e.key === 'ArrowUp') c.panBy(0, PAN_STEP)
          else if (e.key === 'ArrowDown') c.panBy(0, -PAN_STEP)
          else if (e.key === '+' || e.key === '=') c.zoomBy(1.2)
          else if (e.key === '-') c.zoomBy(1 / 1.2)
        }}
        tabIndex={0}
        onDragOver={(e) => {
          const domain =
            onRouteDomain && e.dataTransfer.types.includes(DOMAIN_MIME)
          if (!domain && !onDropItem) return
          if (!domain && !e.dataTransfer.types.includes(PALETTE_MIME)) return
          e.preventDefault()
          e.dataTransfer.dropEffect = domain ? 'link' : 'copy'
        }}
        onDrop={(e) => {
          if (onRouteDomain && e.dataTransfer.types.includes(DOMAIN_MIME)) {
            e.preventDefault()
            const id = document
              .elementFromPoint(e.clientX, e.clientY)
              ?.closest('[data-node-id]')
              ?.getAttribute('data-node-id')
            if (id && nodesById.get(id)?.kind === 'app') {
              onRouteDomain(id, null, { x: e.clientX, y: e.clientY })
            }
            return
          }
          const item = e.dataTransfer.getData(PALETTE_MIME)
          if (!onDropItem || !item) return
          e.preventDefault()
          const rect = e.currentTarget.getBoundingClientRect()
          const { x, y, scale } = c.view
          onDropItem(item, {
            x: (e.clientX - rect.left - x) / scale - NODE_WIDTH / 2,
            y: (e.clientY - rect.top - y) / scale - NODE_HEIGHT / 2,
          })
        }}
        className="absolute inset-0 touch-none cursor-grab bg-[radial-gradient(circle,var(--color-border)_1px,transparent_1px)] bg-[size:24px_24px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring active:cursor-grabbing"
      >
        <div
          // Compositor-only: the hook writes the transform through this ref.
          ref={layerRef}
          className="absolute left-0 top-0 origin-top-left will-change-transform"
        >
          <InfraCanvasBands bands={bands} positions={c.positions} />
          <InfraCanvasGroups
            frames={frames}
            scale={c.view.scale}
            onToggle={toggleGroup}
          />
          <InfraCanvasEdges
            edges={railEdges}
            positions={railPositions}
            visible={visibleIds}
            highlighted={selectedId}
            facts={facts}
            reducedMotion={reducedMotion}
            scale={c.view.scale}
            failingPath={failing}
          />
          {link ? (
            <svg
              aria-hidden="true"
              className="pointer-events-none absolute left-0 top-0 size-px overflow-visible"
            >
              <line
                x1={link.from.x}
                y1={link.from.y}
                x2={link.to.x}
                y2={link.to.y}
                strokeDasharray="6 4"
                strokeWidth={2}
                className="stroke-ring"
              />
            </svg>
          ) : null}
          {visibleNodes.map((n) => {
            const pos = c.positions[n.id]
            if (!pos) return null
            const card = (
              <InfraCanvasNode
                node={n}
                position={pos}
                health={healthOf(n)}
                brand={brandOfNode(n, engineByName)}
                scale={c.view.scale}
                lod={lod}
                tray={canvasView.trays.get(n.id)}
                selected={n.id === selectedId}
                active={activeResource === `${n.kind}:${n.label}`}
                selectedTrayId={selectedId}
                onSelect={selectNode}
                onMove={locked ? noopMove : c.moveNode}
                onMoveEnd={locked ? noop : c.persist}
                facts={facts.get(n.id)}
                alert={failing.has(n.id)}
                onDropOn={
                  onRouteDomain && n.kind === 'domain'
                    ? routeDomainOn
                    : undefined
                }
              />
            )
            const deploy = n.kind === 'app' ? deployStates.get(n.id) : undefined
            return (
              <Fragment key={n.id}>
                {card}
                {deploy && !n.draft ? (
                  <InfraCanvasDeployStrip
                    app={n.label}
                    position={pos}
                    state={deploy}
                    below={canvasView.trays.get(n.id)?.length ? 26 : 0}
                  />
                ) : null}
                {onConnectNodes && n.kind === 'app' ? (
                  <InfraCanvasConnectHandle
                    appId={n.id}
                    position={pos}
                    scale={c.view.scale}
                    title={t('connectHandle', { name: n.label })}
                    onDrag={setLink}
                    onDrop={onConnectNodes}
                  />
                ) : null}
              </Fragment>
            )
          })}
        </div>
      </div>

      {wall ? (
        <WallStrip
          nodes={graph.nodes}
          onExit={() => {
            if (document.fullscreenElement) void document.exitFullscreen()
            onMapModeChange?.('locked')
          }}
          showExit={awake}
        />
      ) : null}

      {overlay && !wall ? (
        <div className="pointer-events-none absolute right-3 top-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center justify-end gap-2 [&>*]:pointer-events-auto">
          {overlay}
        </div>
      ) : null}

      {wall ? null : (
        <div
          className={cn(
            'absolute bottom-3 left-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-2 max-sm:bottom-[max(0.75rem,env(safe-area-inset-bottom))] max-sm:left-[max(0.75rem,env(safe-area-inset-left))]',
            leftRail && 'md:left-20',
          )}
        >
          <div
            role="toolbar"
            aria-label={t('toolbar.zoomBar')}
            className={FLOAT_BAR}
          >
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:size-11"
              onClick={() => c.zoomBy(1 / 1.2)}
              aria-label={t('toolbar.zoomOut')}
            >
              <MinusGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className="min-w-14 tabular-nums max-sm:h-11"
              onClick={() => c.zoomTo(1)}
              aria-label={t('toolbar.zoomReset')}
              title={t('toolbar.zoomReset')}
            >
              <span aria-live="polite">
                {t('toolbar.zoomPercent', {
                  percent: Math.round(c.view.scale * 100),
                })}
              </span>
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:size-11"
              onClick={() => c.zoomBy(1.2)}
              aria-label={t('toolbar.zoomIn')}
            >
              <PlusGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:size-11"
              onClick={c.fit}
              aria-label={t('toolbar.fit')}
              title={t('toolbar.fit')}
            >
              <MinimizeGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            {onFullscreenChange ? (
              <Button
                variant={fullscreen ? 'secondary' : 'ghost'}
                size="icon-sm"
                className="max-sm:size-11"
                aria-pressed={fullscreen}
                onClick={() => onFullscreenChange(!fullscreen)}
                aria-label={
                  fullscreen
                    ? t('toolbar.exitFullscreen')
                    : t('toolbar.fullscreen')
                }
                title={
                  fullscreen
                    ? t('toolbar.exitFullscreen')
                    : t('toolbar.fullscreen')
                }
              >
                {fullscreen ? (
                  <Minimize2GlassIcon className="size-4" aria-hidden="true" />
                ) : (
                  <Maximize2GlassIcon className="size-4" aria-hidden="true" />
                )}
              </Button>
            ) : null}
          </div>
          <div
            role="toolbar"
            aria-label={t('toolbar.label')}
            className={FLOAT_BAR}
          >
            {onMapModeChange ? (
              <InfraCanvasModeControl
                mode={mapMode}
                readOnly={mapReadOnly}
                onChange={onMapModeChange}
              />
            ) : null}
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:size-11"
              disabled={locked}
              onClick={c.resetLayout}
              aria-label={t('toolbar.resetLayout')}
              title={t('toolbar.resetLayout')}
            >
              <RotateCcwGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            <Button
              variant={showMap ? 'secondary' : 'ghost'}
              size="icon-sm"
              className="max-sm:size-11"
              aria-pressed={showMap}
              onClick={() => setShowMap((v) => !v)}
              aria-label={t('minimap.toggle')}
              title={t('minimap.toggle')}
            >
              <MapGlassIcon className="size-4" aria-hidden="true" />
            </Button>
            {fullGraph.nodes.some(
              (n) => n.kind === 'load_balancer' || n.kind === 'node',
            ) ? (
              <Button
                variant={showInfra ? 'secondary' : 'ghost'}
                size="sm"
                className="max-sm:h-11"
                aria-pressed={showInfra}
                onClick={() => setShowInfra((v) => !v)}
              >
                <ServerGlassIcon className="size-4" aria-hidden="true" />
                {t('toolbar.infra')}
              </Button>
            ) : null}
            <Suspense fallback={null}>
              <TopologyExportMenu projectId={projectId} />
            </Suspense>
          </div>
        </div>
      )}

      {showMap && !wall ? (
        <div className="absolute bottom-3 right-3 z-10 overflow-hidden rounded-xl border border-border bg-card/95 p-1 shadow-md max-sm:hidden">
          <InfraCanvasMinimap
            nodes={graph.nodes}
            positions={c.positions}
            health={healthOf}
            viewRect={screenRect}
            size={c.size}
            watchView={c.watchView}
            onCenter={c.centerOn}
          />
        </div>
      ) : null}

      {fullBleed && !wall ? (
        <p
          className={cn(
            'pointer-events-none absolute top-4 z-0 whitespace-nowrap rounded-full bg-card/80 px-3 py-1 text-xs text-muted-foreground max-2xl:hidden',
            fullscreen || leftRail ? 'left-20' : 'left-3',
          )}
        >
          {t('hint')}
        </p>
      ) : null}

      {hidden > 0 && !wall ? (
        <p
          className={cn(
            'absolute bottom-16 left-3 rounded-md bg-card px-2 py-1 text-xs text-muted-foreground',
            leftRail && 'md:left-20',
          )}
        >
          {t('toolbar.hidden', { count: hidden })}
        </p>
      ) : null}

      {selected && !wall ? (
        <InfraCanvasInspector
          belowOverlay={overlay !== undefined}
          pinned={pinned}
          onPinnedChange={setPinned}
          node={selected}
          inspectorTab={tab}
          onInspectorTabChange={setTab}
          health={healthOf(selected)}
          nodes={nodesById}
          edges={fullGraph.edges}
          onClose={() => {
            setSelectedId(null)
            setPinned(false)
          }}
          onSelect={setSelectedId}
          actions={nodeActions?.(selected)}
        />
      ) : null}
    </InfraCanvasNodeMenu>
  )
}

function WallStrip({
  nodes,
  showExit,
  onExit,
}: {
  nodes: ProjectTopologyNode[]
  showExit: boolean
  onExit: () => void
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const items = nodes.filter((n) => n.kind === 'app' || n.kind === 'database')
  const healthy = items.filter((n) => healthOf(n) === 'healthy').length
  const failing = items.filter((n) => healthOf(n) === 'failed')
  return (
    <div className="pointer-events-none absolute inset-x-3 top-3 z-10 flex items-center gap-2">
      <p
        role="status"
        className={cn(
          'min-w-0 flex-1 truncate rounded-xl border bg-card/95 px-3 py-1.5 text-xs shadow-md',
          failing.length > 0
            ? 'border-destructive text-destructive'
            : 'border-border text-foreground',
        )}
      >
        {t('wall.healthy', { healthy, total: items.length })}
        {failing.length > 0
          ? ` · ${t('wall.failing', { names: failing.map((n) => n.label).join(', ') })}`
          : ''}
      </p>
      {showExit ? (
        <Button
          variant="secondary"
          size="sm"
          className="pointer-events-auto"
          onClick={onExit}
        >
          {t('wall.exit')}
        </Button>
      ) : null}
    </div>
  )
}
