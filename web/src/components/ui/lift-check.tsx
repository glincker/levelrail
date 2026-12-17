import { CheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'

/** Small accent check for a selected glinr-lift card; decorative, the card carries the state. */
export function LiftCheck({ className }: { className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'absolute top-2.5 right-2.5 flex size-5 items-center justify-center rounded-full bg-tone-accent-solid text-background shadow-xs',
        className,
      )}
    >
      <CheckGlassIcon className="size-3.5" />
    </span>
  )
}

// ref: 1354a1cd7270
