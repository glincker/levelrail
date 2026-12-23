import { memo, useEffect, useRef, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  type CanvasHealth,
  type CanvasPositions,
  type Point,
  type Rect,
  type Viewport,
  visibleWorldRect,
  NODE_HEIGHT,
  NODE_WIDTH,
} from '../../lib/infraCanvasLayout'
import { cn } from '@/lib/utils'

const W = 176
const H = 112
const PAD = 40

const FILL: Record<CanvasHealth, string> = {
  healthy: 'fill-foreground/35',
  deploying: 'fill-primary/60',
  failed: 'fill-destructive',
  idle: 'fill-foreground/20',
  asleep: 'fill-foreground/20',
}

// Overview of every node plus the on screen window; click or drag to move there.
function InfraCanvasMinimapBase({
  nodes,
  positions,
  health,
  viewRect,
  size,
  watchView,
  onCenter,
}: {
  nodes: ProjectTopologyNode[]
  positions: CanvasPositions
  health: (n: ProjectTopologyNode) => CanvasHealth
  viewRect: Rect
  size: { width: number; height: number }
  watchView: (fn: (v: Viewport) => void) => () => void
  onCenter: (world: Point) => void
}) {
  const { t } = useTranslation('infraCanvas')
  const rectRef = useRef<SVGRectElement>(null)
  const frame = useRef(0)
  const latest = useRef<Point | null>(null)
  // Read once on pointer down so drag moves never force layout.
  const svgRect = useRef<DOMRect | null>(null)
  // Drag moves are coalesced to one camera commit per animation frame.
  const center = (world: Point, now = false) => {
    latest.current = world
    if (now) {
      cancelAnimationFrame(frame.current)
      frame.current = 0
      onCenter(world)
      return
    }
    if (frame.current) return
    frame.current = requestAnimationFrame(() => {
      frame.current = 0
      if (latest.current) onCenter(latest.current)
    })
  }
  useEffect(() => () => cancelAnimationFrame(frame.current), [])
  // A pan only moves the layer, so the window rect is written here per frame.
  useEffect(
    () =>
      watchView((v) => {
        const el = rectRef.current
        if (!el || v.scale <= 0) return
        const r = visibleWorldRect(v, size, 0)
        el.setAttribute('x', String(r.x))
        el.setAttribute('y', String(r.y))
        el.setAttribute('width', String(r.width))
        el.setAttribute('height', String(r.height))
      }),
    [watchView, size],
  )
  const placed = nodes.flatMap((n) => {
    const p = positions[n.id]
    return p ? [p] : []
  })
  if (placed.length === 0) return null
  // Bounds include the screen window, so its edges never hide off the map.
  const minX = Math.min(viewRect.x, ...placed.map((p) => p.x)) - PAD
  const minY = Math.min(viewRect.y, ...placed.map((p) => p.y)) - PAD
  const maxX =
    Math.max(
      viewRect.x + viewRect.width,
      ...placed.map((p) => p.x + NODE_WIDTH),
    ) + PAD
  const maxY =
    Math.max(
      viewRect.y + viewRect.height,
      ...placed.map((p) => p.y + NODE_HEIGHT),
    ) + PAD
  const scale = Math.min(W / (maxX - minX), H / (maxY - minY))
  // Letterbox offset keeps the layout centred in the panel.
  const offX = (W - (maxX - minX) * scale) / 2
  const offY = (H - (maxY - minY) * scale) / 2
  const toWorld = (e: PointerEvent<SVGSVGElement>): Point => {
    const r = svgRect.current ?? e.currentTarget.getBoundingClientRect()
    return {
      x: minX + (e.clientX - r.left - offX) / scale,
      y: minY + (e.clientY - r.top - offY) / scale,
    }
  }
  return (
    <svg
      role="img"
      aria-label={t('minimap.label')}
      width={W}
      height={H}
      viewBox={`0 0 ${W} ${H}`}
      className="block cursor-pointer touch-none overflow-hidden"
      onPointerDown={(e) => {
        e.stopPropagation()
        e.currentTarget.setPointerCapture(e.pointerId)
        svgRect.current = e.currentTarget.getBoundingClientRect()
        center(toWorld(e), true)
      }}
      onPointerMove={(e) => {
        if (e.buttons === 1) center(toWorld(e))
      }}
      onPointerUp={(e) => {
        center(toWorld(e), true)
        svgRect.current = null
      }}
    >
      <g
        transform={`translate(${offX} ${offY}) scale(${scale}) translate(${-minX} ${-minY})`}
      >
        {nodes.map((n) => {
          const p = positions[n.id]
          if (!p) return null
          return (
            <rect
              key={n.id}
              x={p.x}
              y={p.y}
              width={NODE_WIDTH}
              height={NODE_HEIGHT}
              rx={10}
              className={FILL[health(n)]}
            />
          )
        })}
        <rect
          ref={rectRef}
          x={viewRect.x}
          y={viewRect.y}
          width={viewRect.width}
          height={viewRect.height}
          rx={10}
          vectorEffect="non-scaling-stroke"
          strokeWidth={1.5}
          className={cn('fill-primary/10 stroke-primary')}
        />
      </g>
    </svg>
  )
}

export const InfraCanvasMinimap = memo(InfraCanvasMinimapBase)

// ref: be82e4901fb7
