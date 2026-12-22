import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import type { BrandIconName } from '@/components/BrandIcon'
import { InfraCanvasBackupBadge } from './InfraCanvasBackupBadge'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  DOCK_HEIGHT,
  DOCK_INSET,
  NODE_WIDTH,
  type CanvasHealth,
  type CanvasLod,
  type Point,
} from '../../lib/infraCanvasLayout'
import { HEALTH_DOT } from '../../lib/infraCanvasTone'
import { middleEllipsis } from './nodeLabel'
import { NodeGlyph } from './InfraCanvasGlyph'
import { ClipReveal } from '@/components/ui/ClipReveal'

// A database used by one app, attached under its card. It stays its own node:
// click opens it exactly like a database card.
function InfraCanvasDockedDbBase({
  node,
  position,
  health,
  brand,
  appLabel,
  selected,
  active,
  lod = 'full',
  onSelect,
}: {
  node: ProjectTopologyNode
  position: Point
  health: CanvasHealth
  brand?: BrandIconName | null
  appLabel: string
  selected: boolean
  active: boolean
  lod?: CanvasLod
  onSelect: (id: string) => void
}) {
  const { t } = useTranslation('infraCanvas')
  const healthLabel = t(`status.${health}`)
  return (
    <>
      <button
        type="button"
        data-node-id={node.id}
        title={node.label}
        aria-label={t('dock.label', {
          name: node.label,
          app: appLabel,
          status: healthLabel,
        })}
        aria-pressed={selected}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={() => onSelect(node.id)}
        style={{
          width: NODE_WIDTH - DOCK_INSET * 2,
          height: DOCK_HEIGHT,
          transform: `translate3d(${position.x}px, ${position.y}px, 0)`,
        }}
        className={cn(
          COARSE_HIT_Y,
          'absolute left-0 top-0 flex items-center gap-2 rounded-md border bg-card px-2 text-left text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          selected || active
            ? 'border-ring ring-1 ring-ring'
            : 'border-border hover:border-muted-foreground/60',
        )}
      >
        <span
          aria-hidden="true"
          className="absolute -top-2 left-1/2 h-2 w-px bg-border"
        />
        <span className="[&_svg]:size-4">
          <NodeGlyph kind="database" brand={brand} />
        </span>
        <span className="min-w-0 flex-1 truncate font-medium text-foreground">
          <ClipReveal text={middleEllipsis(node.label)} />
          {middleEllipsis(node.label)}
        </span>
        <span
          className={cn('size-2 shrink-0 rounded-full', HEALTH_DOT[health])}
          role="img"
          aria-label={healthLabel}
        />
      </button>
      <span
        style={{
          width: NODE_WIDTH - DOCK_INSET * 2,
          height: DOCK_HEIGHT,
          transform: `translate3d(${position.x}px, ${position.y}px, 0)`,
        }}
        className="pointer-events-none absolute left-0 top-0 flex items-center justify-end pr-6"
      >
        <InfraCanvasBackupBadge
          node={node}
          lod={lod}
          className="pointer-events-auto"
        />
      </span>
    </>
  )
}

export const InfraCanvasDockedDb = memo(InfraCanvasDockedDbBase)

// ref: 0f34cc7d7266
