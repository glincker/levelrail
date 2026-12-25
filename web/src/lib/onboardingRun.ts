// What the first run remembers in this browser: the chosen path, the app it deployed
// and whether the user stepped out to a page that comes back to it.
import { getStoredUsername } from './authStore'

export const INTENTS = ['code', 'ready', 'hosted', 'look'] as const
export type OnboardingIntent = (typeof INTENTS)[number]

export interface OnboardingRun {
  intent?: OnboardingIntent
  app?: { name: string; at: number }
  /** Set while the user is on another page to connect or import something. */
  away?: { providers: number }
}

const RUN_KEY = 'levelrail.onboarding.run'
const SETTLED_KEY = 'levelrail.onboarding.settled'
const WELCOME_KEY = 'levelrail.onboarding.welcomed'

// Accounts can share a browser, so every value belongs to one username.
const scoped = (key: string) => `${key}:${getStoredUsername() ?? ''}`

function read(key: string): string | null {
  try {
    return window.localStorage.getItem(scoped(key))
  } catch {
    return null
  }
}

function write(key: string, value: string | null): void {
  try {
    if (value === null) window.localStorage.removeItem(scoped(key))
    else window.localStorage.setItem(scoped(key), value)
  } catch {
    // Storage can be blocked; the flow then only forgets its place on reload.
  }
}

const APP_NAME = /^[a-z0-9][a-z0-9_.-]{0,62}$/i

/** runSearch carries the answers to another address of this server, as storage stays behind. */
export function runSearch({ intent, app }: OnboardingRun): string {
  const search = new URLSearchParams()
  if (intent) search.set('intent', intent)
  if (app) {
    search.set('app', app.name)
    search.set('at', String(app.at))
  }
  const query = search.toString()
  return query ? `?${query}` : ''
}

/** adoptRun takes answers that came with the address, unless this browser already has its own. */
export function adoptRun(search: Record<string, unknown>): void {
  const known = readRun()
  if (known.intent || known.app) return
  const intent = INTENTS.find((i) => i === search.intent)
  const name = typeof search.app === 'string' ? search.app : ''
  const at = Number(search.at)
  const app =
    APP_NAME.test(name) && Number.isFinite(at) && at > 0
      ? { name, at }
      : undefined
  if (intent || app) writeRun({ ...known, intent, app })
}

/** readRun drops anything it does not recognise, so an old or edited value starts clean. */
export function readRun(): OnboardingRun {
  try {
    const raw = JSON.parse(read(RUN_KEY) ?? '{}') as {
      intent?: unknown
      app?: { name?: unknown; at?: unknown }
      away?: { providers?: unknown }
    } | null
    const run: OnboardingRun = {}
    const intent = INTENTS.find((i) => i === raw?.intent)
    if (intent) run.intent = intent
    const { name, at } = raw?.app ?? {}
    if (typeof name === 'string' && name && typeof at === 'number')
      run.app = { name, at }
    if (typeof raw?.away?.providers === 'number')
      run.away = { providers: raw.away.providers }
    return run
  } catch {
    return {}
  }
}

export function writeRun(run: OnboardingRun): void {
  write(RUN_KEY, JSON.stringify(run))
}

export function clearRun(): void {
  write(RUN_KEY, null)
}

/** True once the server said this account never needs the flow to open by itself. */
export function isOnboardingSettled(): boolean {
  return read(SETTLED_KEY) === '1'
}

export function markOnboardingSettled(): void {
  write(SETTLED_KEY, '1')
}

/** The greeting comes before any account exists, so this one belongs to the browser alone. */
export function isWelcomeSeen(): boolean {
  return read(WELCOME_KEY) === '1'
}

export function markWelcomeSeen(): void {
  write(WELCOME_KEY, '1')
}

// ref: 49e7eb17bbc0
