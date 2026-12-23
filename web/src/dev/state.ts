// DEV only: which scenario is active and the toolbar prefs, persisted per browser.
import { SCENARIO_NAMES, type ScenarioName } from './fixtures/scenarios'

export const SCENARIO_KEY = 'lr-dev:scenario'
export const PREFS_KEY = 'lr-dev:prefs'
export const VIEWPORTS = [450, 768, 1040, 1440] as const
export type Viewport = (typeof VIEWPORTS)[number] | 0

export interface DevPrefs {
  viewport: Viewport
  debugger: boolean
}

export function isScenarioName(value: string | null): value is ScenarioName {
  return value !== null && (SCENARIO_NAMES as readonly string[]).includes(value)
}

// ?scenario=<name> wins and sticks; ?scenario=off clears; no param reuses the stored one.
export function resolveScenario(
  search: string,
  storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>,
): ScenarioName | null {
  const param = new URLSearchParams(search).get('scenario')
  if (param === 'off') {
    storage.removeItem(SCENARIO_KEY)
    return null
  }
  if (isScenarioName(param)) {
    storage.setItem(SCENARIO_KEY, param)
    return param
  }
  const stored = storage.getItem(SCENARIO_KEY)
  return isScenarioName(stored) ? stored : null
}

export function readPrefs(storage: Pick<Storage, 'getItem'>): DevPrefs {
  const fallback: DevPrefs = { viewport: 0, debugger: false }
  try {
    const raw = storage.getItem(PREFS_KEY)
    if (!raw) return fallback
    const parsed = JSON.parse(raw) as Partial<DevPrefs>
    const viewport = (VIEWPORTS as readonly number[]).includes(
      parsed.viewport ?? -1,
    )
      ? (parsed.viewport as Viewport)
      : 0
    return { viewport, debugger: parsed.debugger === true }
  } catch {
    return fallback
  }
}

export function writePrefs(
  storage: Pick<Storage, 'setItem'>,
  prefs: DevPrefs,
): void {
  storage.setItem(PREFS_KEY, JSON.stringify(prefs))
}

// Pages for QA agents: every scenario against the main list routes.
export const MATRIX_ROUTES = [
  '/',
  '/nodes',
  '/apps',
  '/databases',
  '/domains',
  '/deployments',
  '/projects',
  '/builders',
  '/clusters',
  '/alerts',
] as const

export function scenarioMatrix(
  origin = 'http://127.0.0.1:5180',
  scenarios: readonly ScenarioName[] = SCENARIO_NAMES,
  routes: readonly string[] = MATRIX_ROUTES,
): string[] {
  return scenarios.flatMap((s) =>
    routes.map((r) => `${origin}${r}?scenario=${s}`),
  )
}
