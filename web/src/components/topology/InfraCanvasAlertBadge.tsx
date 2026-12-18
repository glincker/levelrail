import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import type { CanvasLod } from '../../lib/infraCanvasLayout'
import { useFiringAlertCounts } from '../../hooks/useFiringAlertCounts'
import type { ProjectTopologyNode } from '../../types/projectTopology'

interface Props {
  node: ProjectTopologyNode
  lod: CanvasLod
}

// Counter scaled by the canvas zoom so the dot is 10 screen px at any zoom (zoom 0.33 included);
// smaller is too tiny to see or hit. Literal class so Tailwind can generate it.
const COMPACT_DOT_SIZE = 'size-[calc(10px/var(--canvas-scale,1))]'

// Click opens the inbox filtered to this resource, so the fire lands on the fire.
export function InfraCanvasAlertBadge({ node, lod }: Props) {
  const { t } = useTranslation('infraCanvas')
  const counts = useFiringAlertCounts()
  // The inbox keys apps by bare name but databases as "database:<name>".
  const count =
    node.kind === 'app'
      ? (counts.get(node.label) ?? 0)
      : node.kind === 'database'
        ? (counts.get(`database:${node.label}`) ?? 0)
        : 0
  if (count === 0 || node.draft || node.removed) return null
  const label = t('alerts.firing', { count, name: node.label })
  const app = node.kind === 'database' ? `database:${node.label}` : node.label
  const stop = (e: React.SyntheticEvent) => {
    e.stopPropagation()
  }
  const link = (children: React.ReactNode, className: string) => (
    <Link
      to="/inbox"
      search={{ app }}
      aria-label={label}
      title={label}
      onPointerDown={stop}
      onClick={stop}
      className={className}
    >
      {children}
    </Link>
  )
  if (lod !== 'full') {
    return link(
      <span className="sr-only">{label}</span>,
      cn(
        'absolute -right-0.5 -top-0.5 z-10 rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        COMPACT_DOT_SIZE,
        TONE.danger.solid,
      ),
    )
  }
  return link(
    <>
      <BellRingGlassIcon className="size-3" aria-hidden="true" />
      {count > 1 ? <span aria-hidden="true">{count}</span> : null}
    </>,
    cn(
      'absolute -right-2 -top-2 z-10 flex min-h-5 min-w-5 items-center justify-center gap-0.5 rounded-full border px-1 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
      TONE.danger.soft,
      TONE.danger.border,
      TONE.danger.text,
      COARSE_HIT_Y,
    ),
  )
}

// ref: e9ed0458a8de
