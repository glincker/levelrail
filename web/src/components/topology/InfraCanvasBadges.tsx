import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CircleXGlassIcon,
  GlobeGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { TONE, type Tone } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  SATELLITE_MAX,
  certState,
  type CertState,
  type SatelliteMode,
} from '../../lib/canvasSatellites'
import { middleEllipsis } from './nodeLabel'

const CERT_TONE: Record<CertState, Tone> = {
  valid: 'success',
  expiring: 'warning',
  failed: 'danger',
  none: 'neutral',
}

// Each certificate state has its own glyph, so the cue never rests on color.
const CERT_ICON: Record<CertState, typeof CircleCheckGlassIcon> = {
  valid: CircleCheckGlassIcon,
  expiring: TriangleAlertGlassIcon,
  failed: CircleXGlassIcon,
  none: CircleMinusGlassIcon,
}

// Domain and certificate badges on an app card: separate buttons so each one
// is focusable and announces its own domain and certificate state.
export function InfraCanvasBadges({
  domains,
  mode,
  activeId,
  port,
  onOpen,
}: {
  domains: readonly ProjectTopologyNode[]
  mode: Exclude<SatelliteMode, 'hidden'>
  activeId: string | null
  port?: (domainId: string) => number | undefined
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('infraCanvas')
  const shown = domains.slice(0, SATELLITE_MAX)
  const extra = domains.length - shown.length
  return (
    <ul
      aria-label={t('badge.list')}
      className="pointer-events-none absolute -top-7 left-2 right-2 flex flex-nowrap gap-1"
    >
      {shown.map((d) => {
        const state = certState(d.facts)
        const tone = TONE[CERT_TONE[state]]
        const CertIcon = CERT_ICON[state]
        const p = port?.(d.id)
        const label = t('badge.label', {
          name: d.label,
          cert: t(`badge.cert.${state}`),
          port: p ? `:${p}` : '',
        })
        return (
          <li key={d.id} className="min-w-0 max-w-full">
            <button
              type="button"
              title={label}
              aria-label={label}
              aria-pressed={d.id === activeId}
              onPointerDown={(e) => e.stopPropagation()}
              onClick={() => onOpen(d.id)}
              className={cn(
                'pointer-events-auto relative flex h-5 max-w-full items-center gap-1 rounded-full border bg-card px-1.5 text-xs text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                COARSE_HIT_Y,
                tone.border,
                (state === 'expiring' || state === 'failed') && 'border-2',
                d.id === activeId && 'ring-2 ring-ring',
              )}
            >
              <CertIcon
                className={cn('size-3 shrink-0', tone.text)}
                aria-hidden="true"
              />
              <GlobeGlassIcon className="size-3 shrink-0" aria-hidden="true" />
              {mode === 'names' ? (
                <span className="truncate">{middleEllipsis(d.label)}</span>
              ) : null}
            </button>
          </li>
        )
      })}
      {extra > 0 ? (
        <li
          className="pointer-events-none self-center px-1 text-xs text-muted-foreground"
          title={domains
            .slice(SATELLITE_MAX)
            .map((d) => d.label)
            .join(', ')}
        >
          {t('badge.more', { count: extra })}
        </li>
      ) : null}
    </ul>
  )
}

// ref: 892837e2a8f2
