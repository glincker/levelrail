import { CheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'

// One selected look for choice buttons so the pickers cannot drift apart.
export const SELECTED_CHOICE =
  'border-state-accent bg-state-selected text-foreground'

/** Check glyph, always laid out so selecting never shifts the label. */
export function SelectedMark({ on }: { on: boolean }) {
  return (
    <CheckGlassIcon
      className={cn('size-3.5', !on && 'invisible')}
      aria-hidden="true"
    />
  )
}

// ref: 7d58f1de12e8
