import {
  BETA_FEATURES_PATH,
  isFeatureLocked,
  isModuleOff,
  lockedSearch,
  type BetaFeaturesSearch,
  type ExperimentalFeature,
} from './experimental'
import { translateShared } from './activeLocale'

export const CHORD_TIMEOUT_MS = 1500

// Hold threshold for the "l" stage-overlay gesture (useShortcuts.ts). Long
// enough that a normal keypress or the g-then-l chord never trips it.
export const LONG_PRESS_MS = 450

export const GO_TARGETS: Record<
  string,
  {
    to: string
    label: string
    feature?: ExperimentalFeature
    // Skipped until the router has the page (it ships in a later change).
    requiresRoute?: boolean
  }
> = {
  a: {
    to: '/apps',
    get label() {
      return translateShared('palette:goTargets.a', 'Apps')
    },
  },
  n: {
    to: '/nodes',
    get label() {
      return translateShared('palette:goTargets.n', 'Nodes')
    },
  },
  s: {
    to: '/status',
    get label() {
      return translateShared('palette:goTargets.s', 'Status')
    },
  },
  d: {
    to: '/domains',
    get label() {
      return translateShared('palette:goTargets.d', 'Domains')
    },
  },
  r: {
    to: '/dns',
    get label() {
      return translateShared('palette:goTargets.r', 'DNS')
    },
    requiresRoute: true,
  },
  x: {
    to: '/network/proxy',
    get label() {
      return translateShared('palette:goTargets.x', 'Proxy')
    },
  },
  b: {
    to: '/backups',
    get label() {
      return translateShared('palette:goTargets.b', 'Backups')
    },
  },
  l: {
    to: '/loadbalancers',
    get label() {
      return translateShared('palette:goTargets.l', 'Load balancers')
    },
    feature: 'load-balancer',
  },
  p: {
    to: '/pipelines',
    get label() {
      return translateShared('palette:goTargets.p', 'Pipelines')
    },
  },
  m: {
    to: '/models',
    get label() {
      return translateShared('palette:goTargets.m', 'AI models')
    },
    feature: 'ai-models',
  },
  h: {
    to: '/',
    get label() {
      return translateShared('palette:goTargets.h', 'Home')
    },
  },
  j: {
    to: '/projects',
    get label() {
      return translateShared('palette:goTargets.j', 'Projects')
    },
  },
  y: {
    to: '/deployments',
    get label() {
      return translateShared('palette:goTargets.y', 'Deployments')
    },
  },
  i: {
    to: '/inbox',
    get label() {
      return translateShared('palette:goTargets.i', 'Inbox')
    },
  },
  t: {
    to: '/settings',
    get label() {
      return translateShared('palette:goTargets.t', 'Settings')
    },
  },
}

// Second key of the g-then-c chord; kept out of GO_TARGETS since it opens a
// modal rather than navigating.
export const OPEN_CLI_KEY = 'c'

export interface ShortcutDoc {
  keys: string[]
  description: string
}

// Shortcuts that aren't a "go to" tile, shown as a small reference strip
// inside StageOverlay.tsx alongside the GO_TARGETS tiles.
export const BASE_DOCS: ShortcutDoc[] = [
  {
    keys: ['Ctrl/Cmd', 'K'],
    get description() {
      return translateShared(
        'palette:baseDocs.palette',
        'Open the command palette',
      )
    },
  },
  {
    keys: ['Hold', 'L'],
    get description() {
      return translateShared(
        'palette:baseDocs.quickNav',
        'Open quick navigation',
      )
    },
  },
  {
    keys: ['g', 'c'],
    get description() {
      return translateShared('palette:baseDocs.openCli', 'Open CLI setup')
    },
  },
  {
    keys: ['/'],
    get description() {
      return translateShared(
        'palette:baseDocs.search',
        'Focus the search field on this page',
      )
    },
  },
  {
    keys: ['Esc'],
    get description() {
      return translateShared(
        'palette:baseDocs.close',
        'Close a dialog, or leave the search field',
      )
    },
  },
  {
    keys: ['j', 'k'],
    get description() {
      return translateShared(
        'palette:baseDocs.moveRows',
        'Move through list rows',
      )
    },
  },
  {
    keys: ['x'],
    get description() {
      return translateShared(
        'palette:baseDocs.selectRow',
        'Select the focused list row',
      )
    },
  },
  {
    keys: ['Enter'],
    get description() {
      return translateShared(
        'palette:baseDocs.openRow',
        'Open the focused list row',
      )
    },
  },
  {
    keys: ['?'],
    get description() {
      return translateShared(
        'palette:baseDocs.show',
        'Show every keyboard shortcut',
      )
    },
  },
]

