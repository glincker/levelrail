import { DRAFT_ENGINES, type DraftEngine } from '../../lib/canvasDraft'

export type PaletteItem = 'app' | DraftEngine

export const PALETTE_ITEMS: readonly PaletteItem[] = ['app', ...DRAFT_ENGINES]

export const isPaletteItem = (v: string): v is PaletteItem =>
  (PALETTE_ITEMS as readonly string[]).includes(v)

// ref: 4a79e7999116
