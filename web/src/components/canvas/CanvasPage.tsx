import { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  FileGlassIcon,
  LayoutGridGlassIcon,
  LayoutTemplateGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { Breadcrumbs } from '../Breadcrumbs'
import { ViewModeSwitch } from '../viewMode/ViewModeSwitch'
import { ProjectViewActions } from '../viewMode/ProjectViewActions'
import { InfraCanvas, PALETTE_MIME } from '../topology/InfraCanvas'
import type { PendingConnect, PendingDomain } from './CanvasFlowConfirm'
import {
  AddAppDialog,
  AddDatabaseDialog,
  CanvasComposeDialog,
  CanvasComposeReview,
  CanvasConnectConfirm,
  CanvasDomainConfirm,
  CanvasOverview,
  CanvasTemplateDialog,
  CanvasTemplateReview,
  ServerZones,
} from './canvasLazy'
import {
  connectEnvVar,
  serviceRefEnvVar,
  suggestHost,
} from '../../lib/canvasFlows'
import { useDatabases } from '@/queries/databases'
import { useIsMobile } from '@/hooks/use-mobile'
import type { CanvasPositions, Point } from '../../lib/infraCanvasLayout'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { CanvasChangeBar } from './CanvasChangeBar'
import { HudSlot } from '../canvasShell/HudSlot'
import { CanvasNodeRemove } from './CanvasNodeRemove'
import { StepUpDialog } from '../env/StepUpDialog'
import { CanvasPalette } from './CanvasPalette'
import { isPaletteItem, type PaletteItem } from './paletteItems'
import { useCanvasReview } from '../../hooks/useCanvasReview'
import { useExperimentalFeatures } from '../../hooks/useExperimental'
import { BETA_FEATURES_PATH, lockedSearch } from '../../lib/experimental'
import {
  addConnection,
  addDomainRoute,
  addServiceRef,
  validateNewName,
  appNodeId,
  databaseNodeId,
  effectiveGraph,
  hasPlanOps,
  queueAppAction,
  queueRemoval,
  removeConnection,
  removeOp,
  suggestName,
  type DraftEngine,
  type DraftOp,
} from '../../lib/canvasDraft'
import {
  clearDraft,
  loadDraft,
  pruneDraft,
  saveDraft,
  type ServerCanvasDraft,
  type StoredDraft,
} from '../../lib/canvasDraftStorage'
import { ApiError } from '../../lib/apiError'
import {
  canvasSelection,
  formatNode,
  NODE_PARAM,
  type ViewContext,
} from '../../lib/viewContext'
import {
  SHEET_PARAM,
  nodeFromSearch,
  sheetTabsFor,
} from '../canvasShell/resourceSheetTabs'
import { useCanvasDraft, useSaveCanvasDraft } from '../../queries/canvasDraft'
import { useLiveProjectTopology } from '../../queries/projectTopology'
import { useProject } from '../../queries/projects'
import { CanvasDraftPanel } from './CanvasDraftPanel'
import { CanvasViewToggle } from './zones/CanvasViewToggle'
import { useCanvasZonesView } from './zones/useCanvasZonesView'
import { CanvasCreateMenu } from './CanvasCreateMenu'
import type { ComposeStaged } from './CanvasCompose'
import { stackNameFrom, withComposeGhosts } from '../../lib/canvasComposeGhosts'
import type { TemplateStaged } from './CanvasTemplate'
import { CanvasMiniSidebar } from './CanvasMiniSidebar'
import { useShellMode } from '../../hooks/useViewMode'
import { useCanvasFullscreen } from '../../hooks/useCanvasFullscreen'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  MAP_MODE_PARAM,
  parseMapParam,
  useMapMode,
  type MapMode,
} from '../../hooks/useMapMode'
import { CanvasRunPills } from '../canvasShell/CanvasRunPills'
import { CanvasReviewDialog } from './CanvasReviewDialog'
import { TruncatedText } from '@/components/ui/TruncatedText'

let opCounter = 0
const nextId = () => `op-${++opCounter}`

