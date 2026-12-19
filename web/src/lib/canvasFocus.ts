import type { ProjectTopologyNode } from '../types/projectTopology'
import type { Viewport } from './infraCanvasLayout'

// Only these kinds have tabs, so only they get a sheet.
export function opensSheet(node: ProjectTopologyNode): boolean {
  return node.kind === 'app' || node.kind === 'database' || node.kind === 'node'
}

// Click ladder of the canvas: focus, then (apps, databases) the sheet, and Esc back.
export interface FocusState {
  id: string | null
  // Camera before the first focus, so Esc can return to it.
  restore: Viewport | null
}

export const FOCUS_IDLE: FocusState = { id: null, restore: null }

export type ClickEffect = 'focus' | 'open' | 'none'
export type EscapeEffect = 'none' | 'restore' | 'deselect'

export function clickStep(
  state: FocusState,
  id: string,
  opensSheet: boolean,
  view: Viewport,
): { state: FocusState; effect: ClickEffect } {
  if (state.id === id) {
    return { state, effect: opensSheet ? 'open' : 'none' }
  }
  return {
    state: { id, restore: state.id ? state.restore : view },
    effect: 'focus',
  }
}

// An open sheet closes first (it owns its own Esc), so this step does nothing then.
export function escapeStep(
  state: FocusState,
  sheetOpen: boolean,
): { state: FocusState; effect: EscapeEffect } {
  if (sheetOpen || state.id === null) return { state, effect: 'none' }
  return {
    state: FOCUS_IDLE,
    effect: state.restore ? 'restore' : 'deselect',
  }
}

// A repeat click on the focused card without a sheet shows its popover again.
export function reopensPopover(
  state: FocusState,
  id: string,
  sheet: boolean,
): boolean {
  return state.id === id && !sheet
}

// ref: ce59cb34e3d4
