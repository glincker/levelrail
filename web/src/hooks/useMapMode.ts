import { useCallback, useEffect, useRef, useState } from 'react'

export type MapMode = 'edit' | 'locked' | 'wall'
export type StoredMapMode = 'edit' | 'locked'

export const MAP_MODE_PARAM = 'map'
export const MAP_MODE_KEY = 'levelrail-canvas-map-mode'

export function parseMapParam(value: unknown): 'locked' | 'wall' | undefined {
  return value === 'locked' || value === 'wall' ? value : undefined
}

export function readStoredMapMode(): StoredMapMode {
  try {
    return window.localStorage.getItem(MAP_MODE_KEY) === 'locked'
      ? 'locked'
      : 'edit'
  } catch {
    return 'edit'
  }
}

// Read-only callers are always locked; wall is only ever reached by URL, never stored.
export function resolveMapMode(
  url: 'locked' | 'wall' | undefined,
  stored: StoredMapMode,
  canEdit: boolean,
): MapMode {
  if (url === 'wall') return 'wall'
  if (!canEdit) return 'locked'
  return url ?? stored
}

export function useMapMode(
  url: 'locked' | 'wall' | undefined,
  canEdit: boolean,
): { mode: MapMode; store: (next: StoredMapMode) => void } {
  const [stored, setStored] = useState<StoredMapMode>(readStoredMapMode)
  const store = useCallback((next: StoredMapMode) => {
    setStored(next)
    try {
      window.localStorage.setItem(MAP_MODE_KEY, next)
    } catch {
      // Storage can be blocked; the mode still applies for this page.
    }
  }, [])
  return { mode: resolveMapMode(url, stored, canEdit), store }
}

// Best effort: unsupported or denied simply leaves the screen to the OS timer.
export function useScreenWakeLock(active: boolean) {
  const lock = useRef<WakeLockSentinel | null>(null)
  useEffect(() => {
    if (!active || !('wakeLock' in navigator)) return
    let cancelled = false
    const acquire = () => {
      if (document.visibilityState !== 'visible' || lock.current) return
      navigator.wakeLock
        .request('screen')
        .then((s) => {
          if (cancelled) return s.release()
          lock.current = s
          s.addEventListener('release', () => {
            if (lock.current === s) lock.current = null
          })
        })
        .catch(() => undefined)
    }
    acquire()
    document.addEventListener('visibilitychange', acquire)
    return () => {
      cancelled = true
      document.removeEventListener('visibilitychange', acquire)
      void lock.current?.release()
      lock.current = null
    }
  }, [active])
}

// ref: ae17e9cf5f03
