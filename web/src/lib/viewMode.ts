export const VIEW_MODES = ['dashboard', 'canvas'] as const
export type ViewMode = (typeof VIEW_MODES)[number]
export type ViewSurface = 'project' | 'infra'

import { normalizeViewContext } from './viewContext'

export const VIEW_PARAM = 'view'
export const VIEW_DEVICE_KEY = 'levelrail-view-mode'

export type ViewModes = Partial<Record<ViewSurface, ViewMode>>

export function parseViewMode(v: unknown): ViewMode | undefined {
  return VIEW_MODES.find((m) => m === v)
}

export interface ViewModeInputs {
  url?: ViewMode
  account?: ViewMode
  device?: ViewMode
  fallback: ViewMode
  canvasAvailable: boolean
}

// URL beats account beats device beats the surface default; canvas off forces dashboard.
export function resolveViewMode(i: ViewModeInputs): ViewMode {
  if (!i.canvasAvailable) return 'dashboard'
  return i.url ?? i.account ?? i.device ?? i.fallback
}

// Next search for a mode switch: filters carry, node and tab are re-validated.
export function nextViewSearch(
  prev: Record<string, unknown>,
  next: ViewMode,
): Record<string, unknown> {
  const out: Record<string, unknown> = { ...prev, [VIEW_PARAM]: next }
  delete out.node
  delete out.tab
  return { ...out, ...normalizeViewContext(prev) }
}

export function readDeviceViewModes(): ViewModes {
  try {
    const raw = window.localStorage.getItem(VIEW_DEVICE_KEY)
    if (!raw) return {}
    const o = JSON.parse(raw) as Record<string, unknown>
    return { project: parseViewMode(o.project), infra: parseViewMode(o.infra) }
  } catch {
    return {}
  }
}

export function writeDeviceViewMode(surface: ViewSurface, mode: ViewMode) {
  try {
    const next = { ...readDeviceViewModes(), [surface]: mode }
    window.localStorage.setItem(VIEW_DEVICE_KEY, JSON.stringify(next))
  } catch {
    // Storage can be blocked; the account copy still applies.
  }
}

// Surface of the page being viewed, for palette and shortcut actions.
export function surfaceOfPath(pathname: string): ViewSurface | null {
  if (/^\/projects\/[^/]+\/topology\/?$/.test(pathname)) return 'infra'
  if (/^\/projects\/[^/]+\/?$/.test(pathname)) return 'project'
  return null
}

// Whole-site shell: Classic keeps the sidebar, Canvas swaps in the floating dock shell.
export const SHELL_MODES = ['classic', 'canvas'] as const
export type ShellMode = (typeof SHELL_MODES)[number]
export const SHELL_PARAM = 'shell'
export const SHELL_DEVICE_KEY = 'levelrail-shell-mode'
export const SHELL_CHANGE_EVENT = 'levelrail-shell-mode-change'
export const SHELL_OFFER_KEY = 'levelrail-shell-offer-seen'

export function parseShellMode(v: unknown): ShellMode | undefined {
  return SHELL_MODES.find((m) => m === v)
}

export interface ShellModeInputs {
  url?: ShellMode
  account?: ShellMode
  device?: ShellMode
  canvasAvailable: boolean
}

// URL beats account beats device beats Classic; canvas off forces Classic.
export function resolveShellMode(i: ShellModeInputs): ShellMode {
  if (!i.canvasAvailable) return 'classic'
  return i.url ?? i.account ?? i.device ?? 'classic'
}

export function readDeviceShellMode(): ShellMode | undefined {
  try {
    return parseShellMode(window.localStorage.getItem(SHELL_DEVICE_KEY))
  } catch {
    return undefined
  }
}

export function writeDeviceShellMode(mode: ShellMode) {
  try {
    window.localStorage.setItem(SHELL_DEVICE_KEY, mode)
  } catch {
    // Storage can be blocked; the account copy still applies.
  }
  window.dispatchEvent(new Event(SHELL_CHANGE_EVENT))
}

// ref: 84ad2318afd4
