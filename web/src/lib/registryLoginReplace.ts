// Moves every app off one registry login to another, then deletes the old one.

import { fetchApp, updateApp } from '../queries/apps'
import {
  deleteRegistryCredential,
  testRegistryCredential,
} from '../queries/registryCredentials'
import { fetchUsers } from '../queries/users'
import type { RuntimeSettingsResponse } from '../types/runtimeSettings'
import { ApiError, readErrorMessage } from './apiError'
import { getStoredUsername } from './authStore'
import { imageRegistryHost, normalizeRegistryHost } from './registryHost'
import { getTeamScope } from './teamScope'

const DEFAULT_TIMEOUT_MS = 30_000
const MIRROR_KEY = 'registry.mirror_credential'
const HOST_MATCH_KEY = 'registry.match_credentials_by_host'

export interface LoginRef {
  id: string
  name: string
}

export type TargetLogin = LoginRef & { registry_host: string }

export interface Unchecked {
  what: 'usage' | 'settings' | 'visibility'
  message: string
}

export interface LoginScan {
  apps: string[]
  /** The image mirror setting names this login. */
  mirror: boolean
  /** Apps with no login may pull with this one, and no list shows them. */
  hostMatch: boolean
  unchecked: Unchecked[]
}

export type AppState = 'moved' | 'skipped' | 'failed' | 'unclear'

export interface AppResult {
  app: string
  state: AppState
  message: string
  /** Moved, but the new login could not be tried on the app's image. */
  unverified?: boolean
}

export type DeleteState =
  | { state: 'deleted' }
  | { state: 'refused'; message: string }
  | { state: 'unclear'; message: string }

export type ReplaceOutcome =
  | { kind: 'stopped' }
  | { kind: 'test_failed'; unclear: boolean; message: string }
  | {
      kind: 'moved'
      results: AppResult[]
      left: LoginScan
      credential: DeleteState | { state: 'kept' }
    }

export function loginHost(registryHost: string): string {
  return (
    normalizeRegistryHost(registryHost) || registryHost.trim().toLowerCase()
  )
}

// A request with no answer must not hold the run, and the blocked page, forever.
function timed<T>(request: Promise<T>): Promise<T> {
  const n = Number(import.meta.env.VITE_REGISTRY_LOGIN_REPLACE_TIMEOUT_MS)
  const ms = Number.isFinite(n) && n > 0 ? n : DEFAULT_TIMEOUT_MS
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(new Error('timeout'))
    }, ms)
    void request.then(resolve, reject).finally(() => {
      clearTimeout(timer)
    })
  })
}

