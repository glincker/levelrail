import { createContext, useContext } from 'react'

export type HudSlotName =
  'top-center' | 'notice' | 'bottom-left' | 'bottom-center' | 'bottom-right'

export interface CanvasHudValue {
  slots: Partial<Record<HudSlotName, HTMLElement | null>>
  // Height the floating chrome takes at each edge, so the canvas fits between.
  top: number
  bottom: number
}

export const CanvasHudContext = createContext<CanvasHudValue | null>(null)

// Null outside a canvas view: callers then keep their own placement.
export function useCanvasHud() {
  return useContext(CanvasHudContext)
}

// ref: beb83853e1d3
