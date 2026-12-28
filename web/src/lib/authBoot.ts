// Resolves who is signed in before anything authenticated renders. The stored
// username is only a hint: the server (or its injected meta tag) decides.

import { ApiError, isUnauthorized } from './apiError'
import { settlePasswordDue } from './passwordDue'
import {
  clearStoredUsername,
  getStoredUsername,
  setStoredUsername,
} from './authStore'

export type AuthState = 'authenticated' | 'anonymous' | 'unknown'

export interface BootAuth {
  state: AuthState
  username?: string
  displayName?: string
  expiresAt?: string
  needsSetup?: boolean
  passwordDue?: boolean
}

const DEFAULT_TIMEOUT_MS = 8000
const META_SELECTOR = 'meta[name="app-auth"]'

// How long the sign-in check may take before the retry screen; VITE_AUTH_BOOT_TIMEOUT_MS overrides.
export function authBootTimeoutMs(
  env: Record<string, unknown> = import.meta.env,
): number {
  const raw = Number(env.VITE_AUTH_BOOT_TIMEOUT_MS)
  return Number.isFinite(raw) && raw > 0 ? raw : DEFAULT_TIMEOUT_MS
}

function text(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined
}

function parseAuth(state: AuthState, body: unknown): BootAuth {
  const b = (body ?? {}) as Record<string, unknown>
  return {
    state,
    username: text(b.username),
    displayName: text(b.display_name),
    expiresAt: text(b.expires_at),
    needsSetup: typeof b.needs_setup === 'boolean' ? b.needs_setup : undefined,
    passwordDue: b.password_change_required === true,
  }
}

/** The server-injected answer, or null when it is absent, malformed or undecided. */
export function readAuthMeta(doc: Document = document): BootAuth | null {
  const raw = doc.querySelector(META_SELECTOR)?.getAttribute('content')
  if (!raw) return null
  try {
    const body = JSON.parse(raw) as { state?: unknown } | null
    const state = body?.state
    if (state !== 'authenticated' && state !== 'anonymous') return null
    return parseAuth(state, body)
  } catch {
    return null
  }
}

/** One session check with no retry. Never throws: no clear answer is 'unknown'. */
export async function probeSession(
  timeoutMs: number = authBootTimeoutMs(),
): Promise<BootAuth> {
  try {
    const res = await fetch('/api/v1/auth/session', {
      credentials: 'same-origin',
      signal: AbortSignal.timeout(timeoutMs),
    })
    if (res.status === 401 || res.status === 403) return { state: 'anonymous' }
    if (!res.ok) return { state: 'unknown' }
    return parseAuth('authenticated', await res.json())
  } catch {
    return { state: 'unknown' }
  }
}

let expiredAtBoot = false

/** True once when this load found that a remembered session is gone. */
export function takeExpiredAtBoot(): boolean {
  const was = expiredAtBoot
  expiredAtBoot = false
  return was
}

function applyAuth(auth: BootAuth, remembered: string | null): void {
  settlePasswordDue(auth.state === 'authenticated' && auth.passwordDue === true)
  if (auth.state === 'authenticated') {
    setStoredUsername(
      auth.username ?? auth.displayName ?? remembered ?? 'session',
    )
  } else if (auth.state === 'anonymous') {
    expiredAtBoot = remembered !== null
    clearStoredUsername()
  }
}

type PrimeShell = (onUnauthorized: () => void) => Promise<void>

/** True when this load is likely signed in, so signed-in data is worth fetching early. */
export function hasSessionHint(): boolean {
  return (
    getStoredUsername() !== null || readAuthMeta()?.state === 'authenticated'
  )
}

/** Resolves the session, priming shell data alongside, and records the answer. */
export async function bootSession(primeShell: PrimeShell): Promise<BootAuth> {
  const remembered = getStoredUsername()
  let rejected = false
  const prime = () =>
    primeShell(() => {
      rejected = true
    })
  // A session that owes a new password is refused the shell data.
  const owes = readAuthMeta()?.passwordDue === true
  const early = !owes && hasSessionHint() ? prime() : null
  let auth = readAuthMeta() ?? (await probeSession())
  if (auth.state === 'authenticated' && !auth.passwordDue) {
    await (early ?? prime())
    // A 401 from the shell outranks an older meta tag or session answer.
    if (rejected) auth = { state: 'anonymous' }
  }
  applyAuth(auth, remembered)
  return auth
}

// A mutation 401 can be a wrong step-up password, so the session is checked before it is ended.
export async function endSessionIfGone(
  error: unknown,
  end: () => void,
): Promise<void> {
  if (!isUnauthorized(error) || getStoredUsername() === null) return
  if ((await probeSession()).state === 'anonymous') end()
}

let onSessionGone: () => void = () => {}

/** The app registers how a revoked session ends, so code outside the query cache can trigger it. */
export function registerSessionEnd(end: () => void): void {
  onSessionGone = end
}

/** A closed change stream may mean the session was revoked, so the session is checked and ended if gone. */
export function checkSessionGone(): Promise<void> {
  return endSessionIfGone(
    new ApiError(401, 'change stream closed'),
    onSessionGone,
  )
}

// ref: e045eb0e2496
