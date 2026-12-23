import { PALETTE_RECENT_MAX } from './paletteConfig'
import { parseNode } from './viewContext'

// Canvas node ids (app:name, database:name) last focused or opened. Session only, ids only.
const KEY = 'palette.recentNodes'

function read(): string[] {
  try {
    const raw = window.sessionStorage.getItem(KEY)
    const parsed: unknown = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed)
      ? parsed.filter((v): v is string => typeof v === 'string')
      : []
  } catch {
    return []
  }
}

export function recordRecentNode(id: string): void {
  if (!parseNode(id)) return
  const next = [id, ...read().filter((v) => v !== id)].slice(
    0,
    PALETTE_RECENT_MAX * 4,
  )
  try {
    window.sessionStorage.setItem(KEY, JSON.stringify(next))
  } catch {
    // storage full or blocked: recents are a convenience
  }
}

/** Recent ids still present in the current topology; vanished or unseen resources are dropped. */
export function recentNodes(
  known: ReadonlySet<string>,
  max = PALETTE_RECENT_MAX,
): string[] {
  return read()
    .filter((id) => known.has(id))
    .slice(0, max)
}

// ref: fd1da907e3cc
