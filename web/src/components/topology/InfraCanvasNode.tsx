import { memo, useRef } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CpuGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  MoonGlassIcon,
  ServerGlassIcon,
  SplitGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  type CanvasHealth,
  type Point,
  NODE_HEIGHT,
  NODE_WIDTH,
} from '../../lib/infraCanvasLayout'

const KIND_ICON = {
  app: LayersGlassIcon,
  database: DatabaseGlassIcon,
  volume: ServerGlassIcon,
  domain: GlobeGlassIcon,
  load_balancer: SplitGlassIcon,
  node: CpuGlassIcon,
} as const

// Shape and icon carry the kind too, so it never relies on color alone.
const KIND_CLASS: Partial<Record<ProjectTopologyNode['kind'], string>> = {
  load_balancer: 'border-l-4 border-l-ring',
  node: 'border-dashed bg-muted/40',
}

const HEALTH_DOT: Record<CanvasHealth, string> = {
  healthy: 'bg-green-500 dark:bg-green-400',
  deploying: 'bg-amber-500 motion-safe:animate-pulse',
  failed: 'bg-destructive',
  idle: 'bg-muted-foreground/40',
  asleep: '',
}

const HEALTH_TEXT: Record<CanvasHealth, string> = {
  healthy: 'text-green-600 dark:text-green-400',
  deploying: 'text-amber-600 dark:text-amber-400',
  failed: 'text-destructive',
  idle: 'text-muted-foreground',
  asleep: 'text-muted-foreground',
}

const NUDGE = 16
const NUDGE_FAST = 64
const DRAG_THRESHOLD = 3
const TRAY_MAX = 2

interface Props {
  node: ProjectTopologyNode
  position: Point
  health: CanvasHealth
  brand?: BrandIconName | null
  scale: number
  tray?: ProjectTopologyNode[]
  selected: boolean
  selectedTrayId?: string | null
  onSelect: (id: string) => void
  onMove: (id: string, to: Point) => void
  onMoveEnd: () => void
}

function InfraCanvasNodeBase({
  node,
  position,
  health,
  brand,
  scale,
  tray,
  selected,
  selectedTrayId,
  onSelect,
  onMove,
  onMoveEnd,
}: Props) {
  const { t } = useTranslation('infraCanvas')
  const drag = useRef<{
    px: number
    py: number
    ox: number
    oy: number
    moved: boolean
  } | null>(null)
  const Icon = KIND_ICON[node.kind]
  const hasStatus =
    node.kind === 'app' || node.kind === 'database' || node.draft
  const healthLabel = node.draft ? t('status.draft') : t(`status.${health}`)

  const onPointerDown = (e: PointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0) return
    e.stopPropagation()
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = {
      px: e.clientX,
      py: e.clientY,
      ox: position.x,
      oy: position.y,
      moved: false,
    }
  }

  const onPointerMove = (e: PointerEvent<HTMLButtonElement>) => {
    const d = drag.current
    if (!d) return
    const dx = e.clientX - d.px
    const dy = e.clientY - d.py
    if (!d.moved && Math.hypot(dx, dy) < DRAG_THRESHOLD) return
    d.moved = true
    onMove(node.id, { x: d.ox + dx / scale, y: d.oy + dy / scale })
  }

  const onPointerUp = (e: PointerEvent<HTMLButtonElement>) => {
    const d = drag.current
    drag.current = null
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId)
    }
    if (d?.moved) onMoveEnd()
    else onSelect(node.id)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    const step = e.shiftKey ? NUDGE_FAST : NUDGE
    const delta: Record<string, Point> = {
      ArrowLeft: { x: -step, y: 0 },
      ArrowRight: { x: step, y: 0 },
      ArrowUp: { x: 0, y: -step },
      ArrowDown: { x: 0, y: step },
    }
    const d = delta[e.key]
    if (d) {
      e.preventDefault()
      onMove(node.id, { x: position.x + d.x, y: position.y + d.y })
      onMoveEnd()
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      onSelect(node.id)
    }
  }

  return (
    <>
      <button
        type="button"
        data-node-id={node.id}
        aria-label={`${t(`kind.${node.kind}`)} ${node.label}, ${healthLabel}`}
        aria-pressed={selected}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onKeyDown={onKeyDown}
        // World coordinates are dynamic per node, so a transform is the one
        // thing Tailwind classes cannot express.
        style={{
          width: NODE_WIDTH,
          height: NODE_HEIGHT,
          transform: `translate3d(${position.x}px, ${position.y}px, 0)`,
        }}
        className={cn(
          'absolute left-0 top-0 flex touch-none cursor-grab select-none items-center gap-2 rounded-lg border bg-card px-3 text-left text-sm active:cursor-grabbing',
          'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          selected ? 'border-ring' : 'border-border hover:border-ring',
          node.draft && 'border-dashed',
          health === 'failed' &&
            !node.draft &&
            'border-destructive ring-1 ring-destructive/40',
          KIND_CLASS[node.kind],
        )}
      >
        {brand ? (
          <BrandIcon name={brand} className="size-5 shrink-0" />
        ) : (
          <Icon
            className="size-5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
        )}
        <span className="min-w-0 flex-1">
          <span className="block truncate font-medium text-foreground">
            {node.label}
          </span>
          <span className="block truncate text-xs text-muted-foreground">
            {hasStatus ? (
              <span className={HEALTH_TEXT[health]}>{healthLabel}</span>
            ) : (
              t(`kind.${node.kind}`)
            )}
          </span>
        </span>
        {health === 'asleep' ? (
          <span
            className={cn('shrink-0', TONE.info.text)}
            role="img"
            aria-label={healthLabel}
          >
            <MoonGlassIcon className="size-4" aria-hidden="true" />
          </span>
        ) : node.kind === 'app' || node.kind === 'database' ? (
          <span
            className={cn('size-2.5 shrink-0 rounded-full', HEALTH_DOT[health])}
            role="img"
            aria-label={healthLabel}
          />
        ) : null}
      </button>
      {tray && tray.length > 0 ? (
        <ul
          aria-label={t('tray.label', { name: node.label })}
          style={{
            width: NODE_WIDTH,
            transform: `translate3d(${position.x}px, ${position.y + NODE_HEIGHT + 4}px, 0)`,
          }}
          className="pointer-events-none absolute left-0 top-0 flex flex-nowrap gap-1 overflow-hidden"
        >
          {tray.slice(0, TRAY_MAX).map((v) => (
            <li key={v.id} className="min-w-0 max-w-full">
              <button
                type="button"
                aria-label={`${t('kind.volume')} ${v.label}`}
                aria-pressed={v.id === selectedTrayId}
                onPointerDown={(e) => e.stopPropagation()}
                onClick={() => onSelect(v.id)}
                className={cn(
                  'pointer-events-auto flex max-w-full items-center gap-1 rounded-md border bg-muted px-1.5 py-0.5 text-xs text-muted-foreground hover:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  v.id === selectedTrayId ? 'border-ring' : 'border-border',
                )}
              >
                <ServerGlassIcon
                  className="size-3 shrink-0"
                  aria-hidden="true"
                />
                <span className="truncate">{v.label}</span>
              </button>
            </li>
          ))}
          {tray.length > TRAY_MAX ? (
            <li className="px-1 text-xs text-muted-foreground">
              {t('tray.more', { count: tray.length - TRAY_MAX })}
            </li>
          ) : null}
        </ul>
      ) : null}
    </>
  )
}

export const InfraCanvasNode = memo(InfraCanvasNodeBase)
export { NODE_HEIGHT }
