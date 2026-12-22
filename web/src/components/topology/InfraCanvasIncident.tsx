import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import type { CanvasLod } from '../../lib/infraCanvasLayout'
import { resourceKey, useOpenIncidents } from '../../lib/openIncidents'

interface Props {
  kind: 'app' | 'database'
  name: string
  // A map card pins it to the top left corner, the fleet map lists it as a named chip.
  variant: CanvasLod | 'chip'
}

const BASE =
  'border font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

export default function InfraCanvasIncident({ kind, name, variant }: Props) {
  const { t } = useTranslation('infraCanvas')
  const open = useOpenIncidents().get(resourceKey(kind, name))
  const latest = open?.[0]
  if (!open || !latest) return null
  const label = t('incident.open', { count: open.length, name })
  const stop = (e: React.SyntheticEvent) => {
    e.stopPropagation()
  }
  const compact = variant !== 'full' && variant !== 'chip'
  return (
    <Link
      to="/incidents"
      search={{ id: latest.id }}
      aria-label={label}
      title={`${latest.title}. ${label}`}
      onPointerDown={stop}
      onClick={stop}
      className={cn(
        BASE,
        TONE.danger.border,
        compact
          ? // Counter scaled so the mark stays 12 screen px at any zoom.
            cn(
              'absolute -left-0.5 -top-0.5 z-10 size-[calc(12px/var(--canvas-scale,1))] rounded-sm',
              TONE.danger.solid,
            )
          : cn(
              'flex min-h-5 items-center gap-1 rounded-full px-1.5 text-xs',
              TONE.danger.soft,
              TONE.danger.text,
              COARSE_HIT_Y,
              variant === 'full'
                ? 'absolute -left-2 -top-2 z-10 bg-card'
                : 'relative min-w-0 max-w-full',
            ),
      )}
    >
      {compact ? null : (
        <>
          <CircleAlertGlassIcon
            className="size-3 shrink-0"
            aria-hidden="true"
          />
          {variant === 'chip' ? (
            <span className="min-w-0 break-all">{name}</span>
          ) : null}
          {open.length > 1 ? (
            <span aria-hidden="true">{open.length}</span>
          ) : null}
        </>
      )}
    </Link>
  )
}

// ref: a5725d051e34
