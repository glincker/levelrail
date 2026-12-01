import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type HealthState = 'ok' | 'warn' | 'fault'

/**
 * HealthRow is a check line: LED, title, one-line reason, a primary action and an icon-only
 * secondary action. `stateText` is the spoken state, since the LED is decorative.
 */
export function HealthRow({
  state,
  stateText,
  title,
  reason,
  primaryAction,
  secondaryAction,
  className,
}: {
  state: HealthState
  stateText: string
  title: ReactNode
  reason?: ReactNode
  primaryAction?: ReactNode
  /** An icon-only button; it must carry its own aria-label. */
  secondaryAction?: ReactNode
  className?: string
}) {
  return (
    <li
      data-slot="health-row"
      data-state={state}
      className={cn('flex items-center gap-3 py-2', className)}
    >
      <span aria-hidden="true" data-state={state} className="glinr-led" />
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">
          {title}
          <span className="sr-only">{`: ${stateText}`}</span>
        </div>
        {reason ? (
          <div className="truncate text-xs text-muted-foreground">{reason}</div>
        ) : null}
      </div>
      {primaryAction ? <div className="shrink-0">{primaryAction}</div> : null}
      {secondaryAction ? (
        <div className="shrink-0">{secondaryAction}</div>
      ) : null}
    </li>
  )
}
