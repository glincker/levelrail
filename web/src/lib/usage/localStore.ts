// The sidebar, pin and card choices live in these keys; layoutSync mirrors them
// to the account. Eager and tiny, so it only moves raw strings.
import { useSyncExternalStore } from 'react'
import { NAV_PREFS_STORAGE_KEY } from '@/lib/navConfig'
import { NAV_PINS_STORAGE_KEY } from '@/lib/navPins'

export const LAYOUT_KEYS = {
  nav: NAV_PREFS_STORAGE_KEY,
  navPins: NAV_PINS_STORAGE_KEY,
  settingsPins: 'settings-sidebar-pins:v1',
  pages: 'levelrail:pinned-pages',
  cards: 'dashboard.layout.v1',
} as const

const synced: readonly string[] = Object.values(LAYOUT_KEYS)
const listeners = new Set<() => void>()
// Holds writes the browser refused, so they last for this visit.
const memory = new Map<string, string | null>()
let onSyncedWrite: (() => void) | null = null

export function setSyncListener(cb: (() => void) | null) {
  onSyncedWrite = cb
}

export function readRaw(key: string): string | null {
  const held = memory.get(key)
  if (held !== undefined) return held
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

/** fromAccount marks a write that came from the server and must not echo back. */
export function writeRaw(
  key: string,
  value: string | null,
  fromAccount = false,
) {
  try {
    if (value === null) window.localStorage.removeItem(key)
    else window.localStorage.setItem(key, value)
    memory.delete(key)
  } catch {
    memory.set(key, value)
  }
  listeners.forEach((l) => l())
  if (!fromAccount && synced.includes(key)) onSyncedWrite?.()
}

export function subscribeRaw(cb: () => void) {
  listeners.add(cb)
  const onStorage = (e: StorageEvent) => {
    if (
      e.key === null ||
      synced.includes(e.key) ||
      e.key.startsWith('shell.nav.')
    )
      cb()
  }
  window.addEventListener('storage', onStorage)
  return () => {
    listeners.delete(cb)
    window.removeEventListener('storage', onStorage)
  }
}

export function useStoredRaw(key: string): string | null {
  const read = () => readRaw(key)
  return useSyncExternalStore(subscribeRaw, read, read)
}

// ref: 96a00f81a25a
