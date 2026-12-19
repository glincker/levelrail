import { CheckGlassIcon } from '@thesvg/ui-react'

// One selected look for choice buttons so the pickers cannot drift apart.
export const SELECTED_CHOICE =
  'border-state-accent bg-state-selected text-foreground'

/** Check glyph so the chosen option is not signalled by colour alone. */
export function SelectedMark({ on }: { on: boolean }) {
  return on ? <CheckGlassIcon className="size-3.5" aria-hidden="true" /> : null
}
