import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'

export type PathState = 'ok' | 'busy' | 'warn' | 'down' | 'idle'

export interface PathStop {
  id: string
  label: string
  /** A short value under the label, such as a hostname; reveals itself when clipped. */
  detail?: string
  icon: ReactNode
  /** State of this stop and of the link that leads into it. */
  state: PathState
}

const TILE: Record<PathState, string> = {
  ok: 'border-tone-success-border bg-tone-success-soft',
  busy: 'border-tone-info-border bg-tone-info-soft',
  warn: 'border-tone-warning-border bg-tone-warning-soft',
  down: 'border-tone-danger-border bg-tone-danger-soft',
  idle: 'border-border bg-muted/50',
}

const LINK: Record<PathState, string> = {
  ok: 'border-tone-success-border',
  busy: 'border-dashed border-tone-info-border',
  warn: 'border-dashed border-tone-warning-border',
  down: 'border-dashed border-tone-danger-border',
  idle: 'border-dashed border-border',
}

// The mark carries the state by shape, so colour is never the only signal.
const MARK: Partial<Record<PathState, { tone: string; icon: ReactNode }>> = {
  ok: {
    tone: 'text-tone-success',
    icon: <CheckGlassIcon className="size-3.5" />,
  },
  warn: {
    tone: 'text-tone-warning',
    icon: <TriangleAlertGlassIcon className="size-3.5" />,
  },
  down: { tone: 'text-tone-danger', icon: <XGlassIcon className="size-3.5" /> },
}

/** PathDiagram draws the stops traffic passes through, side by side when there is room and stacked when not. */
export function PathDiagram({
  label,
  stops,
}: Readonly<{ label: string; stops: readonly PathStop[] }>) {
  const { t } = useTranslation('common')
  return (
    <div className="@container">
      <ol
        aria-label={label}
        className="flex flex-col gap-6 @xl:flex-row @xl:gap-0"
      >
        {stops.map((stop, i) => {
          const mark = MARK[stop.state]
          return (
            <li
              key={stop.id}
              data-state={stop.state}
              className="relative flex min-w-0 items-center gap-3 @xl:flex-1 @xl:basis-0 @xl:flex-col @xl:gap-2 @xl:text-center"
            >
              {i > 0 ? (
                <span
                  aria-hidden="true"
                  className={cn(
                    'absolute -top-6 left-6 h-6 border-l-2 @xl:top-6 @xl:right-1/2 @xl:left-auto @xl:mr-6 @xl:h-0 @xl:w-[calc(100%-3rem)] @xl:border-t-2 @xl:border-l-0',
                    LINK[stop.state],
                  )}
                />
              ) : null}
              <span
                aria-hidden="true"
                className={cn(
                  'relative flex size-12 shrink-0 items-center justify-center rounded-xl border-2 text-foreground [&_svg]:shrink-0',
                  TILE[stop.state],
                )}
              >
                {stop.icon}
                {mark ? (
                  <span
                    className={cn(
                      'absolute -right-2 -bottom-2 flex size-5 items-center justify-center rounded-full bg-card ring-1 ring-border',
                      mark.tone,
                    )}
                  >
                    {mark.icon}
                  </span>
                ) : null}
              </span>
              <span className="min-w-0 @xl:w-full @xl:px-1">
                <span className="block text-sm font-medium text-foreground">
                  {stop.label}
                  <span className="sr-only">
                    , {t(`kit.path.${stop.state}`)}
                  </span>
                </span>
                {stop.detail ? (
                  <TruncatedText
                    text={stop.detail}
                    className="text-sm text-muted-foreground"
                  />
                ) : null}
              </span>
            </li>
          )
        })}
      </ol>
    </div>
  )
}

// ref: 0e65d2d2240f