async function getJSON<T>(url: string): Promise<T> {
  const res = await timed(fetch(url))
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

const errorText = (err: unknown) => (err instanceof ApiError ? err.message : '')

// Only a 4xx says for sure that nothing changed.
const isRefusal = (err: unknown) => err instanceof ApiError && err.status < 500

const isMissing = (err: unknown) =>
  err instanceof ApiError && err.status === 404

// The scope cookies narrow the lists for root too.
function isScoped(): boolean {
  const { team, project } = getTeamScope()
  return team !== '' || project !== ''
}

// A cached answer can outlive the access, so the user list is read again.
async function stillRoot(): Promise<boolean> {
  try {
    const users = await timed(fetchUsers())
    const name = getStoredUsername()
    return users.some((u) => u.email === name && u.abilities.includes('root'))
  } catch {
    return false
  }
}

async function readUsage(id: string): Promise<string[]> {
  const usage = await getJSON<{ services: string[] | null }>(
    `/api/v1/registry-credentials/${encodeURIComponent(id)}/usage`,
  )
  return usage.services ?? []
}

/** seesAll is true only for root: without it an empty list proves nothing. */
export async function scanLoginUses(
  login: LoginRef,
  seesAll: boolean,
): Promise<LoginScan> {
  const scopedAtStart = isScoped()
  const scan: LoginScan = {
    apps: [],
    mirror: false,
    hostMatch: false,
    unchecked: [],
  }
  try {
    scan.apps = await readUsage(login.id)
  } catch (err) {
    scan.unchecked.push({ what: 'usage', message: errorText(err) })
  }
  try {
    const { settings } = await getJSON<RuntimeSettingsResponse>(
      `/api/v1/settings/runtime?keys=${HOST_MATCH_KEY},${MIRROR_KEY}`,
    )
    const value = (key: string) => settings.find((s) => s.key === key)?.value
    // The setting takes a name or an id, and the server trims it.
    const mirror = String(value(MIRROR_KEY) ?? '').trim()
    scan.mirror = mirror === login.id || mirror === login.name
    scan.hostMatch = value(HOST_MATCH_KEY) === true
  } catch (err) {
    // 501 means runtime settings are off, so no mirror can name a login.
    if (!(err instanceof ApiError && err.status === 501)) {
      scan.unchecked.push({ what: 'settings', message: errorText(err) })
    }
  }
  if (!seesAll || scopedAtStart || isScoped()) {
    scan.unchecked.push({ what: 'visibility', message: '' })
  }
  return scan
}

// The repository to ask the new login about, or null when that registry cannot be asked.
function checkableRepository(
  image: string,
  registryHost: string,
): string | null {
  const host = imageRegistryHost(image)
  if (!image || !host || loginHost(registryHost) !== host) return null
  const parts = (image.split('@')[0] ?? '').split('/')
  const first = parts[0] ?? ''
  if (parts.length > 1 && (/[.:]/.test(first) || first === 'localhost')) {
    parts.shift()
  }
  const name = parts.join('/').replace(/:[^/:]*$/, '')
  return host === 'docker.io' && !name.includes('/') ? `library/${name}` : name
}

// False means not checkable here; a registry that refuses the image throws.
async function checkImage(image: string, to: TargetLogin): Promise<boolean> {
  const repository = checkableRepository(image, to.registry_host)
  if (repository === null) return false
  try {
    await getJSON(
      `/api/v1/registry-credentials/${encodeURIComponent(to.id)}/tags?repository=${encodeURIComponent(repository)}`,
    )
    return true
  } catch (err) {
    if (err instanceof ApiError && err.status === 501) return false
    throw err
  }
}

async function moveApp(
  app: string,
  from: string,
  to: TargetLogin,
  alive: () => boolean,
): Promise<AppResult> {
  const done = (state: AppState, message = ''): AppResult => ({
    app,
    state,
    message,
  })
  let verified: boolean
  try {
    const before = await timed(fetchApp(app))
    if (before.registry_credential !== from) return done('skipped')
    verified = await checkImage(before.image, to)
    // Read right before the write: someone may have changed it meanwhile.
    const current = await timed(fetchApp(app))
    if (current.registry_credential !== from) return done('skipped')
  } catch (err) {
    return isMissing(err) && !(await exists(app))
      ? done('skipped')
      : done('failed', errorText(err))
  }
  if (!alive()) return done('skipped')
  const moved = { ...done('moved'), unverified: !verified }
  try {
    // Only these two fields: the server keeps everything left out.
    await timed(updateApp({ name: app, registry_credential: to.name }))
    return moved
  } catch (err) {
    if (isRefusal(err)) return done('failed', errorText(err))
    const applied = await timed(fetchApp(app))
      .then((now) => now.registry_credential === to.name)
      .catch(() => false)
    return applied ? moved : done('unclear', errorText(err))
  }
}

// A 404 can come from the image check too, so only the app's own 404 means it is gone.
function exists(app: string): Promise<boolean> {
  return timed(fetchApp(app)).then(
    () => true,
    (err: unknown) => !isMissing(err),
  )
}

export async function deleteLogin(id: string): Promise<DeleteState> {
  try {
    await timed(deleteRegistryCredential(id))
    return { state: 'deleted' }
  } catch (err) {
    if (isMissing(err)) return { state: 'deleted' }
    if (isRefusal(err)) return { state: 'refused', message: errorText(err) }
    const gone = await getJSON<{ id: string }[] | null>(
      '/api/v1/registry-credentials',
    )
      .then((all) => !(all ?? []).some((c) => c.id === id))
      .catch(() => false)
    return gone
      ? { state: 'deleted' }
      : { state: 'unclear', message: errorText(err) }
  }
}

export async function replaceLogin(
  from: LoginRef,
  to: TargetLogin,
  apps: string[],
  onProgress: (results: AppResult[]) => void,
  seesAll: boolean,
  /** False once the dialog is left: no further write, and no delete. */
  alive: () => boolean,
): Promise<ReplaceOutcome> {
  try {
    await timed(testRegistryCredential(to.id))
  } catch (err) {
    return {
      kind: 'test_failed',
      unclear: !(err instanceof ApiError),
      message: errorText(err),
    }
  }
  let results: AppResult[] = []
  onProgress(results)
  for (const app of apps) {
    if (!alive()) return { kind: 'stopped' }
    results = [...results, await moveApp(app, from.name, to, alive)]
    onProgress(results)
  }
  if (!alive()) return { kind: 'stopped' }
  // Read again: the login goes only when nothing known still points at it.
  const left = await scanLoginUses(from, seesAll)
  results = results.map((r) =>
    r.state === 'moved' && left.apps.includes(r.app)
      ? { ...r, state: 'unclear' }
      : r,
  )
  const clean =
    results.every((r) => r.state === 'moved' || r.state === 'skipped') &&
    !results.some((r) => r.unverified) &&
    left.apps.length === 0 &&
    !left.mirror &&
    left.unchecked.length === 0
  const allowed = clean && (await stillRoot()) && !isScoped()
  if (clean && !allowed) {
    left.unchecked.push({ what: 'visibility', message: '' })
  }
  // Checked after the last read, right before the delete.
  if (!alive()) return { kind: 'stopped' }
  return {
    kind: 'moved',
    results,
    left,
    credential: allowed ? await deleteLogin(from.id) : { state: 'kept' },
  }
}

// ref: 08768f353e24