// Canvas map keys (InfraCanvas.tsx, InfraCanvasNode.tsx), data only so the
// shortcuts sheet can list them; labels are palette:shortcutsSheet keys.
export const CANVAS_SHORTCUTS: { keys: string[]; labelKey: string }[] = [
  { keys: ['Arrows'], labelKey: 'canvasPan' },
  { keys: ['+', '-'], labelKey: 'canvasZoom' },
  { keys: ['Enter'], labelKey: 'canvasOpen' },
  { keys: ['Esc'], labelKey: 'canvasClose' },
  { keys: ['L'], labelKey: 'canvasLock' },
  { keys: ['/'], labelKey: 'canvasFind' },
  { keys: ['Shift', 'Arrows'], labelKey: 'canvasNudge' },
]

export interface ChordState {
  pending: boolean
  startedAt: number
}

export interface KeyInput {
  key: string
  ctrl: boolean
  meta: boolean
  alt: boolean
  typing: boolean
  dialogOpen: boolean
}

export type ShortcutAction =
  | { type: 'go'; to: string; search?: BetaFeaturesSearch }
  | { type: 'focus-search' }
  | { type: 'open-cli' }
  | { type: 'show-shortcuts' }
  | null

export const INITIAL_CHORD: ChordState = { pending: false, startedAt: 0 }

// Shared by stepChord below and the long-press stage-overlay trigger
// (useShortcuts.ts): typing, an open dialog, or a modifier all suppress
// every keyboard shortcut the same way.
export function isShortcutInputSuppressed(input: KeyInput): boolean {
  return (
    input.typing || input.dialogOpen || input.ctrl || input.meta || input.alt
  )
}

export function stepChord(
  state: ChordState,
  input: KeyInput,
  now: number,
  enabled: readonly string[] = [],
  routeAvailable: (to: string) => boolean = () => true,
): { state: ChordState; action: ShortcutAction } {
  if (isShortcutInputSuppressed(input)) {
    return { state: INITIAL_CHORD, action: null }
  }
  const live = state.pending && now - state.startedAt <= CHORD_TIMEOUT_MS
  if (live) {
    if (input.key === OPEN_CLI_KEY) {
      return { state: INITIAL_CHORD, action: { type: 'open-cli' } }
    }
    const target = GO_TARGETS[input.key]
    if (
      target &&
      !isModuleOff(target.feature, enabled) &&
      (!target.requiresRoute || routeAvailable(target.to))
    ) {
      // A switched-off feature leads to Beta features instead of a dead key.
      if (isFeatureLocked(target.feature, enabled)) {
        return {
          state: INITIAL_CHORD,
          action: {
            type: 'go',
            to: BETA_FEATURES_PATH,
            search: lockedSearch(target.feature),
          },
        }
      }
      return { state: INITIAL_CHORD, action: { type: 'go', to: target.to } }
    }
  }
  if (input.key === 'g') {
    return { state: { pending: true, startedAt: now }, action: null }
  }
  if (input.key === '?') {
    return { state: INITIAL_CHORD, action: { type: 'show-shortcuts' } }
  }
  if (input.key === '/') {
    return { state: INITIAL_CHORD, action: { type: 'focus-search' } }
  }
  return { state: INITIAL_CHORD, action: null }
}

// Base UI popups (dialog, menu, ...) keep their DOM node mounted with
// role="dialog"/role="menu" during the closing exit animation, and stay
// mounted indefinitely if that animation never resolves. `data-open` is
// only present while a popup is genuinely open, so appending it to a role
// selector is what tells "actually open" apart from "closed but mounted".
export const OPEN_OVERLAY_ATTR = '[data-open]'

export function isDialogOpen(root: ParentNode = document): boolean {
  return root.querySelector(`[role="dialog"]${OPEN_OVERLAY_ATTR}`) !== null
}

export function isTypingTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable) return true
  const tag = el.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
}

const SEARCH_SELECTOR =
  'input[type="search"], input[data-shortcut-search], input[aria-label*="search" i], input[placeholder*="search" i], input[placeholder*="filter" i]'

export function findSearchField(
  root: ParentNode = document,
): HTMLElement | null {
  return root.querySelector<HTMLElement>(SEARCH_SELECTOR)
}

export function isSearchField(el: EventTarget | null): boolean {
  return el instanceof HTMLElement && el.matches(SEARCH_SELECTOR)
}