// Restored ids must not collide with ids handed out later in this session.
function restoreDraft(
  projectId: string,
  live: ProjectTopologyGraph,
): StoredDraft | null {
  const stored = loadDraft(projectId)
  if (!stored) return null
  const draft = pruneDraft(stored, live)
  for (const op of draft.ops) {
    const n = Number(op.id.replace('op-', ''))
    if (Number.isInteger(n) && n > opCounter) opCounter = n
  }
  return draft.ops.length > 0 ? draft : null
}

interface Adding {
  seq: number
  open: boolean
  item: PaletteItem
  at?: Point
}

const SAVE_DEBOUNCE_MS = Number(
  import.meta.env.VITE_CANVAS_DRAFT_SAVE_MS ?? 800,
)

function bumpCounter(ops: readonly DraftOp[]) {
  for (const op of ops) {
    const n = Number(op.id.replace('op-', ''))
    if (Number.isInteger(n) && n > opCounter) opCounter = n
  }
}

const dbEngine = (item: PaletteItem): DraftEngine =>
  item === 'app' ? 'postgres' : item

export function CanvasPage({
  projectId,
  context = {},
  immersive = false,
}: {
  projectId: string
  context?: ViewContext
  // Canvas shell: the map fills the viewport, with no header or card around it.
  immersive?: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const { data: project } = useProject(projectId)
  const { data: live } = useLiveProjectTopology(projectId)
  const iacOn = useExperimentalFeatures().includes('iac')
  const [restored] = useState(() => restoreDraft(projectId, live))
  const [showRestored, setShowRestored] = useState(restored !== null)
  const [ops, setOps] = useState<DraftOp[]>(restored?.ops ?? [])
  const [note, setNote] = useState(restored?.note ?? '')
  const [adding, setAdding] = useState<Adding>({
    seq: 0,
    open: false,
    item: 'app',
  })
  const [placements, setPlacements] = useState<CanvasPositions>(
    restored?.placements ?? {},
  )
  const isMobile = useIsMobile()
  const [zonesView, setZonesView] = useCanvasZonesView()
  const serverDraft = useCanvasDraft(projectId)
  const saveMut = useSaveCanvasDraft()
  const baseHash = useRef('')
  const synced = useRef<string | null>(null)
  const [conflict, setConflict] = useState(false)
  // A refused save keeps the local copy but must not look saved.
  const [saveError, setSaveError] = useState<string | null>(null)
  const selection = canvasSelection(context)
  const navigate = useNavigate()
  // The sheet host lives in the canvas shell, so classic shell keeps the inspector.
  const sheetMode = useShellMode().mode === 'canvas'
  const [fullscreenPref, setFullscreen] = useCanvasFullscreen()
  const canEdit = useCanDeploy()
  const search = useSearch({ strict: false })
  const rawNode = search[NODE_PARAM]
  const sheetNode =
    typeof rawNode === 'string' && nodeFromSearch(rawNode) ? rawNode : undefined
  const { mode: storedMode, store: storeMapMode } = useMapMode(
    parseMapParam(search[MAP_MODE_PARAM]),
    canEdit,
  )
  // Touch starts locked so a scroll or pinch never moves a node; Edit is opt in per visit.
  const [touchEdit, setTouchEdit] = useState(false)
  const mapMode: MapMode =
    isMobile && storedMode === 'edit' && !touchEdit ? 'locked' : storedMode
  const wall = mapMode === 'wall'
  const locked = mapMode !== 'edit'
  const fullscreen = (fullscreenPref && !immersive) || wall
  const changeMapMode = (next: MapMode) => {
    if (next === 'wall') {
      // Needs the click gesture, so it is requested here and never from the URL.
      void document.documentElement.requestFullscreen?.().catch(() => undefined)
    } else if (isMobile) setTouchEdit(next === 'edit')
    // Leaving wall returns to the saved mode; wall never overwrites the choice.
    else if (!(wall && next === 'locked')) storeMapMode(next)
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({
        ...prev,
        [MAP_MODE_PARAM]: next === 'wall' ? 'wall' : undefined,
      }),
    })
  }

  const [composeOpen, setComposeOpen] = useState(false)
  const composeTriggerRef = useRef<HTMLButtonElement>(null)
  const [composeStaged, setComposeStaged] = useState<ComposeStaged | null>(null)
  const [templateOpen, setTemplateOpen] = useState(false)
  const [templateStaged, setTemplateStaged] = useState<TemplateStaged | null>(
    null,
  )
  const graph = useMemo(
    () =>
      withComposeGhosts(
        withComposeGhosts(
          effectiveGraph(live, ops),
          composeStaged?.preview ?? null,
        ),
        templateStaged?.preview ?? null,
      ),
    [live, ops, composeStaged, templateStaged],
  )
  const openResource = (n: ProjectTopologyNode) => {
    // A domain has no sheet of its own: it opens its app's Domains tab.
    const owner =
      n.kind === 'domain'
        ? graph.edges
            .filter((e) => e.kind === 'routing' && e.from === n.id)
            .map((e) =>
              graph.nodes.find((x) => x.id === e.to && x.kind === 'app'),
            )
            .find((x) => x !== undefined)
        : undefined
    if (n.kind === 'domain' && !owner) return false
    if (
      n.kind !== 'app' &&
      n.kind !== 'database' &&
      n.kind !== 'domain' &&
      n.kind !== 'node'
    )
      return false
    const node =
      n.kind === 'domain' && owner
        ? { kind: 'app' as const, name: owner.label }
        : n.kind === 'node'
          ? { kind: 'server' as const, name: n.id.replace(/^node:/, '') }
          : { kind: n.kind as 'app' | 'database', name: n.label }
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({
        ...prev,
        [NODE_PARAM]: formatNode(node),
        [SHEET_PARAM]: n.kind === 'domain' ? 'domains' : sheetTabsFor(node)[0],
      }),
    })
    return true
  }
  const review = useCanvasReview(projectId, project.name, ops)
  const databases = useDatabases()
  const [pendingConnect, setPendingConnect] = useState<PendingConnect | null>(
    null,
  )
  const [pendingDomain, setPendingDomain] = useState<PendingDomain | null>(null)
  // Apply from the drag confirm queues the op, then opens review once it is in ops.
  const [reviewSoon, setReviewSoon] = useState(false)
  useEffect(() => {
    if (!reviewSoon) return
    // The review reads ops from this render, so it runs after the queue lands.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setReviewSoon(false)
    review.review()
  }, [reviewSoon, ops]) // eslint-disable-line react-hooks/exhaustive-deps

  const draftKey = (o: readonly DraftOp[], p: CanvasPositions, n: string) =>
    JSON.stringify({ ops: o, placements: p, note: n })

  // Takes the server copy as the base; the server wins over the offline cache.
  function adopt(server: ServerCanvasDraft) {
    baseHash.current = server.hash
    const next = pruneDraft(server, live)
    bumpCounter(next.ops)
    setOps(next.ops)
    setPlacements(next.placements)
    setNote(next.note ?? '')
    synced.current = draftKey(next.ops, next.placements, next.note ?? '')
  }

  const serverReady = serverDraft.isSuccess
  useEffect(() => {
    if (!serverReady || synced.current !== null) return
    const server = serverDraft.data
    if (server.hash === '') {
      synced.current = ops.length > 0 ? '' : draftKey(ops, placements, note)
      return
    }
    // Adopting the server copy is the sync this effect exists for.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    adopt(server)
    setShowRestored(server.ops.length > 0)
  }, [serverReady]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    // Local copy first, it is the offline write-behind cache.
    saveDraft(projectId, { ops, placements, ...(note ? { note } : {}) })
    if (synced.current === null) return
    if (draftKey(ops, placements, note) === synced.current) return
    const timer = window.setTimeout(() => {
      saveMut.mutate(
        {
          projectId,
          draft: { ops, placements, note },
          baseHash: baseHash.current || undefined,
        },
        {
          onSuccess: (saved) => {
            baseHash.current = saved.hash
            synced.current = draftKey(ops, placements, note)
            setSaveError(null)
            if (ops.length === 0) setNote('')
          },
          onError: (err) => {
            if (!(err instanceof ApiError) || err.status !== 409) {
              setSaveError(err.message)
              return
            }
            setConflict(true)
            void serverDraft.refetch().then((r) => {
              if (r.data) adopt(r.data)
            })
          },
        },
      )
    }, SAVE_DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [projectId, ops, placements, note]) // eslint-disable-line react-hooks/exhaustive-deps

  function discard() {
    setOps([])
    setPlacements({})
    setNote('')
    setShowRestored(false)
    clearDraft(projectId)
  }

  function startAdd(item: PaletteItem, at?: Point) {
    setAdding((cur) => ({ seq: cur.seq + 1, open: true, item, at }))
  }
  const closeAdd = (open: boolean) => setAdding((cur) => ({ ...cur, open }))
  function place(nodeId: string) {
    const { at } = adding
    if (at) setPlacements((cur) => ({ ...cur, [nodeId]: at }))
    closeAdd(false)
  }
  const connect = (app: string, database: string, envVar: string) =>
    setOps((cur) => addConnection(cur, live, app, database, envVar, nextId()))
  const disconnect = (app: string, database: string) =>
    setOps((cur) => removeConnection(cur, app, database, nextId()))
  const queueNodeRemoval = (node: ProjectTopologyNode) =>
    setOps((cur) => queueRemoval(cur, live, node, nextId))
  const queueQuickAction = (
    node: ProjectTopologyNode,
    action: 'restart' | 'redeploy',
  ) => setOps((cur) => queueAppAction(cur, node, `${action}-app`, nextId()))
  const queuedQuickActions = (node: ProjectTopologyNode) =>
    ops.flatMap((o) =>
      o.type === 'restart-app' && o.app === node.label
        ? ['restart' as const]
        : o.type === 'redeploy-app' && o.app === node.label
          ? ['redeploy' as const]
          : [],
    )
  // Undo drops the remove op, and removeOp takes the disconnects it queued along.
  const undoNodeRemoval = (node: ProjectTopologyNode) =>
    setOps((cur) => {
      const op = cur.find(
        (o) =>
          (o.type === 'remove-app' || o.type === 'remove-database') &&
          o.name === node.label &&
          (o.type === 'remove-app') === (node.kind === 'app'),
      )
      return op ? removeOp(cur, op.id) : cur
    })
  const nodeActions = (node: ProjectTopologyNode) => (
    <CanvasNodeRemove
      node={node}
      onRemove={queueNodeRemoval}
      onUndo={undoNodeRemoval}
      className="max-sm:h-11"
    />
  )
  function connectNodes(appId: string, targetId: string, at: Point) {
    const app = graph.nodes.find((n) => n.id === appId)
    const target = graph.nodes.find((n) => n.id === targetId)
    if (app?.kind !== 'app' || !target || app.removed || target.removed) return
    if (target.kind !== 'app' && target.kind !== 'database') return
    const engine =
      target.engine ??
      databases.data?.find((d) => d.name === target.label)?.engine
    setPendingConnect({
      app: app.label,
      target: target.label,
      kind: target.kind,
      envVar:
        target.kind === 'app'
          ? serviceRefEnvVar(target.label)
          : connectEnvVar(engine),
      at,
    })
  }
  function applyConnect(p: PendingConnect, envVar: string) {
    setOps((cur) =>
      p.kind === 'app'
        ? addServiceRef(cur, live, p.app, p.target, envVar, nextId())
        : addConnection(cur, live, p.app, p.target, envVar, nextId()),
    )
    setPendingConnect(null)
    if (iacOn) setReviewSoon(true)
  }
  function applyDomain(p: PendingDomain, host: string) {
    setOps((cur) => addDomainRoute(cur, p.app, host, p.fromApp, nextId()))
    setPendingDomain(null)
    setReviewSoon(true)
  }
  function routeDomain(appId: string, domainId: string | null, at: Point) {
    const app = graph.nodes.find((n) => n.id === appId)
    if (app?.kind !== 'app' || app.draft || app.removed) return
    const domains = graph.nodes.filter((n) => n.kind === 'domain')
    if (domainId === null) {
      setPendingDomain({
        app: app.label,
        host: suggestHost(
          app.label,
          domains.map((d) => d.label),
        ),
        at,
      })
      return
    }
    const domain = domains.find((d) => d.id === domainId)
    const fromId = graph.edges.find(
      (e) => e.kind === 'routing' && e.from === domainId,
    )?.to
    if (!domain || fromId === appId) return
    const fromApp = graph.nodes.find((n) => n.id === fromId)?.label
    setPendingDomain({ app: app.label, host: domain.label, fromApp, at })
  }

  async function onApply() {
    const result = await review.apply().catch(() => null)
    if (!result) return
    toast.add(
      result.ok
        ? { title: t('toast.applied'), type: 'success' }
        : { title: t('toast.failed'), type: 'error' },
    )
    if (result.ok) discard()
  }

  const palette = (
    <CanvasPalette
      draggable={!isMobile}
      onAdd={startAdd}
      template={{
        suggest: (base) => suggestName(base, graph, 'app'),
        validate: (name) => validateNewName(name, graph, 'app'),
        onAdd: (templateId, name) =>
          setOps((cur) => [
            ...cur,
            { id: nextId(), type: 'add-template', templateId, name },
          ]),
      }}
    />
  )
  const connections = (
    <CanvasDraftPanel
      graph={graph}
      onConnect={connect}
      onDisconnect={disconnect}
    />
  )
  const composeButton = (
    <Button
      ref={composeTriggerRef}
      type="button"
      size="sm"
      variant="outline"
      className="shadow-md max-sm:h-11"
      onClick={() => setComposeOpen(true)}
    >
      <FileGlassIcon className="size-4" aria-hidden="true" />
      {t('compose.open')}
    </Button>
  )
  const templateButton = (
    <Button
      type="button"
      size="sm"
      variant="outline"
      className="shadow-md max-sm:h-11"
      onClick={() => setTemplateOpen(true)}
    >
      <LayoutTemplateGlassIcon className="size-4" aria-hidden="true" />
      {t('template.open')}
    </Button>
  )
  const createMenu = (
    <div className="flex flex-wrap items-center justify-center gap-2">
      {composeButton}
      <CanvasCreateMenu
        palette={palette}
        connections={connections}
        apps={graph.nodes.filter(
          (n) => n.kind === 'app' && !n.draft && !n.removed,
        )}
        onAddDomain={routeDomain}
      />
    </div>
  )

  const viewToggle = (
    <CanvasViewToggle view={zonesView} onChange={setZonesView} />
  )
  const serversView = zonesView === 'servers' && !wall
  const overview = zonesView === 'overview'

  const workspace = (
    <div
      data-canvas-workspace=""
      className={cn(
        'flex min-h-0 flex-col gap-2',
        fullscreen
          ? 'fixed inset-0 z-50 bg-background'
          : immersive
            ? 'h-full'
            : 'h-[calc(100dvh-6.5rem)] min-h-[34rem] max-md:h-[calc(100dvh-9.5rem)] max-md:min-h-0',
      )}
    >
      {wall || ((immersive || isMobile) && !fullscreen) ? null : fullscreen ? (
        <CanvasMiniSidebar onExit={() => setFullscreen(false)} />
      ) : (
        <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <div className="min-w-0 flex-1">
            <Breadcrumbs projectId={projectId} />
            <div className="flex min-w-0 items-center gap-2">
              <TruncatedText
                as="h1"
                text={project.name}
                className="truncate text-lg font-semibold text-foreground"
              />
              <Badge variant="info">{t('beta')}</Badge>
            </div>
          </div>
          <ViewModeSwitch surface="project" />
          <ProjectViewActions
            projectId={projectId}
            projectName={project.name}
          />
        </header>
      )}

      <HudSlot name="notice">
        {iacOn || wall || overview ? null : (
          <Alert>
            <AlertDescription className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="font-medium">{t('iacOff.title')}</span>
              <span className="min-w-0 flex-1">{t('iacOff.description')}</span>
              <Link
                to={BETA_FEATURES_PATH}
                search={lockedSearch('iac', `/projects/${projectId}/canvas`)}
                className={cn(
                  buttonVariants({ variant: 'outline', size: 'sm' }),
                )}
              >
                {t('iacOff.action')}
              </Link>
            </AlertDescription>
          </Alert>
        )}

        {wall || overview ? null : (
          <CanvasChangeBar
            ops={ops}
            canReview={iacOn}
            onRemoveOp={(id) => setOps((cur) => removeOp(cur, id))}
            onDiscard={discard}
            restored={showRestored}
            note={note}
            onNote={setNote}
            onReview={review.review}
          />
        )}
        {conflict ? (
          <p role="status" className="px-1 text-xs text-muted-foreground">
            {t('draft.conflict')}
          </p>
        ) : null}
        {saveError ? (
          <p role="alert" className="px-1 text-xs text-destructive">
            {t('draft.saveFailed', { reason: saveError })}
          </p>
        ) : null}
      </HudSlot>

      {overview ? (
        <Suspense fallback={null}>
          <CanvasOverview
            projectId={projectId}
            nodes={live.nodes}
            wall={wall}
            immersive={immersive}
            toolbar={viewToggle}
            onPresent={() => changeMapMode('wall')}
            onExitPresent={() => changeMapMode('locked')}
            onDrill={setZonesView}
          />
        </Suspense>
      ) : serversView ? (
        <div
          className={cn(
            'min-h-0 flex-1 overflow-hidden',
            !fullscreen && !immersive && 'rounded-2xl border border-border',
          )}
        >
          <Suspense fallback={null}>
            <ServerZones
              nodes={graph.nodes}
              canMove={canEdit && !locked}
              toolbar={viewToggle}
            />
          </Suspense>
        </div>
      ) : graph.nodes.length === 0 ? (
        <div
          className={cn('space-y-4', immersive && 'pt-(--hud-top,0px)')}
          onDragOver={(e) => {
            if (e.dataTransfer.types.includes(PALETTE_MIME)) e.preventDefault()
          }}
          onDrop={(e) => {
            const item = e.dataTransfer.getData(PALETTE_MIME)
            if (!isPaletteItem(item)) return
            e.preventDefault()
            startAdd(item)
          }}
        >
          <HudSlot name="top-center">
            <div className="flex flex-wrap items-center gap-2">
              {viewToggle}
              {isMobile ? null : palette}
              {canEdit && !wall ? composeButton : null}
              {canEdit && !wall ? templateButton : null}
            </div>
          </HudSlot>
          <EmptyState
            icon={<LayoutGridGlassIcon className="size-6" />}
            title={t('empty.title')}
            description={t('empty.description')}
          />
        </div>
      ) : (
        <div
          className={cn(
            'min-h-0 flex-1 overflow-hidden',
            !fullscreen && !immersive && 'rounded-2xl border border-border',
          )}
        >
          <InfraCanvas
            fullBleed
            fullscreen={fullscreen}
            onFullscreenChange={wall || immersive ? undefined : setFullscreen}
            leftRail={immersive}
            dockOpen={sheetMode && sheetNode !== undefined}
            activeResource={sheetMode ? sheetNode : undefined}
            mapMode={mapMode}
            mapReadOnly={!canEdit}
            onMapModeChange={changeMapMode}
            overlay={
              wall ? undefined : (
                <>
                  {viewToggle}
                  {locked && !(immersive && isMobile && canEdit)
                    ? null
                    : createMenu}
                  {immersive ? <CanvasRunPills projectId={projectId} /> : null}
                </>
              )
            }
            projectId={projectId}
            graph={graph}
            placements={placements}
            onDropItem={
              locked
                ? undefined
                : (item, at) => {
                    if (isPaletteItem(item)) startAdd(item, at)
                  }
            }
            onConnectNodes={locked ? undefined : connectNodes}
            onRouteDomain={locked ? undefined : routeDomain}
            nodeActions={locked ? undefined : nodeActions}
            onQueueAction={locked ? undefined : queueQuickAction}
            queuedActions={queuedQuickActions}
            initialSelectedId={sheetMode ? undefined : selection?.nodeId}
            viewContext={context}
            onOpenResource={sheetMode ? openResource : undefined}
          />
        </div>
      )}

      {isMobile &&
      !immersive &&
      !wall &&
      !fullscreen &&
      canEdit &&
      !serversView &&
      !overview ? (
        <div className="flex shrink-0 flex-wrap items-center justify-center gap-2">
          {createMenu}
          <CanvasRunPills projectId={projectId} />
        </div>
      ) : null}

      {composeStaged ? (
        <Suspense fallback={null}>
          <CanvasComposeReview
            key={composeStaged.name}
            staged={composeStaged}
            projectId={projectId}
            onClose={() => {
              setComposeStaged(null)
              // The review unmounts with focus inside it, so hand focus back.
              requestAnimationFrame(() => composeTriggerRef.current?.focus())
            }}
          />
        </Suspense>
      ) : null}
      {templateStaged ? (
        <Suspense fallback={null}>
          <CanvasTemplateReview
            key={templateStaged.template.id}
            staged={templateStaged}
            projectId={projectId}
            onClose={() => setTemplateStaged(null)}
          />
        </Suspense>
      ) : null}
      {templateOpen ? (
        <Suspense fallback={null}>
          <CanvasTemplateDialog
            onOpenChange={setTemplateOpen}
            onStaged={setTemplateStaged}
          />
        </Suspense>
      ) : null}
      {composeOpen ? (
        <Suspense fallback={null}>
          <CanvasComposeDialog
            key={`compose-${project.name}`}
            open
            onOpenChange={setComposeOpen}
            defaultName={stackNameFrom(project.name)}
            onStaged={setComposeStaged}
          />
        </Suspense>
      ) : null}
      {adding.seq > 0 ? (
        <Suspense fallback={null}>
          <AddAppDialog
            key={`app-${adding.item === 'app' ? adding.seq : 0}`}
            open={adding.open && adding.item === 'app'}
            initialName={suggestName('app', graph, 'app')}
            graph={graph}
            onOpenChange={closeAdd}
            onAdd={(name, image, port) => {
              setOps((cur) => [
                ...cur,
                { id: nextId(), type: 'add-app', name, image, port },
              ])
              place(appNodeId(name))
            }}
          />
          <AddDatabaseDialog
            key={`db-${adding.item === 'app' ? 0 : adding.seq}`}
            open={adding.open && adding.item !== 'app'}
            initialName={suggestName(dbEngine(adding.item), graph, 'database')}
            initialEngine={dbEngine(adding.item)}
            graph={graph}
            onOpenChange={closeAdd}
            onAdd={(name, engine, version) => {
              setOps((cur) => [
                ...cur,
                { id: nextId(), type: 'add-database', name, engine, version },
              ])
              place(databaseNodeId(name))
            }}
          />
        </Suspense>
      ) : null}
      {pendingConnect ? (
        <Suspense fallback={null}>
          <CanvasConnectConfirm
            key={`${pendingConnect.app}>${pendingConnect.target}`}
            pending={pendingConnect}
            canApply={iacOn}
            onApply={(envVar) => applyConnect(pendingConnect, envVar)}
            onClose={() => setPendingConnect(null)}
          />
        </Suspense>
      ) : null}
      {pendingDomain ? (
        <Suspense fallback={null}>
          <CanvasDomainConfirm
            key={`${pendingDomain.app}>${pendingDomain.host}`}
            pending={pendingDomain}
            canQueue={iacOn}
            onQueue={(host) => applyDomain(pendingDomain, host)}
            onClose={() => setPendingDomain(null)}
          />
        </Suspense>
      ) : null}
      <CanvasReviewDialog
        open={review.open}
        hasServerPlan={hasPlanOps(ops)}
        plan={review.plan}
        planning={review.planning}
        planError={review.planError}
        applyError={review.applyError}
        guardError={review.guardError}
        removals={review.removals}
        applying={review.applying}
        outcome={review.outcome}
        resolved={review.resolved}
        lookupsLoading={review.lookupsLoading}
        onClose={review.close}
        onRetry={review.review}
        onApply={() => void onApply()}
      />
      <StepUpDialog
        scope={review.stepUp.scope}
        onVerified={() => void review.stepUp.onVerified()}
        onCancel={review.stepUp.cancel}
      />
    </div>
  )
  // Portaled so it sits above the app shell, which has its own stacking.
  return fullscreen ? createPortal(workspace, document.body) : workspace
}
