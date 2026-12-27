import '../../../styles/updateTimeline.css'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpGlassIcon,
  CheckGlassIcon,
  ClockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { usePrefersReducedMotion } from '@/hooks/usePrefersReducedMotion'
import { formatDate } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import type { PastVersion } from './versionHistory'
import { VersionText } from './VersionText'

export interface TimelineNext {
  /** Absent when only the next update window is known. */
  version?: string
  label: string
  /** Install time with its time zone, or that nothing is scheduled. */
  detail?: string
  viewerTime?: string | null
  tone: 'ready' | 'blocked' | 'idle'
}

const NEXT_ICON = {
  ready: ArrowUpGlassIcon,
  blocked: TriangleAlertGlassIcon,
  idle: ClockGlassIcon,
}

const PAST_FADE = ['uvt-past-0', 'uvt-past-1', 'uvt-past-2']

function Row({
  rail,
  className,
  children,
}: {
  rail: ReactNode
  className?: string
  children: ReactNode
}) {
  return (
    <li className={cn('flex gap-3', className)}>
      <span
        aria-hidden="true"
        className="flex w-6 shrink-0 flex-col items-center"
      >
        {rail}
      </span>
      <div className="min-w-0 flex-1">{children}</div>
    </li>
  )
}

/** VersionTimeline runs upwards: past versions fade out below, the running one is green, the next one is on top. */
export function VersionTimeline({
  next,
  current,
  past = [],
  className,
}: {
  next?: TimelineNext
  current: string
  past?: PastVersion[]
  className?: string
}) {
  const { t } = useTranslation('updates')
  const reduced = usePrefersReducedMotion()
  const NextIcon = NEXT_ICON[next?.tone ?? 'idle']
  const flowing = next?.tone === 'ready'
  return (
    <div className={cn('relative isolate', className)}>
      <div
        aria-hidden="true"
        className={cn(
          'pointer-events-none absolute -inset-3 -z-10 blur-xl',
          flowing ? 'uvt-halo' : 'uvt-halo-ok',
        )}
      />
      <ol aria-label={t('timeline.label')}>
        {next ? (
          <Row
            rail={
              <>
                <span
                  className={cn(
                    'flex size-6 shrink-0 items-center justify-center rounded-full',
                    `uvt-node-${next.tone}`,
                  )}
                >
                  <NextIcon className="size-3.5" />
                </span>
                <span
                  className={cn(
                    'relative my-1 min-h-4 w-0.5 flex-1 overflow-hidden rounded-full',
                    flowing ? 'uvt-line' : 'uvt-line-idle',
                  )}
                >
                  {flowing && !reduced ? (
                    <span className="absolute inset-0 uvt-flow uvt-flow-on" />
                  ) : null}
                </span>
              </>
            }
          >
            <div className="pb-3">
              <p className="flex flex-wrap items-baseline gap-x-2 leading-6">
                {next.version ? (
                  <VersionText
                    value={next.version}
                    className="font-mono text-sm font-semibold"
                  />
                ) : null}
                <span
                  className={cn(
                    'text-xs font-medium',
                    next.tone === 'ready' && 'text-brand',
                    next.tone === 'blocked' && 'text-tone-warning',
                    next.tone === 'idle' && 'text-muted-foreground',
                  )}
                >
                  {next.label}
                </span>
              </p>
              {next.detail ? (
                <p className="text-xs first-letter:uppercase">{next.detail}</p>
              ) : null}
              {next.viewerTime ? (
                <p className="text-xs text-muted-foreground">
                  {t('timeline.yourTime', { time: next.viewerTime })}
                </p>
              ) : null}
            </div>
          </Row>
        ) : null}
        <Row
          rail={
            <>
              <span className="uvt-node-here flex size-6 shrink-0 items-center justify-center rounded-full">
                <CheckGlassIcon className="size-3.5" />
              </span>
              {past.length > 0 ? (
                <span className="uvt-line-idle mt-1.5 min-h-2 w-px flex-1" />
              ) : null}
            </>
          }
        >
          <p
            className={cn(
              'flex flex-wrap items-baseline gap-x-2 leading-6',
              past.length > 0 && 'pb-1.5',
            )}
          >
            <VersionText
              value={current}
              className="font-mono text-sm font-semibold"
            />
            <span className="text-xs font-medium text-tone-success">
              {t('timeline.here')}
            </span>
          </p>
        </Row>
        {past.map((p, i) => (
          <Row
            key={p.version}
            className={cn('uvt-past', PAST_FADE[i] ?? 'uvt-past-2')}
            rail={
              <>
                <span className="uvt-line-idle h-1.5 w-px" />
                <span className="size-1.5 shrink-0 rounded-full bg-muted-foreground" />
                {i < past.length - 1 ? (
                  <span className="uvt-line-idle w-px flex-1" />
                ) : null}
              </>
            }
          >
            <p className="flex flex-wrap items-baseline gap-x-2 text-xs leading-5">
              <VersionText value={p.version} className="font-mono" />
              {p.publishedAt ? (
                <span className="text-xs text-muted-foreground">
                  {formatDate(p.publishedAt)}
                </span>
              ) : null}
            </p>
          </Row>
        ))}
      </ol>
    </div>
  )
}

// ref: ebc45cbe729d
