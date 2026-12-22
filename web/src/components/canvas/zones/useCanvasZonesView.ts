import { useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'

export type CanvasZonesView = 'overview' | 'map' | 'servers'

export const LENS_PARAM = 'lens'
const KEY = 'levelrail.canvas.view'

export function parseLens(value: unknown): CanvasZonesView | undefined {
  return value === 'overview' || value === 'map' || value === 'servers'
    ? value
    : undefined
}

function read(): CanvasZonesView {
  try {
    return parseLens(window.localStorage.getItem(KEY)) ?? 'map'
  } catch {
    return 'map'
  }
}

// The URL wins so a shared link opens the same lens; storage is the fallback.
export function useCanvasZonesView() {
  const [stored, setStored] = useState<CanvasZonesView>(read)
  const search = useSearch({ strict: false })
  const navigate = useNavigate()
  const view = parseLens((search as Record<string, unknown>)[LENS_PARAM])
  const change = (next: CanvasZonesView) => {
    setStored(next)
    try {
      window.localStorage.setItem(KEY, next)
    } catch {
      // Private mode: the choice just lasts for this visit.
    }
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({
        ...prev,
        [LENS_PARAM]: next,
      }),
    })
  }
  return [view ?? stored, change] as const
}

// ref: b16e1e09cdd6
