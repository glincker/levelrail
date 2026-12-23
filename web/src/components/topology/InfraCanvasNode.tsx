import { lazy, memo, Suspense, useRef } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleXGlassIcon,
  MoonGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import type { BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import { useLongPress } from '@/hooks/useLongPress'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import { TONE } from '@/components/kit/tone'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  type CanvasHealth,
  type CanvasLod,
  type Point,
  NODE_HEIGHT,
  NODE_WIDTH,
} from '../../lib/infraCanvasLayout'
import { HEALTH_DOT, HEALTH_TEXT } from '../../lib/infraCanvasTone'
import { middleEllipsis } from './nodeLabel'
import { NodeGlyph } from './InfraCanvasGlyph'
import { NodeFactsLine } from './InfraCanvasNodeFacts'
import { topologyStatus, type CanvasNodeFacts } from '../../lib/canvasNodeFacts'
import type { SatelliteMode } from '../../lib/canvasSatellites'
import { InfraCanvasBadges } from './InfraCanvasBadges'
import { InfraCanvasHostPressure } from './InfraCanvasHostPressure'
import { InfraCanvasAlertBadge } from './InfraCanvasAlertBadge'
import { InfraCanvasBackupBadge } from './InfraCanvasBackupBadge'
import {
  LEVEL_TONE,
  usageLevelKey,
  type UsageLevel,
  type UsageMode,
} from './useUsageLayer'
import { ClipReveal } from '@/components/ui/ClipReveal'

const InfraCanvasIncident = lazy(() => import('./InfraCanvasIncident'))

// Shape and icon carry the kind too, so it never relies on color alone.
const KIND_CLASS: Partial<Record<ProjectTopologyNode['kind'], string>> = {
  node: 'border-dashed bg-muted/40',
}

// Zoomed far out a card is a plain status rect: nothing readable to paint.
const DOT_CLASS: Record<CanvasHealth, string> = {
  healthy: TONE.success.solid,
  deploying: TONE.warning.solid,
  failed: TONE.danger.solid,
  idle: TONE.neutral.solid,
  asleep: TONE.neutral.solid,
}

// Past this length the kind chip yields its room to the name; glyph and title still carry it.
const KIND_CHIP_MAX = Number(import.meta.env.VITE_CANVAS_KIND_CHIP_MAX ?? 10)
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
  lod?: CanvasLod
  tray?: ProjectTopologyNode[]
  selected: boolean
  // Its resource sheet is open: ringed in the accent tone, apart from plain selection.
  active?: boolean
  // Lifted above the focus scrim: larger shadow, ring and a slight scale.
  focused?: boolean
  // Most cards fail: outline in a quieter tone so the map still reads.
  quietAlert?: boolean
  selectedTrayId?: string | null
  onSelect: (id: string) => void
  onMove: (id: string, to: Point) => void
  onMoveEnd: () => void
  facts?: CanvasNodeFacts
  // On a failing path: a failed node or a domain that routes to one.
  alert?: boolean
  // Dropping this card on another node (a domain onto an app).
  onDropOn?: (id: string, targetId: string, at: Point) => void
  // Domains drawn as badges on this app card, and how much of them to show.
  badges?: ProjectTopologyNode[]
  badgeMode?: SatelliteMode
  activeBadgeId?: string | null
  badgePort?: (domainId: string) => number | undefined
  onBadgeOpen?: (domainId: string) => void
  // Arrow keys nudge the card only while the map is editable; otherwise they pan the map.
  nudge?: boolean
  // Map lens tint and which lens set it, so the label can name the reason.
  pressure?: UsageLevel
  lens?: UsageMode
  // Touch long press: opens the quick action sheet for this card.
  onLongPress?: (id: string) => void
}

