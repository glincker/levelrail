import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export interface PresetCard {
  id: string
  label: string
  caption: string
  /** 24 cells for one typical day, true where the schedule covers the hour. Omit for cards without a timeline. */
  bar?: boolean[]
  icon?: ReactNode
}

/** PresetCards is a radio group of cards, each with an optional icon and 24 hour timeline bar. */
export function PresetCards({
  cards,
  value,
  onChange,
  ariaLabel,
  className,
}: {
  cards: PresetCard[]
  value: string
  onChange: (id: string) => void
  ariaLabel: string
  className?: string
}) {
  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={cn(
        'grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5',
        className,
      )}
    >
      {cards.map((card) => (
        <button
          key={card.id}
          type="button"
          role="radio"
          aria-checked={value === card.id}
          onClick={() => {
            onChange(card.id)
          }}
          className={cn(
            'flex min-w-0 flex-col gap-1.5 rounded-md border bg-card p-2 text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-state-accent',
            value === card.id
              ? 'border-primary bg-primary/5'
              : 'border-border hover:bg-muted/50',
          )}
        >
          {card.bar && card.bar.length > 0 ? (
            <span
              aria-hidden="true"
              className="grid grid-cols-[repeat(24,minmax(0,1fr))] gap-px"
            >
              {card.bar.map((on, hour) => (
                <span
                  key={hour}
                  className={cn(
                    'h-2 rounded-xs',
                    on ? 'bg-primary/70' : 'bg-muted',
                  )}
                />
              ))}
            </span>
          ) : null}
          <span className="flex min-w-0 items-center gap-1.5">
            {card.icon}
            <span className="truncate text-sm font-medium">{card.label}</span>
          </span>
          <span className="text-xs text-muted-foreground">{card.caption}</span>
        </button>
      ))}
    </div>
  )
}

// ref: 37648fc9e890
