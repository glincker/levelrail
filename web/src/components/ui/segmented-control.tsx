import { useId, type ReactNode } from 'react'

import { cn } from '@/lib/utils'

export interface SegmentedOption<T extends string> {
  value: T
  label: string
  /** Decorative glyph before the label. */
  icon?: ReactNode
}

interface SegmentedControlProps<T extends string> {
  value: T
  onValueChange: (value: T) => void
  options: readonly SegmentedOption<T>[]
  'aria-label': string
  disabled?: boolean
  className?: string
}

const COLS = [
  '',
  '',
  'grid-cols-2',
  'grid-cols-3',
  'grid-cols-4',
  'grid-cols-5',
  'grid-cols-6',
]
const THUMB = [
  '',
  '',
  'w-[calc((100%-4px)/2)]',
  'w-[calc((100%-4px)/3)]',
  'w-[calc((100%-4px)/4)]',
  'w-[calc((100%-4px)/5)]',
  'w-[calc((100%-4px)/6)]',
]
const SLIDE = [
  'translate-x-0',
  'translate-x-full',
  'translate-x-[200%]',
  'translate-x-[300%]',
  'translate-x-[400%]',
  'translate-x-[500%]',
]

// Two to six segments; the thumb slides with transform only and hides
// when the value matches no segment (a custom value set elsewhere).
export function SegmentedControl<T extends string>({
  value,
  onValueChange,
  options,
  disabled = false,
  className,
  'aria-label': ariaLabel,
}: SegmentedControlProps<T>) {
  const name = useId()
  const match = options.findIndex((o) => o.value === value)
  const index = Math.max(0, match)
  const count = Math.min(6, Math.max(2, options.length))
  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      aria-disabled={disabled || undefined}
      data-slot="segmented-control"
      className={cn(
        'relative inline-grid h-8 items-stretch rounded-full bg-(--glinr-surface-sunken) p-0.5',
        disabled && 'opacity-50',
        COLS[count],
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'pointer-events-none absolute inset-y-0.5 left-0.5 rounded-full bg-state-selected ring-1 ring-state-accent ring-inset transition-transform duration-200 motion-reduce:transition-none',
          THUMB[count],
          SLIDE[index],
          match < 0 && 'opacity-0',
        )}
      />
      {options.map((o) => (
        <label
          key={o.value}
          className={cn(
            'relative z-10 flex items-center justify-center gap-1.5 whitespace-nowrap rounded-full px-3 text-sm font-medium transition-colors has-focus-visible:outline-2 has-focus-visible:outline-offset-1 has-focus-visible:outline-state-accent',
            o.value === value
              ? 'font-semibold text-foreground'
              : 'text-muted-foreground hover:text-foreground',
            disabled ? 'cursor-not-allowed' : 'cursor-pointer',
          )}
        >
          <input
            type="radio"
            name={name}
            value={o.value}
            checked={o.value === value}
            disabled={disabled}
            onChange={() => onValueChange(o.value)}
            className="sr-only"
          />
          {o.icon ? (
            <span aria-hidden="true" className="inline-flex">
              {o.icon}
            </span>
          ) : null}
          {o.label}
        </label>
      ))}
    </div>
  )
}
