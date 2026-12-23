// Dock sizing in one place: the sheet, the map pan and the tests all read it.
export const SHEET_MIN_WIDTH = 360
export const SHEET_DEFAULT_WIDTH = 420
export const SHEET_MAX_VIEWPORT = 0.6
export const SHEET_KEY_STEP = 24
export const MAX_PINNED_SHEETS = 3
export const SHEET_WIDTH_KEY = 'levelrail.canvas.sheetWidth'
export const SHEET_WIDTH_VAR = '--sheet-w'
// Written on the root while a sheet is docked; the shell pads the map by it.
export const SHEET_DOCK_VAR = '--sheet-dock'
// Under this width the dock becomes a bottom sheet.
export const SHEET_DOCK_QUERY = '(min-width: 768px)'

export function clampSheetWidth(width: number, viewport: number): number {
  const max = Math.max(SHEET_MIN_WIDTH, viewport * SHEET_MAX_VIEWPORT)
  return Math.round(Math.min(max, Math.max(SHEET_MIN_WIDTH, width)))
}

export function readSheetWidth(): number {
  let stored = SHEET_DEFAULT_WIDTH
  try {
    const raw = Number(window.localStorage.getItem(SHEET_WIDTH_KEY))
    if (Number.isFinite(raw) && raw > 0) stored = raw
  } catch {
    // Storage can be blocked; the default width still works.
  }
  return clampSheetWidth(stored, window.innerWidth)
}

export function writeSheetWidth(width: number): void {
  try {
    window.localStorage.setItem(SHEET_WIDTH_KEY, String(width))
  } catch {
    // Not remembering a width is harmless.
  }
}

// Horizontal pan that keeps a node (screen x range) clear of the docked sheet.
export function panToClearSheet(
  left: number,
  right: number,
  viewport: number,
  sheet: number,
  margin: number,
): number {
  const bound = viewport - sheet - margin
  if (right > bound) return Math.max(bound - right, margin - left)
  if (left < margin) return margin - left
  return 0
}

// ref: 5f6891b123ef
