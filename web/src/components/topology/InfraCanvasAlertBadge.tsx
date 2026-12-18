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

// The inbox has no resource filter param, so apps link to their own alerts tab.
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
  if (lod !== 'full') {
    return (
      <span
        className={cn(
          // Counter scaled so the dot stays about 6 CSS px on screen at any zoom.
          'pointer-events-none absolute -right-0.5 -top-0.5 size-[max(0.375rem,calc(6px/var(--canvas-scale,1)))] rounded-full',
          TONE.danger.solid,
        )}
      >
        <span className="sr-only">{label}</span>
      </span>
    )
  }
  const link = (
    children: React.ReactNode,
    className: string,
  ): React.ReactNode =>
    node.kind === 'app' ? (
      <Link
        to="/apps/$name/alerts"
        params={{ name: node.label }}
        aria-label={label}
        title={label}
        onPointerDown={(e) => e.stopPropagation()}
        className={className}
      >
        {children}
      </Link>
    ) : (
      <Link
        to="/alerts"
        aria-label={label}
        title={label}
        onPointerDown={(e) => e.stopPropagation()}
        className={className}
      >
        {children}
      </Link>
    )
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
