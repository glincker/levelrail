import { useState } from 'react'

export type CanvasZonesView = 'map' | 'servers'

const KEY = 'levelrail.canvas.view'

function read(): CanvasZonesView {
  try {
    return window.localStorage.getItem(KEY) === 'servers' ? 'servers' : 'map'
  } catch {
    return 'map'
  }
}

export function useCanvasZonesView() {
  const [view, setView] = useState<CanvasZonesView>(read)
  const change = (next: CanvasZonesView) => {
    setView(next)
    try {
      window.localStorage.setItem(KEY, next)
    } catch {
      // Private mode: the choice just lasts for this visit.
    }
  }
  return [view, change] as const
}

// ref: b16e1e09cdd6
