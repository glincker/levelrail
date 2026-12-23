import { activeSettingsPath } from './settingsAreas'
import { settingsNavSections } from './settingsNav'

export const SETTINGS_RECENT_KEY = 'settings-recent:v1'
const MAX_RECENT = 5

export function parseSettingsRecent(raw: string | null): string[] {
  if (!raw) return []
  try {
    const value: unknown = JSON.parse(raw)
    return Array.isArray(value)
      ? value.filter((v): v is string => typeof v === 'string')
      : []
  } catch {
    return []
  }
}

/** The list with this page first, or null when nothing changes. */
export function recordSettingsRecent(
  pathname: string,
  raw: string | null,
): string | null {
  const paths = settingsNavSections.flatMap((s) => s.items.map((i) => i.to))
  const page = activeSettingsPath(pathname, paths)
  if (!page) return null
  const next = [
    page,
    ...parseSettingsRecent(raw).filter((p) => p !== page),
  ].slice(0, MAX_RECENT)
  const value = JSON.stringify(next)
  return value === raw ? null : value
}
