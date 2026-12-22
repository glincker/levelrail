import { useRef } from 'react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { LiftCheck } from '@/components/ui/lift-check'
import { ClipReveal } from '@/components/ui/ClipReveal'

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
  const refs = useRef<(HTMLButtonElement | null)[]>([])
  // Roving tabindex: only the selected card (or the first when none) is a tab stop.
  const selectedIndex = cards.findIndex((c) => c.id === value)
  const stopIndex = selectedIndex >= 0 ? selectedIndex : 0
  const move = (index: number, key: string) => {
    const count = cards.length
    let next = -1
    if (key === 'ArrowRight' || key === 'ArrowDown') next = (index + 1) % count
    else if (key === 'ArrowLeft' || key === 'ArrowUp')
      next = (index - 1 + count) % count
    else if (key === 'Home') next = 0
    else if (key === 'End') next = count - 1
    if (next < 0) return false
    const target = cards[next]
    if (!target) return false
    onChange(target.id)
    refs.current[next]?.focus()
    return true
  }
  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={cn(
        'grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5',
        className,
      )}
    >
      {cards.map((card, index) => (
        <button
          key={card.id}
          type="button"
          role="radio"
          aria-checked={value === card.id}
          tabIndex={index === stopIndex ? 0 : -1}
          ref={(el) => {
            refs.current[index] = el
          }}
          onKeyDown={(e) => {
            if (move(index, e.key)) e.preventDefault()
          }}
          onClick={() => {
            onChange(card.id)
          }}
          data-selected={value === card.id}
          className="glinr-lift flex min-w-0 flex-col gap-1.5 p-2 text-left outline-none"
        >
          {value === card.id ? (
            <LiftCheck className="top-1.5 right-1.5" />
          ) : null}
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
                    on ? 'bg-tone-accent-solid/70' : 'bg-muted',
                  )}
                />
              ))}
            </span>
          ) : null}
          <span className="flex min-w-0 items-center gap-1.5">
            {card.icon}
            <span className="truncate text-sm font-medium">
              <ClipReveal text={card.label} />
              {card.label}
            </span>
          </span>
          <span className="text-xs text-muted-foreground">{card.caption}</span>
        </button>
      ))}
    </div>
  )
}

// ref: 37648fc9e890
