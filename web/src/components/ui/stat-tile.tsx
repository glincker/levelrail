import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type StatTileState = 'ok' | 'warn' | 'fault'

const STATE_TEXT: Record<StatTileState, string> = {
  ok: 'text-tone-success',
  warn: 'text-tone-warning',
  fault: 'text-tone-danger',
}

/**
 * StatTile is a number-first tile: icon, tabular value, label, and an optional delta text
 * or state word (state also lights the LED, never color alone).
 */
export function StatTile({
  icon,
  value,
  label,
  delta,
  state,
  stateText,
  className,
}: {
  icon?: ReactNode
  value: ReactNode
  label: ReactNode
  delta?: ReactNode
  state?: StatTileState
  /** Word shown beside the LED so state is not conveyed by color only. */
  stateText?: string
  className?: string
}) {
  return (
    <div
      data-slot="stat-tile"
      data-state={state}
      className={cn(
        'glinr-surface-raised flex min-w-0 items-center gap-3 p-3',
        className,
      )}
    >
      {icon ? (
        <span
          aria-hidden="true"
          className="flex size-8 shrink-0 items-center justify-center text-muted-foreground"
        >
          {icon}
        </span>
      ) : null}
      <dl className="min-w-0">
        <dt className="truncate text-xs text-muted-foreground">{label}</dt>
        <dd className="flex items-baseline gap-2">
          <span className="glinr-stat">{value}</span>
          {delta ? (
            <span className="text-xs text-muted-foreground">{delta}</span>
          ) : null}
          {state ? (
            <span
              className={cn(
                'inline-flex items-center gap-1 text-xs',
                STATE_TEXT[state],
              )}
            >
              <span
                aria-hidden="true"
                data-state={state}
                className="glinr-led"
              />
              {stateText}
            </span>
          ) : null}
        </dd>
      </dl>
    </div>
  )
}
