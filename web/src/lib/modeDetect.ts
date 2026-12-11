import type { ModeSuggestion } from '../queries/modeSuggestion'
import type { UsageMode } from './usage/modes'

export const UI_MODE_AUTO_STORAGE_KEY = 'shell.mode.auto'
export const UI_MODE_AUTO_UNDONE_STORAGE_KEY = 'shell.mode.autoUndone'

export type ModeCardView =
  'hidden' | 'pick' | 'detected' | 'apply-auto' | 'applied'

/** Decides what the first-run card shows. A choice the person made always wins. */
export function modeCardView(input: {
  mode: UsageMode | null
  dismissed: boolean
  auto: boolean
  undone: boolean
  /** True only once the server confirmed this account has no stored choice. */
  serverUnset: boolean
  suggestion: ModeSuggestion | null | undefined
}): ModeCardView {
  const { mode, dismissed, auto, undone, serverUnset, suggestion } = input
  if (auto && mode === 'computer' && !dismissed) return 'applied'
  if (mode !== null || dismissed) return 'hidden'
  if (!suggestion?.mode || undone) return 'pick'
  // Only the VM Levelrail made itself is certain enough to apply without asking.
  if (suggestion.reasonCode === 'managed_vm' && serverUnset && !auto)
    return 'apply-auto'
  return 'detected'
}

// ref: 20f054aaf830
