import { PALETTE_RECENT_MAX } from './paletteConfig'

const STORAGE_KEY = 'palette.recent'
const MAX_RECENT = PALETTE_RECENT_MAX

/** Reads recent palette item keys, newest first. Never throws. */
export function loadRecentKeys(): string[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((v): v is string => typeof v === 'string')
      .slice(0, MAX_RECENT)
  } catch {
    return []
  }
}

/** Moves `key` to the front, dedupes and caps the list. */
export function withRecent(keys: readonly string[], key: string): string[] {
  return [key, ...keys.filter((k) => k !== key)].slice(0, MAX_RECENT)
}

/** Records `key` as most recent and returns the new list. Never throws. */
export function pushRecentKey(key: string): string[] {
  const next = withRecent(loadRecentKeys(), key)
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    // Storage unavailable: recents just do not persist.
  }
  return next
}

/** Drops one key from the recent list and returns the new list. Never throws. */
export function removeRecentKey(key: string): string[] {
  const next = loadRecentKeys().filter((k) => k !== key)
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    // Storage unavailable: recents just do not persist.
  }
  return next
}

// Search and jump results are not in the static item list, so their destination is stored too.
const DEST_KEY = 'palette.recent-dests'

export interface RecentDestination {
  label: string
  kind: string
  href: string
  subtitle?: string
}

export function loadRecentDestinations(): Record<string, RecentDestination> {
  try {
    const raw = window.localStorage.getItem(DEST_KEY)
    const parsed: unknown = raw ? JSON.parse(raw) : null
    return parsed && typeof parsed === 'object'
      ? (parsed as Record<string, RecentDestination>)
      : {}
  } catch {
    return {}
  }
}

/** Records a destination as most recent and returns the new key list. Never throws. */
export function pushRecentDestination(
  key: string,
  dest: RecentDestination,
): string[] {
  const all = loadRecentDestinations()
  // The same page reached by search and by jump is one recent entry.
  const twins = Object.keys(all).filter(
    (k) => k !== key && all[k]?.href === dest.href,
  )
  twins.forEach(removeRecentKey)
  const keys = pushRecentKey(key)
  const kept = Object.fromEntries(
    keys.flatMap((k) => {
      const d = k === key ? dest : all[k]
      return d ? [[k, d]] : []
    }),
  )
  try {
    window.localStorage.setItem(DEST_KEY, JSON.stringify(kept))
  } catch {
    // Storage unavailable: recents just do not persist.
  }
  return keys
}

// Transient actions (run a restart, verify a domain) are not destinations,
// so they never become a "recent" entry.
const TRANSIENT_KEY_PREFIXES = [
  'app-action-',
  'suggest-',
  'domain-action-',
  'language-',
  'action-language-',
  'create-',
]

export function isRecentEligible(key: string): boolean {
  return !TRANSIENT_KEY_PREFIXES.some((prefix) => key.startsWith(prefix))
}
