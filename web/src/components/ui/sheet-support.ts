import * as React from 'react'

// Sizes in px. The default mirrors --glinr-sheet-w (30rem) in glinr-tokens.css.
export const SHEET_DEFAULT_W = 480
export const SHEET_MIN_W = 360
export const SHEET_MAX_W = 1100
export const SHEET_WIDE_W = 840
export const SHEET_EDGE_GAP = 24
export const SHEET_KEY_STEP = 24
export const SHEET_KEY_STEP_LARGE = 96
// Swipe to dismiss on the bottom-sheet layout.
export const SHEET_SWIPE_DISTANCE = 120
export const SHEET_SWIPE_VELOCITY = 0.6
export const SHEET_RUBBER_BAND = 0.25
// Vertical distance between stacked minimized chips.
export const SHEET_CHIP_PITCH = 52

const WIDTHS_KEY = 'levelrail.sheet.widths'

export function clampSheetWidth(width: number, viewport: number): number {
  const max = Math.max(
    SHEET_MIN_W,
    Math.min(SHEET_MAX_W, viewport - SHEET_EDGE_GAP),
  )
  return Math.round(Math.min(max, Math.max(SHEET_MIN_W, width)))
}

function readAll(): Record<string, number> {
  try {
    const raw = window.localStorage.getItem(WIDTHS_KEY)
    const parsed: unknown = raw ? JSON.parse(raw) : {}
    return parsed && typeof parsed === 'object'
      ? (parsed as Record<string, number>)
      : {}
  } catch {
    return {}
  }
}

export function readSheetWidth(key: string): number | null {
  const value = readAll()[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

export function writeSheetWidth(key: string, width: number | null): void {
  try {
    const all = readAll()
    if (width === null) delete all[key]
    else all[key] = width
    window.localStorage.setItem(WIDTHS_KEY, JSON.stringify(all))
  } catch {
    // Storage can be blocked; the width then lasts for this session only.
  }
}

// Minimized chips stack in the order they were minimized.
let chips: string[] = []
const listeners = new Set<() => void>()

function emit() {
  listeners.forEach((l) => l())
}

export function registerChip(id: string): () => void {
  chips = [...chips, id]
  emit()
  return () => {
    chips = chips.filter((c) => c !== id)
    emit()
  }
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useChipIndex(id: string): number {
  return React.useSyncExternalStore(
    subscribe,
    () => chips.indexOf(id),
    () => -1,
  )
}

// ref: 861893e39971

export type SheetState = {
  minimized: boolean
  setMinimized: (v: boolean) => void
}
export const SheetStateContext = React.createContext<SheetState>({
  minimized: false,
  setMinimized: () => undefined,
})
