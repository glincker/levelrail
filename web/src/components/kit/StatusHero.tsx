import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { TONE, type Tone } from './tone'

export interface StatusHeroProps {
  tone: Tone
  /** The mark carries the state by shape, so colour is never the only signal. */
  icon: ReactNode
  headline: string
  detail?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}

/** StatusHero leads a status page: one visual state, one headline, the next action. */
export function StatusHero({
  tone,
  icon,
  headline,
  detail,
  actions,
  children,
}: Readonly<StatusHeroProps>) {
  return (
    <div
      data-testid="status-hero"
      data-tone={tone}
      className="space-y-4 rounded-xl border border-border bg-card p-4 sm:p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 items-center gap-3">
          <span
            aria-hidden="true"
            className={cn(
              'flex size-12 shrink-0 items-center justify-center rounded-xl border-2 [&_svg]:size-6',
              TONE[tone].soft,
              TONE[tone].border,
              TONE[tone].text,
            )}
          >
            {icon}
          </span>
          <div className="min-w-0">
            <p role="status" className="text-lg font-semibold text-balance">
              {headline}
            </p>
            {detail ? (
              <p className="text-sm text-muted-foreground">{detail}</p>
            ) : null}
          </div>
        </div>
        {actions ? (
          <div className="flex flex-wrap items-center gap-2">{actions}</div>
        ) : null}
      </div>
      {children}
    </div>
  )
}

// ref: 8a7990935944
