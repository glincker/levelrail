import { useCallback, useSyncExternalStore } from 'react'

export const FAVORITES_STORAGE_KEY = 'templates.saved'

const listeners = new Set<() => void>()
let raw: string | null = null
let ids: ReadonlySet<string> = new Set()

function read(): ReadonlySet<string> {
  let next: string | null
  try {
    next = window.localStorage.getItem(FAVORITES_STORAGE_KEY)
  } catch {
    return ids
  }
  if (next === raw) return ids
  raw = next
  try {
    const parsed: unknown = JSON.parse(next ?? '[]')
    ids = new Set(
      Array.isArray(parsed)
        ? parsed.filter((v): v is string => typeof v === 'string')
        : [],
    )
  } catch {
    ids = new Set()
  }
  return ids
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** useTemplateFavorites keeps bookmarked template ids in this browser, shared by every card. */
export function useTemplateFavorites() {
  const saved = useSyncExternalStore(subscribe, read)
  const toggle = useCallback((id: string) => {
    const next = new Set(read())
    if (!next.delete(id)) next.add(id)
    ids = next
    try {
      window.localStorage.setItem(
        FAVORITES_STORAGE_KEY,
        JSON.stringify([...next]),
      )
      raw = window.localStorage.getItem(FAVORITES_STORAGE_KEY)
    } catch {
      // Storage unavailable: the choice lasts this session only.
    }
    listeners.forEach((listener) => {
      listener()
    })
  }, [])
  return { saved, toggle }
}

// ref: 3aa57c1c6669
