import {
  Fragment,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import type { PointerEvent, ReactNode } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { toast } from '@/components/ui/toast'
import {
  MinimizeGlassIcon,
  RotateCcwGlassIcon,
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
import {
  defaultLayerState,
  filterByLayers,
  latencyOn,
  LAYER_IDS,
  layerOfKind,
  showEmptyFor,
  type LayerId,
} from '../../lib/canvasLayers'
import { useInfraCanvas } from '../../hooks/useInfraCanvas'
import {
  useCanvasLayoutSync,
  type LayoutNotice,
} from '../../hooks/useCanvasLayoutSync'
import { useCanvasPinch } from '../../hooks/useCanvasPinch'
import { useCanvasHealthAnnouncer } from '../../hooks/useCanvasHealthAnnouncer'
import { useCanvasDeployState } from '../../hooks/useCanvasDeployState'
import { failingPath, stripVisible } from '../../lib/canvasFlows'
import { failDenseNodes } from '../../lib/canvasFailDensity'
import { InfraCanvasDeployStrip } from './InfraCanvasDeployStrip'
import { useCanvasNodeFacts } from '../../hooks/useCanvasNodeFacts'
import { usePrefersReducedMotion } from '../../hooks/usePrefersReducedMotion'
import { useFocusRestore } from '../../hooks/useFocusRestore'
import { useStableCallback } from '../../hooks/useStableCallback'
import { useScreenWakeLock, type MapMode } from '../../hooks/useMapMode'
import {
  bandLayout,
  dockedPosition,
  DOCK_GAP,
  DOCK_HEIGHT,
  brandOfNode,
  buildCanvasView,
  canvasHeightClass,
  canvasPhoneHeightClass,
  collapseEdges,
  groupDefs,
  groupFrames,
  groupNodeId,
  healthOf,
  lodOf,
  countOffscreen,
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
import { InfraCanvasLatency } from './InfraCanvasLatency'
import { useIdlePreload } from '@/lib/lazyDialog'
import { InfraCanvasGroups } from './InfraCanvasGroups'
import { useCollapsedGroups } from './useCollapsedGroups'
import { InfraCanvasHiddenChip } from './InfraCanvasHiddenChip'
import { InfraCanvasLayersMenu } from './InfraCanvasLayersMenu'
import { useCanvasLayers } from './useCanvasLayers'
import { InfraCanvasViewsMenu } from './InfraCanvasViewsMenu'
import type { CanvasView } from '../../queries/canvasViews'
import { cardKey, useUsageLevels, useUsageMode } from './useUsageLayer'
import { InfraCanvasInspector } from './InfraCanvasInspector'
import type { QueueAppAction } from './InfraCanvasQuickActions'
import { InfraCanvasMinimap } from './InfraCanvasMinimap'
import { InfraCanvasModeControl } from './InfraCanvasModeControl'
import { InfraCanvasNode } from './InfraCanvasNode'
import { InfraCanvasDockedDb } from './InfraCanvasDockedDb'
import { useCanvasPopped } from './useCanvasPopped'
import {
  classifySatellites,
  satelliteMode,
  stripSatellites,
} from '../../lib/canvasSatellites'
import {
  InfraCanvasNodeExpand,
  InfraCanvasNodePopover,
} from './InfraCanvasFocus'
import {
  CAMERA_ENTER_MS,
  EXPAND_PANEL_HEIGHT,
} from '../../lib/canvasCameraConfig'
import {
  clickStep,
  escapeStep,
  FOCUS_IDLE,
  opensSheet,
  reopensPopover,
  type FocusState,
} from '../../lib/canvasFocus'
import { InfraCanvasNodeMenu } from './InfraCanvasNodeMenu'
import {
  inspectorTabFromContext,
  type InspectorTab,
} from '../canvas/inspector/inspectorTabs'
import { parseNode, type ViewContext } from '../../lib/viewContext'
import { useReusedMap, useReusedRecord } from '../../lib/stableEntries'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/hooks/use-mobile'
import { narrowFitViewport } from './narrowFit'
import { SHEET_DOCK_QUERY, panToClearSheet } from '../canvasShell/sheetDock'
import { useCanvasHud } from '../canvasShell/hudContext'
import { HudSlot } from '../canvasShell/HudSlot'

const SHEET_PAN_MARGIN = 24

const PAN_STEP = 80
const FLOAT_BAR =
  'flex items-center gap-0.5 max-w-full flex-wrap rounded-xl border border-border bg-card/95 p-1 shadow-md'

export const PALETTE_MIME = 'application/x-levelrail-canvas'
export const DOMAIN_MIME = 'application/x-levelrail-canvas-domain'

// Room for the Create row on top and the toolbars below; full screen adds the mini sidebar.
const INSET: Insets = { top: 64, right: 48, bottom: 72, left: 48 }
const INSET_FULLSCREEN: Insets = { ...INSET, left: 88 }
// Phones have no side rail: use the width for the map.
const INSET_NARROW: Insets = {
  top: 56,
  right: 12,
  bottom: 24,
  left: 12,
}

const noop = () => undefined
const noopMove: (id: string, to: Point) => void = () => undefined

const TopologyExportMenu = lazy(() => import('./TopologyExportMenu'))
const CardQuickActions = lazy(() =>
  import('../mobile/CardQuickActions').then((m) => ({
    default: m.CardQuickActions,
  })),
)
const ProjectSaveTemplateDialog = lazy(
  () => import('./ProjectSaveTemplateDialog'),
)
const InfraCanvasFind = lazy(() =>
  import('./InfraCanvasFind').then((m) => ({ default: m.InfraCanvasFind })),
)
const InfraCanvasTimeline = lazy(() => import('./InfraCanvasTimeline'))

export function InfraCanvas({
  projectId,
  graph: fullGraph,
  placements,
  onDropItem,
  onConnectNodes,
  onRouteDomain,
  nodeActions,
  onQueueAction,
  queuedActions,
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
  // Draft only restart and redeploy; the Canvas beta passes both.
  onQueueAction?: (node: ProjectTopologyNode, action: QueueAppAction) => void
  queuedActions?: (node: ProjectTopologyNode) => readonly QueueAppAction[]
  // Opens with this node selected, for links from the dashboard.
  initialSelectedId?: string
  // Lets ?tab= open the matching inspector tab.
  viewContext?: ViewContext
  // Canvas shell: an app or database click opens the resource sheet instead.
  onOpenResource?: (node: ProjectTopologyNode) => boolean | void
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
  const [showMap, setShowMap] = useState(true)
  const [zoomNote, setZoomNote] = useState(false)
  const [pinned, setPinned] = useState(false)
  const [tab, setTab] = useState<InspectorTab | null>(() =>
    viewContext ? inspectorTabFromContext(viewContext) : null,
  )
  const reducedMotion = usePrefersReducedMotion()
  const wall = mapMode === 'wall'
  // Leaving the wall returns focus to the mode choice that opened it.
  useFocusRestore(wall, {
    fallback: '[role="radiogroup"] [role="radio"][aria-checked="true"]',
  })
  // A focused card stays mounted while panned offscreen, or focus would vanish.
  const [focusedCardId, setFocusedCardId] = useState<string | null>(null)
  useEffect(() => {
    const root = containerRef.current
    if (!root) return
    const onIn = (e: FocusEvent) => {
      const t = e.target
      const id =
        t instanceof Element &&
        root.contains(t) &&
        t.getAttribute('data-node-id')
      setFocusedCardId(id || null)
    }
    document.addEventListener('focusin', onIn)
    return () => document.removeEventListener('focusin', onIn)
  }, [])
  const locked = mapMode !== 'edit'
  const layerCtl = useCanvasLayers(wall)
  const showEmpty = showEmptyFor(layerCtl.state, !locked)
  const [idle, setIdle] = useState(false)
  useIdlePreload(useCallback(() => setIdle(true), []))
  const layerFilter = useMemo(
    () => filterByLayers(fullGraph, layerCtl.state, !locked),
    [fullGraph, layerCtl.state, locked],
  )
  const layersPresent = useMemo(() => {
    const out = new Set<LayerId>()
    for (const n of fullGraph.nodes) {
      const id = layerOfKind(n.kind)
      if (id) out.add(id)
    }
    return out
  }, [fullGraph.nodes])
  // Layers already dropped hosts, so the view never filters them again.
  const canvasView = useMemo(
    () => buildCanvasView(layerFilter.graph, true),
    [layerFilter.graph],
  )
  const groupList = useProjectGroups(projectId).data
  const { popped, toggle: togglePop } = useCanvasPopped(projectId)
  const sats = useMemo(
    () => classifySatellites(canvasView.graph, fullGraph, popped),
    [canvasView.graph, fullGraph, popped],
  )
  const cardBadges = useReusedMap(sats.badges)
  const cardTrays = useReusedMap(canvasView.trays)
  // Badges and docked databases leave the layout, so they leave no gaps or rails.
  const layoutGraph = useMemo(
    () => stripSatellites(canvasView.graph, sats),
    [canvasView.graph, sats],
  )
  const defs = useMemo(
    () => groupDefs(groupList ?? [], layoutGraph),
    [groupList, layoutGraph],
  )
  const graph = useMemo(
    () => orderForGroups(layoutGraph, defs),
    [layoutGraph, defs],
  )
  const { collapsed, toggle: toggleGroup } = useCollapsedGroups(projectId)
  const facts = useCanvasNodeFacts(fullGraph)
  const isMobile = useIsMobile()
  const hud = useCanvasHud()
  const hudTop = hud?.top
  const hudBottom = hud?.bottom
  const hudInset = useMemo(
    () =>
      hudTop === undefined || hudBottom === undefined
        ? undefined
        : {
            top: hudTop + 12,
            bottom: hudBottom + 12,
            left: isMobile ? 12 : 88,
            right: isMobile ? 12 : 48,
          },
    [hudTop, hudBottom, isMobile],
  )
  const phoneGroups = useMemo(
    () => defs.filter((d) => !collapsed.has(d.id)).map((d) => d.memberIds),
    [defs, collapsed],
  )
  const layoutSync = useCanvasLayoutSync(
    projectId,
    !isMobile,
    useCallback(
      (kind: LayoutNotice) =>
        toast.add({
          title: t(
            kind === 'readOnly'
              ? 'toolbar.layoutLocalOnly'
              : 'toolbar.layoutSaveFailed',
          ),
          type: 'info',
        }),
      [t],
    ),
  )
  const c = useInfraCanvas(
    projectId,
    graph,
    containerRef,
    layerRef,
    placements,
    hudInset ??
      (isMobile
        ? INSET_NARROW
        : fullscreen || leftRail
          ? INSET_FULLSCREEN
          : INSET),
    {
      // In a canvas view the map refits around the sheet instead.
      holdFit: dockOpen && !isMobile && !hud,
      fitWith: isMobile ? narrowFitViewport : undefined,
      phoneRows: isMobile,
      phoneGroups,
      layoutSync,
    },
  )
  const bands = useMemo(
    () => bandLayout(graph, c.perRow, c.phone).bands,
    [graph, c.perRow, c.phone],
  )
  // The enter zoom reads its length from the camera constants through a CSS variable.
  useLayoutEffect(() => {
    containerRef.current?.style.setProperty(
      '--canvas-enter-ms',
      `${CAMERA_ENTER_MS}ms`,
    )
  }, [])
  const [awake, setAwake] = useState(false)
  useScreenWakeLock(wall)
  const { refit, centerOn, positions } = c
  const failedIds = useMemo(
    () => graph.nodes.filter((n) => healthOf(n) === 'failed').map((n) => n.id),
    [graph.nodes],
  )
  // Wall has its own status line, so the quiet note covers the other modes.
  const healthNote = useCanvasHealthAnnouncer(graph.nodes, wall)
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
    // Capture, so focus left on the body or a stopped event still exits the wall.
    const exit = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      const el = e.target instanceof Element ? e.target : null
      if (
        el?.closest(
          'input, textarea, select, [contenteditable="true"], [role="menu"], [role="listbox"]',
        )
      )
        return
      if (document.fullscreenElement) void document.exitFullscreen()
      onMapModeChange?.('locked')
    }
    window.addEventListener('keydown', exit, true)
    return () => window.removeEventListener('keydown', exit, true)
  }, [wall, onMapModeChange])
  const [fsSeen, setFsSeen] = useState(fullscreen)
  if (fsSeen !== fullscreen) {
    setFsSeen(fullscreen)
    c.refit()
  }
  const deployStates = useCanvasDeployState(fullGraph)
  // Space the volume tray and deploy strip already take under a card.
  const underCard = (n: ProjectTopologyNode) =>
    (canvasView.trays.get(n.id)?.length ? 26 : 0) +
    (n.kind === 'app' && !n.draft && stripVisible(deployStates.get(n.id))
      ? 26
      : 0)
  // Docked databases are drawn at a fixed offset under their app, not laid out.
  const dockRaw = useMemo(() => {
    const out: CanvasPositions = {}
    const byId = new Map(canvasView.graph.nodes.map((n) => [n.id, n]))
    for (const [appId, dbs] of sats.docked) {
      const app = byId.get(appId)
      const base = c.positions[appId]
      if (!app || !base) continue
      const below = underCard(app)
      dbs.forEach((d, i) => {
        out[d.id] = dockedPosition(base, below + i * (DOCK_HEIGHT + DOCK_GAP))
      })
    }
    return out
    // underCard reads trays and deploy states, listed here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sats.docked, c.positions, canvasView, deployStates])
  const dockPositions = useReusedRecord(dockRaw)
  const posOf = (id: string): Point | undefined =>
    c.positions[id] ?? dockPositions[id]
  const [link, setLink] = useState<{ from: Point; to: Point } | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(
    initialSelectedId ?? null,
  )
  // Canvas shell: a click focuses and expands, the sheet is the second step.
  const focusMode = onOpenResource !== undefined
  const [focus, setFocus] = useState<FocusState>(FOCUS_IDLE)
  const focusRef = useRef<FocusState>(FOCUS_IDLE)
  const [popoverId, setPopoverId] = useState<string | null>(null)
  const applyFocus = (next: FocusState) => {
    focusRef.current = next
    setFocus(next)
  }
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
  const spotlightId = focusMode ? (focus.id ?? popoverId) : null
  const [finding, setFinding] = useState(false)
  const flyTo = (id: string) => {
    const pos = posOf(id)
    if (pos)
      c.focusOn({ x: pos.x, y: pos.y, width: NODE_WIDTH, height: NODE_HEIGHT })
  }
  const denseFail = useMemo(() => failDenseNodes(graph.nodes), [graph])
  // Members with a deploy strip, tray or docked database need the tall foot.
  const footIds = useMemo(
    () =>
      new Set(
        graph.nodes
          .filter(
            (n) =>
              sats.docked.has(n.id) ||
              canvasView.trays.get(n.id)?.length ||
              (n.kind === 'app' &&
                !n.draft &&
                stripVisible(deployStates.get(n.id))),
          )
          .map((n) => n.id),
      ),
    [graph.nodes, sats.docked, canvasView.trays, deployStates],
  )
  const frames = useMemo(
    () => groupFrames(defs, c.positions, nodesById, collapsed, footIds),
    [defs, c.positions, nodesById, collapsed, footIds],
  )
  // node=group:<id> from the import summary: fit the frame once, ignore a gone group.
  const ctxNode = parseNode(viewContext?.node)
  const focusGroupId = ctxNode?.kind === 'group' ? ctxNode.name : null
  const groupFocused = useRef<string | null>(null)
  useEffect(() => {
    if (!focusGroupId || groupFocused.current === focusGroupId) return
    const frame = frames.find((f) => f.id === focusGroupId)
    if (!frame) return
    groupFocused.current = focusGroupId
    c.focusOn(frame.rect)
  }, [focusGroupId, frames]) // eslint-disable-line react-hooks/exhaustive-deps
  const openRects = useMemo(
    () => frames.filter((f) => !f.collapsed).map((f) => f.rect),
    [frames],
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
    const out: CanvasPositions = { ...c.positions, ...dockPositions }
    for (const f of frames)
      if (f.collapsed) out[groupNodeId(f.id)] = { x: f.rect.x, y: f.rect.y }
    return out
  }, [c.positions, dockPositions, frames])
  const visibleNodes = useMemo(
    () =>
      graph.nodes.filter((n) => {
        if (foldedIds.has(n.id)) return false
        const p = c.positions[n.id]
        return (
          n.id === selectedId ||
          n.id === focusedCardId ||
          (p && nodeIntersects(p, c.worldRect))
        )
      }),
    [
      graph.nodes,
      c.positions,
      c.worldRect,
      selectedId,
      focusedCardId,
      foldedIds,
    ],
  )
  const usage = useUsageMode()
  const visibleCardKeys = useMemo(
    () => visibleNodes.map((n) => cardKey(n.kind, n.label)),
    [visibleNodes],
  )
  const usageLevels = useUsageLevels(usage.mode, visibleCardKeys)
  // A saved view restores layers and usage, then eases the camera. Edit is skipped for read-only callers.
  const applyView = useStableCallback((v: CanvasView) => {
    const next = defaultLayerState()
    for (const id of LAYER_IDS) next.layers[id] = v.layers.includes(id)
    layerCtl.setAll({ ...next, showEmpty: v.show_empty })
    if (v.usage_mode) usage.setMode(v.usage_mode)
    if (
      v.map_mode &&
      onMapModeChange &&
      !(mapReadOnly && v.map_mode === 'edit')
    )
      onMapModeChange(v.map_mode)
    c.animateTo({ x: v.camera.x, y: v.camera.y, scale: v.camera.zoom })
  })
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
  const hidden = countOffscreen(
    graph.nodes,
    c.positions,
    screenRect,
    c.size,
    foldedIds,
  )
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
    if (hud) {
      c.refit()
      return
    }
    if (!window.matchMedia(SHEET_DOCK_QUERY).matches) return
    dockWait.current = dockOpen
      ? 'open'
      : before.current || wasAuto.current
        ? 'close'
        : null
  }, [dockOpen]) // eslint-disable-line react-hooks/exhaustive-deps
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

  const routePorts = useMemo(() => {
    const out = new Map<string, number>()
    for (const e of fullGraph.edges)
      if (e.kind === 'routing' && e.port) out.set(e.from, e.port)
    return out
  }, [fullGraph.edges])
  // A badge click opens that domain's quick view without moving the camera.
  const openBadge = (id: string) => {
    if (!focusMode) {
      applyFocus(FOCUS_IDLE)
      setPopoverId(null)
      setSelectedId(id)
      return
    }
    const node = nodesById.get(id)
    // A domain badge has no card to expand: one click opens its app's Domains tab.
    if (node?.kind === 'domain' && onOpenResource) {
      if (onOpenResource(node) !== false) {
        openedId.current = id
        return
      }
    }
    applyFocus({ id, restore: focusRef.current.restore ?? c.getView() })
    setSelectedId(id)
    setPopoverId(id)
  }
  const badgeNode =
    popoverId && sats.badgeOf.has(popoverId)
      ? nodesById.get(popoverId)
      : undefined
  const badgeAt = badgeNode
    ? c.positions[sats.badgeOf.get(badgeNode.id) ?? '']
    : undefined
  const popAction = (id: string, isPopped: boolean): ReactNode => (
    <Button
      size="sm"
      variant="outline"
      onClick={() => {
        togglePop(id)
        setPopoverId(null)
      }}
    >
      {isPopped ? t('badge.dockBack') : t('badge.popOut')}
    </Button>
  )

  const selectNode = (id: string) => {
    const n = nodesById.get(id)
    const pos = posOf(id)
    if (focusMode && wall) return
    if (!focusMode || !n || !pos || n.draft || n.removed) {
      applyFocus(FOCUS_IDLE)
      setPopoverId(null)
      setSelectedId(id)
      return
    }
    const sheet = opensSheet(n)
    const step = clickStep(focusRef.current, id, sheet, c.getView())
    if (step.effect === 'open') {
      openedId.current = id
      onOpenResource?.(n)
      return
    }
    if (step.effect === 'none') {
      // A card that stays focused (popped out, then clicked again) must reopen its popover.
      if (reopensPopover(focusRef.current, id, sheet)) setPopoverId(id)
      return
    }
    applyFocus(step.state)
    setSelectedId(id)
    setPopoverId(null)
    const below = underCard(n)
    c.focusOn(
      {
        x: pos.x,
        y: pos.y,
        width: NODE_WIDTH,
        height: NODE_HEIGHT + (sheet ? EXPAND_PANEL_HEIGHT + below : 0),
      },
      () => {
        if (!sheet) setPopoverId(id)
      },
    )
  }

  // Esc ladder below the sheet: un-expand and ease back to the earlier camera.
  const stepBack = (): boolean => {
    const step = escapeStep(focusRef.current, dockOpen)
    if (step.effect === 'none') return false
    const restore = focusRef.current.restore
    applyFocus(step.state)
    // The toolbar holding focus unmounts with the selection, so hand focus to its card.
    const active = document.activeElement
    const cardId = selectedId
    if (
      cardId &&
      active instanceof HTMLElement &&
      !active.hasAttribute('data-node-id') &&
      containerRef.current?.contains(active)
    ) {
      const sel = `[data-node-id="${cardId.replace(/["\\]/g, '\\$&')}"]`
      requestAnimationFrame(() => {
        containerRef.current?.querySelector<HTMLElement>(sel)?.focus()
      })
    }
    setSelectedId(null)
    setPopoverId(null)
    if (step.effect === 'restore' && restore) c.animateTo(restore)
    return true
  }
  const stepBackRef = useRef(stepBack)
  useEffect(() => {
    stepBackRef.current = stepBack
  })
  useEffect(() => {
    if (!focusMode) return
    // Capture runs before the sheet's own Esc, so an open sheet still reads as open.
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      const el = e.target as HTMLElement | null
      // A menu or list handles its own Escape first.
      if (
        el?.closest(
          'input, textarea, select, [contenteditable="true"], [role="menu"], [role="listbox"]',
        )
      )
        return
      if (stepBackRef.current()) e.preventDefault()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [focusMode])
  // A pan or zoom moves the card out from under the popover: close it.
  const { watchView } = c
  useEffect(() => {
    if (!popoverId) return
    return watchView(() => setPopoverId(null))
  }, [popoverId, watchView])

  const open = (id: string, nextTab?: InspectorTab) => {
    setSelectedId(id)
    if (nextTab) setTab(nextTab)
  }
  const [quickId, setQuickId] = useState<string | null>(null)
  const quickNode = quickId ? nodesById.get(quickId) : undefined

  const failure = (id: string): string | undefined => {
    const d = deployStates.get(id)
    if (d?.failed) return d.failedAt ?? ''
    return failing.has(id) ? '' : undefined
  }
  const routeDomainOn = useStableCallback(
    (id: string, targetId: string, at: Point) => {
      if (nodesById.get(targetId)?.kind === 'app')
        onRouteDomain?.(targetId, id, at)
    },
  )
  const badgePortOf = useStableCallback((id: string) => routePorts.get(id))
  const selectCard = useStableCallback((id: string) => selectNode(id))
  const openCardBadge = useStableCallback((id: string) => openBadge(id))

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
    if (!pinned) {
      setSelectedId(null)
      applyFocus(FOCUS_IDLE)
      setPopoverId(null)
    }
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
      onQuick={setQuickId}
      failure={failure}
      className={cn(
        // Phones stack the map and the toolbar so nothing sits under the bar.
        '@container relative block overflow-hidden max-sm:flex max-sm:flex-col [&_[data-find=dim]]:opacity-30 [&_[data-find=match]]:ring-2 [&_[data-find=match]]:ring-ring',
        fullBleed
          ? 'h-full bg-muted/20'
          : [
              'rounded-xl border border-border bg-muted/20',
              canvasHeightClass(c.positions, selected !== undefined),
              canvasPhoneHeightClass(c.positions, selected !== undefined),
            ],
      )}
    >
      <p role="status" className="sr-only">
        {healthNote}
      </p>
      <div
        ref={containerRef}
        role="group"
        aria-label={t('canvasLabel', { count: graph.nodes.length })}
        onWheel={() => setZoomNote(false)}
        onPointerDown={onBgDown}
        onPointerMove={onBgMove}
        onPointerUp={onBgUp}
        onPointerCancel={onBgUp}
        {...pinch.handlers}
        onPointerDownCapture={(e) => {
          c.stopCamera()
          pinch.handlers.onPointerDownCapture(e)
        }}
        onPointerMoveCapture={(e) => {
          if (wall && !awake) setAwake(true)
          pinch.handlers.onPointerMoveCapture(e)
        }}
        onKeyDown={(e) => {
          const tag = e.target instanceof HTMLElement ? e.target.tagName : ''
          if (
            e.key === '/' &&
            !wall &&
            !e.metaKey &&
            !e.ctrlKey &&
            !e.altKey &&
            tag !== 'INPUT' &&
            tag !== 'TEXTAREA'
          ) {
            e.preventDefault()
            setFinding(true)
            return
          }
          // Arrows bubbled from a card the card did not use (Locked) still pan.
          const fromCard =
            e.key.startsWith('Arrow') &&
            !e.defaultPrevented &&
            e.target instanceof Element &&
            e.target.closest('[data-node-id]') !== null
          if (e.target !== e.currentTarget && !fromCard) return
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
            if (focusMode) stepBack()
            else setSelectedId(null)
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
        data-canvas-viewport=""
        className={cn(
          // The map refits beside the open panel, so it covers no card.
          selected && !wall && !(focusMode && focus.id === selected.id)
            ? '@4xl:right-[31.5rem]'
            : null,
          'absolute inset-0 max-sm:relative max-sm:inset-auto max-sm:min-h-0 max-sm:flex-1 touch-none cursor-grab bg-[radial-gradient(circle,var(--color-border)_1px,transparent_1px)] bg-[size:24px_24px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring active:cursor-grabbing',
          focusMode &&
            fullBleed &&
            'motion-safe:animate-in motion-safe:fade-in motion-safe:zoom-in-95 motion-safe:duration-(--canvas-enter-ms)',
        )}
      >
        <div
          // Compositor-only: the hook writes the transform through this ref.
          ref={layerRef}
          className="absolute left-0 top-0 origin-top-left will-change-transform"
        >
          <InfraCanvasBands
            bands={bands}
            positions={c.positions}
            above={isMobile}
            avoid={openRects}
          />
          {spotlightId ? (
            // Dims the rest of the map; no backdrop blur on the panned layer. Presses fall through to the map.
            <div
              aria-hidden="true"
              data-focus-scrim
              className="menu-scrim pointer-events-none absolute! -inset-[100000px]! z-10! motion-safe:animate-in motion-safe:fade-in motion-safe:duration-150 backdrop-blur-none! backdrop-filter-none!"
            />
          ) : null}
          <InfraCanvasGroups
            frames={frames}
            scale={c.view.scale}
            onToggle={toggleGroup}
            highlightId={focusGroupId}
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
          {idle && latencyOn(layerCtl.state) ? (
            <InfraCanvasLatency
              edges={railEdges}
              positions={railPositions}
              visible={visibleIds}
            />
          ) : null}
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
                tray={cardTrays.get(n.id)}
                badges={cardBadges.get(n.id)}
                badgeMode={satelliteMode(lod)}
                activeBadgeId={popoverId}
                badgePort={badgePortOf}
                onBadgeOpen={openCardBadge}
                selected={n.id === selectedId}
                focused={spotlightId === n.id}
                quietAlert={denseFail}
                active={
                  activeResource ===
                  (n.kind === 'node'
                    ? `server:${n.id.replace(/^node:/, '')}`
                    : `${n.kind}:${n.label}`)
                }
                selectedTrayId={cardTrays.has(n.id) ? selectedId : null}
                onSelect={selectCard}
                onMove={locked ? noopMove : c.moveNode}
                onMoveEnd={locked ? noop : c.persist}
                nudge={!locked}
                facts={facts.get(n.id)}
                pressure={usageLevels.get(cardKey(n.kind, n.label))}
                lens={usage.mode}
                alert={failing.has(n.id)}
                onLongPress={
                  n.kind === 'app' && !n.draft ? setQuickId : undefined
                }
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
                {focusMode && focus.id === n.id && opensSheet(n) ? (
                  <InfraCanvasNodeExpand
                    node={n}
                    position={pos}
                    offset={underCard(n)}
                    facts={facts.get(n.id)}
                    actions={nodeActions?.(n)}
                    onOpen={() => {
                      openedId.current = n.id
                      onOpenResource?.(n)
                    }}
                  />
                ) : null}
                {focusMode && popoverId === n.id && !opensSheet(n) ? (
                  <InfraCanvasNodePopover
                    node={n}
                    position={pos}
                    facts={facts.get(n.id)}
                    nodes={nodesById}
                    edges={fullGraph.edges}
                    actions={
                      <>
                        {n.kind === 'domain' && popped.has(n.id)
                          ? popAction(n.id, true)
                          : null}
                        {n.kind === 'node' && onOpenResource ? (
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => {
                              openedId.current = n.id
                              onOpenResource(n)
                            }}
                          >
                            {t('focus.open')}
                          </Button>
                        ) : null}
                        {nodeActions?.(n)}
                      </>
                    }
                    onEscape={stepBack}
                  />
                ) : null}
                {stripVisible(deploy) && deploy && !n.draft ? (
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
          {lod === 'dot'
            ? null
            : visibleNodes.flatMap((app) =>
                (sats.docked.get(app.id) ?? []).map((d) => {
                  const pos = dockPositions[d.id]
                  if (!pos) return null
                  return (
                    <Fragment key={d.id}>
                      <InfraCanvasDockedDb
                        node={d}
                        position={pos}
                        health={healthOf(d)}
                        brand={brandOfNode(d, engineByName)}
                        appLabel={app.label}
                        selected={d.id === selectedId}
                        active={activeResource === `${d.kind}:${d.label}`}
                        lod={lod}
                        onSelect={selectCard}
                      />
                      {focusMode && focus.id === d.id && opensSheet(d) ? (
                        <InfraCanvasNodeExpand
                          node={d}
                          position={{
                            x: pos.x,
                            y: pos.y - (NODE_HEIGHT - DOCK_HEIGHT),
                          }}
                          offset={0}
                          facts={facts.get(d.id)}
                          actions={nodeActions?.(d)}
                          onOpen={() => {
                            openedId.current = d.id
                            onOpenResource?.(d)
                          }}
                        />
                      ) : null}
                    </Fragment>
                  )
                }),
              )}
          {focusMode && badgeNode && badgeAt ? (
            <InfraCanvasNodePopover
              node={badgeNode}
              position={badgeAt}
              facts={facts.get(badgeNode.id)}
              nodes={nodesById}
              edges={fullGraph.edges}
              actions={
                <>
                  {popAction(badgeNode.id, false)}
                  {nodeActions?.(badgeNode)}
                </>
              }
              onEscape={stepBack}
            />
          ) : null}
        </div>
      </div>

      {wall ? (
        <InfraCanvasHiddenChip
          floating
          hidden={layerFilter.hiddenIds.length}
          failing={layerFilter.failingIds.length}
          onReveal={layerCtl.reveal}
        />
      ) : null}

      {wall ? (
        <WallStrip
          nodes={graph.nodes}
          onExit={() => {
            if (document.fullscreenElement) void document.exitFullscreen()
            onMapModeChange?.('locked')
          }}
          showExit
          idle={!(awake || isMobile)}
        />
      ) : null}

      {overlay && !wall && hud ? (
        <HudSlot name="top-center">{overlay}</HudSlot>
      ) : overlay && !wall ? (
        <div className="pointer-events-none absolute right-3 top-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center justify-end gap-2 [&>*]:pointer-events-auto">
          {overlay}
        </div>
      ) : null}

      {finding && !wall ? (
        <HudSlot name="bottom-left">
          <Suspense fallback={null}>
            <InfraCanvasFind
              docked={hud !== null}
              nodes={graph.nodes}
              rootRef={containerRef}
              onFly={flyTo}
              onClose={() => setFinding(false)}
              leftRail={leftRail}
            />
          </Suspense>
        </HudSlot>
      ) : null}

      {wall ? null : (
        <HudSlot name="bottom-left">
          <div
            className={cn(
              hud
                ? 'flex max-w-full flex-wrap items-center gap-2'
                : 'absolute bottom-3 left-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-2 max-sm:static max-sm:max-w-none max-sm:shrink-0 max-sm:flex-nowrap max-sm:items-center max-sm:gap-1 max-sm:border-t max-sm:border-border max-sm:bg-card/95 max-sm:px-3 max-sm:pt-2 max-sm:pb-[max(0.5rem,env(safe-area-inset-bottom))]',
              !hud && leftRail && 'md:left-20',
              // Phones: the hint takes its own row above the toolbar.
              hidden > 0 && 'max-sm:flex-wrap',
              // Leave the minimap column free so the bar wraps instead of sliding under it.
              showMap && hidden > 0 && 'lg:max-w-[calc(100%-14rem)]',
              // The left rail shifts the bar right, so reserve its width too.
              leftRail &&
                showMap &&
                hidden > 0 &&
                'lg:max-w-[calc(100%-19rem)]',
            )}
          >
            {hidden > 0 ? (
              // Own full-width row of the wrapping bar, so it sits above the toolbar rows.
              <div className="basis-full">
                <p className="flex w-fit items-center gap-2 rounded-md bg-card px-2 py-1 text-xs text-muted-foreground">
                  {t('toolbar.hidden', { count: hidden })}
                  <Button variant="ghost" size="xs" onClick={refit}>
                    {t('toolbar.fit')}
                  </Button>
                </p>
              </div>
            ) : null}
            <div
              role="group"
              aria-label={t('toolbar.zoomBar')}
              className={cn(FLOAT_BAR, 'max-sm:shrink-0')}
            >
              <Button
                variant="ghost"
                size="icon-sm"
                className="max-sm:hidden max-sm:size-11"
                onClick={() => {
                  c.zoomBy(1 / 1.2)
                  setZoomNote(true)
                }}
                aria-label={t('toolbar.zoomOut')}
              >
                <MinusGlassIcon className="size-4" aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                className="max-sm:hidden min-w-14 tabular-nums max-sm:h-11"
                onClick={() => {
                  c.zoomTo(1)
                  setZoomNote(true)
                }}
                aria-label={t('toolbar.zoomReset')}
                title={t('toolbar.zoomReset')}
              >
                <span>
                  {t('toolbar.zoomPercent', {
                    percent: Math.round(c.view.scale * 100),
                  })}
                </span>
                {/* Announced only after a button press, never on wheel settles. */}
                <span className="sr-only" aria-live="polite">
                  {zoomNote
                    ? t('toolbar.zoomPercent', {
                        percent: Math.round(c.view.scale * 100),
                      })
                    : ''}
                </span>
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                className="max-sm:hidden max-sm:size-11"
                onClick={() => {
                  c.zoomBy(1.2)
                  setZoomNote(true)
                }}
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
                  className="max-sm:hidden max-sm:size-11"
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
              role="group"
              aria-label={t('toolbar.label')}
              className={cn(FLOAT_BAR, 'max-sm:min-w-0 max-sm:flex-1')}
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
                className="max-sm:hidden max-sm:size-11"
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
                className="max-sm:hidden max-sm:size-11"
                aria-pressed={showMap}
                onClick={() => setShowMap((v) => !v)}
                aria-label={t('minimap.toggle')}
                title={t('minimap.toggle')}
              >
                <MapGlassIcon className="size-4" aria-hidden="true" />
              </Button>
              <InfraCanvasLayersMenu
                state={layerCtl.state}
                showEmpty={showEmpty}
                present={layersPresent}
                onToggle={layerCtl.toggleLayer}
                onShowEmpty={layerCtl.setShowEmpty}
                latency={latencyOn(layerCtl.state)}
                onLatency={layerCtl.toggleLatency}
                hidden={layerFilter.hiddenIds.length}
                failing={layerFilter.failingIds.length}
                onReveal={layerCtl.reveal}
                usageMode={usage.mode}
                onUsageMode={usage.setMode}
              />
              {!wall ? (
                <InfraCanvasViewsMenu
                  projectId={projectId}
                  readOnly={mapReadOnly}
                  layers={layerCtl.state}
                  mapMode={mapMode}
                  usageMode={usage.mode}
                  getCamera={c.getView}
                  onApply={applyView}
                />
              ) : null}
              {!wall ? (
                <InfraCanvasHiddenChip
                  hidden={layerFilter.hiddenIds.length}
                  failing={layerFilter.failingIds.length}
                  onReveal={layerCtl.reveal}
                />
              ) : null}
              <Suspense fallback={null}>
                <TopologyExportMenu
                  projectId={projectId}
                  getMapElement={() => containerRef.current}
                />
                <ProjectSaveTemplateDialog projectId={projectId} />
                {wall ? null : (
                  <InfraCanvasTimeline
                    projectId={projectId}
                    nodes={graph.nodes}
                    rootRef={containerRef}
                  />
                )}
              </Suspense>
            </div>
          </div>
        </HudSlot>
      )}

      {/* Nothing to navigate when every card is on screen, and below lg it covers the map. */}
      {showMap && !wall && hidden > 0 ? (
        <HudSlot name="bottom-right">
          <div
            className={cn(
              'overflow-hidden rounded-xl border border-border bg-card/95 p-1 shadow-md max-lg:hidden',
              !hud && 'absolute bottom-3 right-3 z-10',
            )}
          >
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
        </HudSlot>
      ) : null}

      {fullBleed && !wall && !hud ? (
        <p
          className={cn(
            'pointer-events-none absolute top-4 z-0 whitespace-nowrap rounded-full bg-card/80 px-3 py-1 text-xs text-muted-foreground max-2xl:hidden',
            fullscreen || leftRail ? 'left-20' : 'left-3',
          )}
        >
          {t('hint')}
        </p>
      ) : null}

      {selected && !wall && !(focusMode && focus.id === selected.id) ? (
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
          onQueueAction={onQueueAction}
          queuedActions={queuedActions?.(selected)}
        />
      ) : null}
      {quickNode?.kind === 'app' ? (
        <Suspense fallback={null}>
          <CardQuickActions
            app={quickNode.label}
            host={sats.badges.get(quickNode.id)?.[0]?.label}
            open
            onOpenChange={(o) => {
              if (!o) setQuickId(null)
            }}
            onLogs={() => open(quickNode.id, 'logs')}
          />
        </Suspense>
      ) : null}
    </InfraCanvasNodeMenu>
  )
}

export function WallStrip({
  nodes,
  showExit,
  idle = false,
  onExit,
}: {
  nodes: ProjectTopologyNode[]
  showExit: boolean
  // Desktop with no pointer movement: stay visible but quiet.
  idle?: boolean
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
          className={cn(
            'pointer-events-auto shrink-0 transition-opacity max-sm:min-h-11 max-sm:min-w-11',
            idle && 'opacity-60',
          )}
          onClick={onExit}
        >
          {t('wall.exit')}
        </Button>
      ) : null}
    </div>
  )
}