function InfraCanvasNodeBase({
  node,
  position,
  health,
  brand,
  scale,
  lod = 'full',
  tray,
  selected,
  active = false,
  focused = false,
  quietAlert = false,
  selectedTrayId,
  onSelect,
  onMove,
  onMoveEnd,
  facts,
  alert = false,
  onDropOn,
  badges,
  badgeMode = 'hidden',
  activeBadgeId = null,
  badgePort,
  onBadgeOpen,
  nudge = true,
  pressure,
  lens,
  onLongPress,
}: Props) {
  const { t } = useTranslation(['infraCanvas', 'canvas'])
  const drag = useRef<{
    px: number
    py: number
    ox: number
    oy: number
    moved: boolean
  } | null>(null)
  const press = useLongPress(() => {
    // The press won: stop the drag so releasing does not move or select the card.
    drag.current = null
    onLongPress?.(node.id)
  }, onLongPress !== undefined)
  const hasStatus =
    node.kind === 'app' || node.kind === 'database' || node.draft
  const topoStatusLine = hasStatus
    ? null
    : topologyStatus(node.kind, node.facts, t)
  const healthLabel = node.removed
    ? t('canvas:removed.status')
    : node.ghost
      ? t('status.ghost')
      : node.draft
        ? t('status.draft')
        : t(`status.${health}`)

  const onPointerDown = (e: PointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0) return
    e.stopPropagation()
    e.currentTarget.setPointerCapture(e.pointerId)
    press.handlers.onPointerDown(e)
    drag.current = {
      px: e.clientX,
      py: e.clientY,
      ox: position.x,
      oy: position.y,
      moved: false,
    }
  }

  const onPointerMove = (e: PointerEvent<HTMLButtonElement>) => {
    press.handlers.onPointerMove(e)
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
    const longPressed = press.consumeFired()
    press.handlers.onPointerUp()
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId)
    }
    if (d?.moved) {
      onMoveEnd()
      const target = onDropOn
        ? document
            .elementsFromPoint(e.clientX, e.clientY)
            .map((el) =>
              el.closest('[data-node-id]')?.getAttribute('data-node-id'),
            )
            .find((id) => id && id !== node.id)
        : undefined
      if (target) onDropOn?.(node.id, target, { x: e.clientX, y: e.clientY })
    } else if (!longPressed) onSelect(node.id)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    const step = e.shiftKey ? NUDGE_FAST : NUDGE
    const delta: Record<string, Point> = {
      ArrowLeft: { x: -step, y: 0 },
      ArrowRight: { x: step, y: 0 },
      ArrowUp: { x: 0, y: -step },
      ArrowDown: { x: 0, y: step },
    }
    const d = nudge ? delta[e.key] : undefined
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
      <div
        role="group"
        aria-label={`${t(`kind.${node.kind}`)} ${node.label}`}
        // World coordinates are dynamic per node, so a transform is the one
        // thing Tailwind classes cannot express.
        style={{
          width: NODE_WIDTH,
          height: NODE_HEIGHT,
          transform: `translate3d(${position.x}px, ${position.y}px, 0)`,
        }}
        className={cn('absolute left-0 top-0', focused && 'z-20')}
      >
        <button
          type="button"
          data-node-id={node.id}
          title={node.label}
          aria-label={`${t(`kind.${node.kind}`)} ${node.label}, ${healthLabel}${pressure ? `, ${t(usageLevelKey(lens, pressure))}` : ''}`}
          aria-pressed={selected}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={press.handlers.onPointerCancel}
          onContextMenu={press.handlers.onContextMenu}
          onKeyDown={onKeyDown}
          className={cn(
            'relative flex size-full touch-none cursor-grab select-none items-center gap-2.5 rounded-lg border bg-card px-3 text-left text-sm active:cursor-grabbing',
            'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background',
            selected
              ? 'border-ring ring-1 ring-ring'
              : 'border-border hover:border-muted-foreground/60',
            active &&
              !selected &&
              cn(TONE.accent.border, 'ring-2 ring-tone-accent-border'),
            pressure && [
              TONE[LEVEL_TONE[pressure]].soft,
              TONE[LEVEL_TONE[pressure]].border,
            ],
            node.draft && 'border-dashed',
            node.ghost && 'opacity-70',
            node.removed && [
              'border-dashed',
              TONE.warning.border,
              TONE.warning.soft,
            ],
            (alert || health === 'failed') &&
              !node.draft &&
              !node.removed &&
              (quietAlert
                ? 'border-destructive/40'
                : 'border-destructive ring-1 ring-destructive/40'),
            focused &&
              'shadow-2xl ring-2 ring-ring motion-safe:scale-105 motion-safe:transition-transform',
            KIND_CLASS[node.kind],
            lod === 'dot' && DOT_CLASS[health],
          )}
        >
          {lod === 'dot' ? (
            health === 'failed' ? (
              <CircleXGlassIcon
                className="mx-auto size-6 text-background"
                aria-hidden="true"
              />
            ) : null
          ) : (
            <>
              <NodeGlyph kind={node.kind} brand={brand} />
              <span className="min-w-0 flex-1">
                <span className="flex min-w-0 items-center gap-1.5">
                  <span
                    className={cn(
                      'truncate font-medium text-foreground',
                      node.removed && 'line-through',
                    )}
                  >
                    <ClipReveal text={node.label} />
                    {middleEllipsis(node.label)}
                  </span>
                  {node.label.length <= KIND_CHIP_MAX && lod === 'full' ? (
                    <span className="shrink-0 rounded border border-border px-1 text-xs text-muted-foreground">
                      {t(`kind.${node.kind}`)}
                    </span>
                  ) : null}
                </span>
                {lod === 'full' ? (
                  <span className="block truncate text-xs text-muted-foreground">
                    {node.removed ? (
                      <span className={TONE.warning.text}>{healthLabel}</span>
                    ) : hasStatus ? (
                      <span className={HEALTH_TEXT[health]}>{healthLabel}</span>
                    ) : topoStatusLine ? (
                      <span className={TONE[topoStatusLine.tone].text}>
                        {topoStatusLine.text}
                      </span>
                    ) : null}
                  </span>
                ) : null}
                {(facts || node.facts) && lod === 'full' ? (
                  // Facts wrap to a second line instead of cutting off mid word.
                  <span className="block [&_.truncate]:line-clamp-2 [&_.truncate]:whitespace-normal">
                    <NodeFactsLine
                      kind={node.kind}
                      facts={facts ?? {}}
                      topo={node.facts}
                    />
                  </span>
                ) : null}
              </span>
              {health === 'asleep' ? (
                <span
                  className={cn('shrink-0', TONE.info.text)}
                  role="img"
                  aria-label={healthLabel}
                >
                  <MoonGlassIcon className="size-4" aria-hidden="true" />
                </span>
              ) : node.removed ? (
                <span
                  className={cn(
                    'size-2.5 shrink-0 rounded-full',
                    TONE.warning.solid,
                  )}
                  role="img"
                  aria-label={healthLabel}
                />
              ) : node.kind === 'app' || node.kind === 'database' ? (
                <span
                  className={cn(
                    'size-2.5 shrink-0 rounded-full',
                    HEALTH_DOT[health],
                  )}
                  role="img"
                  aria-label={healthLabel}
                />
              ) : null}
            </>
          )}
        </button>
        <InfraCanvasAlertBadge node={node} lod={lod} />
        {(node.kind === 'app' || node.kind === 'database') &&
        !node.draft &&
        !node.removed ? (
          <Suspense fallback={null}>
            <InfraCanvasIncident
              kind={node.kind}
              name={node.label}
              variant={lod}
            />
          </Suspense>
        ) : null}
        {node.kind === 'node' && lod === 'full' ? (
          <InfraCanvasHostPressure node={node} />
        ) : null}
        {node.kind === 'database' ? (
          <InfraCanvasBackupBadge
            node={node}
            lod={lod}
            className="absolute -top-3 right-2 z-10 bg-card"
          />
        ) : null}
        {badges &&
        badges.length > 0 &&
        badgeMode !== 'hidden' &&
        onBadgeOpen ? (
          <InfraCanvasBadges
            domains={badges}
            mode={badgeMode}
            activeId={activeBadgeId}
            port={badgePort}
            onOpen={onBadgeOpen}
            scale={scale}
            onCard={() => onSelect(node.id)}
          />
        ) : null}
      </div>
      {tray && tray.length > 0 ? (
        <ul
          aria-label={t('tray.label', { name: node.label })}
          style={{
            width: NODE_WIDTH,
            transform: `translate3d(${position.x}px, ${position.y + NODE_HEIGHT + 4}px, 0)`,
          }}
          className="pointer-events-none absolute left-0 top-0 flex flex-nowrap gap-1 overflow-hidden pointer-coarse:overflow-visible"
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
                  'pointer-events-auto relative flex max-w-full items-center gap-1 rounded-md border bg-muted px-1.5 py-0.5 text-xs text-muted-foreground hover:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  COARSE_HIT_Y,
                  v.id === selectedTrayId ? 'border-ring' : 'border-border',
                )}
              >
                <ServerGlassIcon
                  className="size-3 shrink-0"
                  aria-hidden="true"
                />
                <span className="truncate">
                  <ClipReveal text={v.label} />
                  {v.label}
                </span>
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
