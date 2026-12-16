import { Fragment, lazy, Suspense, useMemo, useRef, useState } from 'react'
import type { PointerEvent, ReactNode } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  MinimizeGlassIcon,
  RotateCcwGlassIcon,
  ServerGlassIcon,
  MinusGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import { useDatabases } from '@/queries/databases'
import { useInfraCanvas } from '../../hooks/useInfraCanvas'
import {
  brandOfNode,
  buildCanvasView,
  canvasHeightClass,
  healthOf,
  nodeIntersects,
  NODE_HEIGHT,
  NODE_WIDTH,
  type CanvasPositions,
  type Point,
} from '../../lib/infraCanvasLayout'
import { InfraCanvasConnectHandle } from './InfraCanvasConnectHandle'
import { InfraCanvasEdges } from './InfraCanvasEdges'
import { InfraCanvasNode } from './InfraCanvasNode'
import { InfraCanvasPanel } from './InfraCanvasPanel'
import type { ViewContext } from '../../lib/viewContext'
import { cn } from '@/lib/utils'

const PAN_STEP = 80

export const PALETTE_MIME = 'application/x-levelrail-canvas'

const TopologyExportMenu = lazy(() => import('./TopologyExportMenu'))

export function InfraCanvas({
  projectId,
  graph: fullGraph,
  placements,
  onDropItem,
  onConnectNodes,
  nodeActions,
  initialSelectedId,
  viewContext,
}: {
  projectId: string
  graph: ProjectTopologyGraph
  // Editing hooks, only the Canvas beta passes them.
  placements?: CanvasPositions
  onDropItem?: (item: string, at: Point) => void
  onConnectNodes?: (appId: string, targetId: string) => void
  nodeActions?: (node: ProjectTopologyNode) => ReactNode
  // Opens with this node selected, for links from the dashboard.
  initialSelectedId?: string
  // Lets ?tab= open the matching inspector tab.
  viewContext?: ViewContext
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const containerRef = useRef<HTMLDivElement>(null)
  const [showInfra, setShowInfra] = useState(false)
  const canvasView = useMemo(
    () => buildCanvasView(fullGraph, showInfra),
    [fullGraph, showInfra],
  )
  const graph = canvasView.graph
  const c = useInfraCanvas(projectId, graph, containerRef, placements)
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
  const visibleNodes = useMemo(
    () =>
      graph.nodes.filter((n) => {
        const p = c.positions[n.id]
        return n.id === selectedId || (p && nodeIntersects(p, c.worldRect))
      }),
    [graph.nodes, c.positions, c.worldRect, selectedId],
  )
  const visibleIds = useMemo(
    () => new Set(visibleNodes.map((n) => n.id)),
    [visibleNodes],
  )
  const hidden = graph.nodes.length - visibleNodes.length
  const selected = selectedId ? nodesById.get(selectedId) : undefined

  const onBgDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    pan.current = { x: e.clientX, y: e.clientY }
    setSelectedId(null)
  }
  const onBgMove = (e: PointerEvent<HTMLDivElement>) => {
    const p = pan.current
    if (!p) return
    c.panBy(e.clientX - p.x, e.clientY - p.y)
    pan.current = { x: e.clientX, y: e.clientY }
  }
  const onBgUp = () => {
    pan.current = null
  }

  return (
    <div
      className={cn(
        'relative overflow-hidden rounded-xl border border-border bg-muted/20',
        canvasHeightClass(c.positions, selected !== undefined),
      )}
    >
      <div
        ref={containerRef}
        role="group"
        aria-label={t('canvasLabel', { count: graph.nodes.length })}
        onPointerDown={onBgDown}
        onPointerMove={onBgMove}
        onPointerUp={onBgUp}
        onKeyDown={(e) => {
          if (e.target !== e.currentTarget) return
          if (e.key === 'Escape') setSelectedId(null)
          else if (e.key === 'ArrowLeft') c.panBy(PAN_STEP, 0)
          else if (e.key === 'ArrowRight') c.panBy(-PAN_STEP, 0)
          else if (e.key === 'ArrowUp') c.panBy(0, PAN_STEP)
          else if (e.key === 'ArrowDown') c.panBy(0, -PAN_STEP)
          else if (e.key === '+' || e.key === '=') c.zoomBy(1.2)
          else if (e.key === '-') c.zoomBy(1 / 1.2)
        }}
        tabIndex={0}
        onDragOver={(e) => {
          if (!onDropItem) return
          if (!e.dataTransfer.types.includes(PALETTE_MIME)) return
          e.preventDefault()
          e.dataTransfer.dropEffect = 'copy'
        }}
        onDrop={(e) => {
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
        className="absolute inset-0 touch-none cursor-grab focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:cursor-grabbing"
      >
        <div
          // Compositor-only: one transform on the layer, never per node.
          style={{
            transform: `translate3d(${c.view.x}px, ${c.view.y}px, 0) scale(${c.view.scale})`,
            transformOrigin: '0 0',
          }}
          className="absolute left-0 top-0 will-change-transform"
        >
          <InfraCanvasEdges
            edges={graph.edges}
            positions={c.positions}
            visible={visibleIds}
            highlighted={selectedId}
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
                tray={canvasView.trays.get(n.id)}
                selected={n.id === selectedId}
                selectedTrayId={selectedId}
                onSelect={setSelectedId}
                onMove={c.moveNode}
                onMoveEnd={c.persist}
              />
            )
            return (
              <Fragment key={n.id}>
                {card}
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

      <div
        role="toolbar"
        aria-label={t('toolbar.label')}
        className="absolute bottom-3 left-3 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-1 rounded-lg border border-border bg-card p-1"
      >
        <Button
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          onClick={() => c.zoomBy(1.2)}
          aria-label={t('toolbar.zoomIn')}
        >
          <PlusGlassIcon className="size-5" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          onClick={() => c.zoomBy(1 / 1.2)}
          aria-label={t('toolbar.zoomOut')}
        >
          <MinusGlassIcon className="size-5" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          onClick={c.fit}
          aria-label={t('toolbar.fit')}
        >
          <MinimizeGlassIcon className="size-5" aria-hidden="true" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="max-sm:size-11"
          onClick={c.resetLayout}
          aria-label={t('toolbar.resetLayout')}
        >
          <RotateCcwGlassIcon className="size-5" aria-hidden="true" />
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
        <span
          className="whitespace-nowrap px-2 text-xs text-muted-foreground"
          aria-live="polite"
        >
          {t('toolbar.zoomLevel', { percent: Math.round(c.view.scale * 100) })}
        </span>
      </div>

      {hidden > 0 ? (
        <p className="absolute left-3 top-3 rounded-md bg-card px-2 py-1 text-xs text-muted-foreground">
          {t('toolbar.hidden', { count: hidden })}
        </p>
      ) : null}

      {selected ? (
        <InfraCanvasPanel
          node={selected}
          viewContext={
            selected.id === initialSelectedId ? viewContext : undefined
          }
          health={healthOf(selected)}
          nodes={nodesById}
          edges={fullGraph.edges}
          onClose={() => setSelectedId(null)}
          onSelect={setSelectedId}
          actions={nodeActions?.(selected)}
        />
      ) : null}
    </div>
  )
}
