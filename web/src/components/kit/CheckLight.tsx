import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { StatusShape } from './StatusShape'
import { STATUS, TONE, type StatusState } from './tone'

export type CheckState = 'pass' | 'warn' | 'fail' | 'unchecked'

const SHAPES: Record<CheckState, StatusState> = {
  pass: 'healthy',
  warn: 'degraded',
  fail: 'failed',
  unchecked: 'queued',
}

export interface CheckLightProps {
  state: CheckState
  label: string
  /** Translated state word, so color and shape never carry it alone. */
  stateText: string
  /** What to do about it; leave out when there is nothing to fix. */
  children?: ReactNode
}

/** CheckLight is one row of a checklist. Wrap rows in a ul. */
export function CheckLight({
  state,
  label,
  stateText,
  children,
}: CheckLightProps) {
  return (
    <li data-state={state} className="flex items-start gap-2 text-sm">
      <StatusShape state={SHAPES[state]} className="mt-1" />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-baseline gap-x-2">
          <span className="font-medium text-foreground">{label}</span>
          <span
            className={cn('text-xs', TONE[STATUS[SHAPES[state]].tone].text)}
          >
            {stateText}
          </span>
        </p>
        {children ? (
          <div className="text-muted-foreground">{children}</div>
        ) : null}
      </div>
    </li>
  )
}

// ref: e8c77290c7f3
