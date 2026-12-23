import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CircleXGlassIcon,
  CopyGlassIcon,
  GlobeGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { TONE, type Tone } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { COPY_FEEDBACK_MS } from '../../lib/copyFeedback'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import { BADGE_TAP_MIN_SCALE } from '../../lib/infraCanvasLayout'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  SATELLITE_MAX,
  certState,
  type CertState,
  type SatelliteMode,
} from '../../lib/canvasSatellites'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useDomainUrl } from '../overview/useAppUrl'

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
  scale = 1,
  onCard,
}: {
  domains: readonly ProjectTopologyNode[]
  mode: Exclude<SatelliteMode, 'hidden'>
  activeId: string | null
  port?: (domainId: string) => number | undefined
  onOpen: (id: string) => void
  scale?: number
  // Too small to tap: a press on a dot selects the card it belongs to.
  onCard?: () => void
}) {
  const { t } = useTranslation('infraCanvas')
  const dots = scale < BADGE_TAP_MIN_SCALE
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const toUrl = useDomainUrl()
  // Domain nodes carry no published-port fact, so only the https URL is copied.
  const copyUrl = (d: ProjectTopologyNode) => {
    void copyText(toUrl(d.label), () => {
      setCopiedId(d.id)
      window.setTimeout(() => setCopiedId(null), COPY_FEEDBACK_MS)
    })
  }
  const shown = domains.slice(0, SATELLITE_MAX)
  const extra = domains.length - shown.length
  return (
    <ul
      aria-label={t('badge.list')}
      // Extra rows stack upward and may use half the column gap, so names show in full.
      className="pointer-events-none absolute bottom-full left-0 -right-5 mb-2 flex flex-wrap-reverse gap-1"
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
          <li
            key={d.id}
            className="group/badge flex min-w-0 max-w-full items-center gap-0.5"
          >
            <button
              type="button"
              title={label}
              aria-label={label}
              aria-pressed={d.id === activeId}
              tabIndex={dots ? -1 : undefined}
              onPointerDown={(e) => e.stopPropagation()}
              onClick={() => (dots && onCard ? onCard() : onOpen(d.id))}
              className={cn(
                'pointer-events-auto relative flex max-w-full items-center rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                dots
                  ? ['size-2.5', tone.solid]
                  : [
                      'h-5 gap-1 border bg-card px-1.5 text-xs text-foreground',
                      COARSE_HIT_Y,
                      tone.border,
                      (state === 'expiring' || state === 'failed') &&
                        'border-2',
                    ],
                d.id === activeId && 'ring-2 ring-ring',
              )}
            >
              {dots ? null : (
                <>
                  <CertIcon
                    className={cn('size-3 shrink-0', tone.text)}
                    aria-hidden="true"
                  />
                  <GlobeGlassIcon
                    className="size-3 shrink-0"
                    aria-hidden="true"
                  />
                  {mode === 'names' ? (
                    <span className="truncate">
                      <ClipReveal text={d.label} />
                      {d.label}
                    </span>
                  ) : null}
                </>
              )}
            </button>
            {mode === 'names' ? (
              <button
                type="button"
                title={t('copy.url', { name: d.label })}
                aria-label={t('copy.url', { name: d.label })}
                onPointerDown={(e) => {
                  // Stops a drag from the button selecting page text or panning the canvas.
                  e.preventDefault()
                  e.stopPropagation()
                }}
                onClick={() => copyUrl(d)}
                className="pointer-events-auto relative flex size-[max(1.5rem,calc(24px/var(--canvas-scale,1)))] shrink-0 items-center justify-center rounded-full border bg-card text-foreground opacity-0 focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring group-hover/badge:opacity-100 pointer-coarse:opacity-100 motion-reduce:transition-none"
              >
                {copiedId === d.id ? (
                  <CheckGlassIcon className="size-3" aria-hidden="true" />
                ) : (
                  <CopyGlassIcon className="size-3" aria-hidden="true" />
                )}
                <span role="status" className="sr-only">
                  {copiedId === d.id ? t('copy.done', { name: d.label }) : ''}
                </span>
              </button>
            ) : null}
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
