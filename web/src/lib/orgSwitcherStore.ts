import { useSyncExternalStore } from 'react'

// Lets the palette entry open the navbar switcher without a shared provider.
let open = false
const listeners = new Set<() => void>()

function emit() {
  listeners.forEach((l) => {
    l()
  })
}

export function setOrgSwitcherOpen(next: boolean) {
  if (open !== next) {
    open = next
    emit()
  }
}

export function openOrgSwitcher() {
  setOrgSwitcherOpen(true)
}

export function useOrgSwitcherOpen(): boolean {
  return useSyncExternalStore(
    (cb) => {
      listeners.add(cb)
      return () => {
        listeners.delete(cb)
      }
    },
    () => open,
    () => false,
  )
}

const STORAGE_KEY = 'lr.orgSwitcher.v1'
const RECENT_MAX = 3

export interface OrgSwitcherPrefs {
  pinned: string[]
  recent: string[]
}

function ids(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((v): v is string => typeof v === 'string')
    : []
}

export function readOrgSwitcherPrefs(): OrgSwitcherPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { pinned: [], recent: [] }
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== 'object' || parsed === null) {
      return { pinned: [], recent: [] }
    }
    const p = parsed as Record<string, unknown>
    return { pinned: ids(p.pinned), recent: ids(p.recent) }
  } catch {
    return { pinned: [], recent: [] }
  }
}

export function writeOrgSwitcherPrefs(prefs: OrgSwitcherPrefs): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    // Storage can be blocked; the switcher still works without memory.
  }
}

export function withRecent(
  prefs: OrgSwitcherPrefs,
  id: string,
): OrgSwitcherPrefs {
  if (id === '') return prefs
  const recent = [id, ...prefs.recent.filter((r) => r !== id)].slice(
    0,
    RECENT_MAX,
  )
  return { ...prefs, recent }
}

export function withPinToggled(
  prefs: OrgSwitcherPrefs,
  id: string,
): OrgSwitcherPrefs {
  const pinned = prefs.pinned.includes(id)
    ? prefs.pinned.filter((p) => p !== id)
    : [...prefs.pinned, id]
  return { ...prefs, pinned }
}
