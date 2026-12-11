import {
  LOW_RESOURCE_SETTINGS,
  isStoredMode,
  normalizeMode,
  type UsageMode,
} from './usage/modes'

export const UI_MODE_KEY = 'ui.mode'
export const UI_MODE_USER_STORAGE_KEY = 'shell.mode.user'
export const UI_MODE_DISMISSED_STORAGE_KEY = 'shell.mode.dismissed'
// Last resolved mode, so ranking needs no request in sidebar, palette or cards.
export const UI_MODE_EFFECTIVE_STORAGE_KEY = 'shell.mode.effective'

// Everything the mode picker reads, so the shell asks for them in one request.
export const UI_MODE_SETTING_KEYS: readonly string[] = [
  UI_MODE_KEY,
  ...Object.keys(LOW_RESOURCE_SETTINGS),
]

/** The per-user override wins over the instance mode; null means none chosen. */
export function effectiveMode(
  instance: unknown,
  user: string | null,
): UsageMode | null {
  if (isStoredMode(user)) return normalizeMode(user)
  return isStoredMode(instance) ? normalizeMode(instance) : null
}

/** Settings the mode fills; only a small computer needs any, and stored values always win. */
export function settingsToApply(
  mode: UsageMode,
  sources: Record<string, string | undefined>,
): Record<string, string> {
  if (mode !== 'computer') return {}
  return Object.fromEntries(
    Object.entries(LOW_RESOURCE_SETTINGS).filter(([key]) => {
      const src = sources[key]
      return src === undefined || src === 'default'
    }),
  )
}
