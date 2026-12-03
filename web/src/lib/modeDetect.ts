import type { ModeSuggestion } from '../queries/modeSuggestion'
import type { UiMode } from './uiMode'

export const UI_MODE_AUTO_STORAGE_KEY = 'shell.mode.auto'
export const UI_MODE_AUTO_UNDONE_STORAGE_KEY = 'shell.mode.autoUndone'

/** What an automatic apply changed, so undo can put it back. */
export interface AutoApplied {
  nav: string | null
  wroteNav: boolean
}

export function parseAutoApplied(raw: string | null): AutoApplied | null {
  if (raw === null) return null
  try {
    const v = JSON.parse(raw) as Partial<AutoApplied> | null
    if (!v || typeof v.wroteNav !== 'boolean') return null
    return {
      nav: typeof v.nav === 'string' ? v.nav : null,
      wroteNav: v.wroteNav,
    }
  } catch {
    return null
  }
}

export type ModeCardView =
  'hidden' | 'pick' | 'detected' | 'apply-auto' | 'applied'

/** Decides what the first-run card shows. A choice the person made always wins. */
export function modeCardView(input: {
  mode: UiMode | null
  dismissed: boolean
  auto: AutoApplied | null
  undone: boolean
  /** True only once the server confirmed this account has no stored choice. */
  serverUnset: boolean
  suggestion: ModeSuggestion | null | undefined
}): ModeCardView {
  const { mode, dismissed, auto, undone, serverUnset, suggestion } = input
  if (auto && mode === 'laptop' && !dismissed) return 'applied'
  if (mode !== null || dismissed) return 'hidden'
  if (!suggestion?.mode || undone) return 'pick'
  // Only the VM Levelrail made itself is certain enough to apply without asking.
  if (suggestion.reasonCode === 'managed_vm' && serverUnset && !auto)
    return 'apply-auto'
  return 'detected'
}

// ref: 20f054aaf830
