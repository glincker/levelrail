// Replaces an expiring app secret: value, then expiry date, then an optional restart.
// The value is only ever an argument and one request body: never cached, logged or put in an error.

import type { EnvWarning } from '../queries/appPreviewEnv'
import { fetchApp, restartApp } from '../queries/apps'
import { fetchPendingChanges } from '../queries/appTimeline'
import { fetchDeployAttemptsPage } from '../queries/deployAttempts'
import type { BoundEnvEntry } from '../queries/envProtection'
import {
  fetchSecretKeys,
  SecretsNotConfiguredError,
  setSecret,
} from '../queries/secrets'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const POLL_MS = Number(import.meta.env.VITE_SECRET_REPLACE_POLL_MS) || 2_000
const WAIT_LIMIT_MS =
  Number(import.meta.env.VITE_SECRET_REPLACE_TIMEOUT_MS) || 600_000

export interface Refusal {
  reason: 'vault' | 'database' | 'linked' | 'elsewhere'
  source?: string
}

export interface ReplacePlan {
  key: string
  updatedAt: string
  locked: boolean
  buildTime: boolean
  suspended: boolean
}

export type PlanResult =
  | { plan: ReplacePlan; refusal?: undefined }
  | { plan?: undefined; refusal: Refusal }

/** What a second read found after an answer that did not settle the question. */
export type ReadBack = 'stored' | 'unchanged' | 'failed'

export interface SaveResult {
  outcome: 'saved' | 'refused' | 'changed' | 'save_refused' | 'save_unclear'
  warnings?: EnvWarning[]
  refusal?: Refusal
  detail?: string
  readBack?: ReadBack
}

export interface DateResult {
  outcome: 'dated' | 'date_refused' | 'date_unclear'
  detail?: string
}

export interface RestartResult {
  outcome:
    | 'restarted'
    | 'not_restarted'
    | 'restart_unclear'
    | 'restart_failed'
    | 'timeout'
  detail?: string
  /** The deploy record of this restart, so it can be checked again. */
  deployId?: string
}

/** Saved changes of other keys that a restart would release too. */
export interface Waiting {
  keys: string[]
  /** The server reports a change without naming its keys. */
  unnamed: boolean
  redeploy: boolean
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

const errorText = (err: unknown) => (err instanceof Error ? err.message : '')

// A server answer below 500 is a definite no; anything else may or may not have happened.
function definite(err: unknown): boolean {
  if (err instanceof SecretsNotConfiguredError) return true
  return (
    err instanceof ApiError &&
    err.status < 500 &&
    err.status !== 408 &&
    err.status !== 429
  )
}

/** Reads everything fresh. Throws when a check has no answer, so nothing is allowed on a guess. */
export async function loadReplacePlan(
  app: string,
  key: string,
): Promise<PlanResult> {
  const [detail, secrets, bound] = await Promise.all([
    fetchApp(app),
    fetchSecretKeys(app),
    apiRequest<BoundEnvEntry[] | null>(`${appPath(app)}/env/bound`, {
      fallbackMessage: 'load linked variables failed',
    }),
  ])
  // External references and links win over the app's own secret at container start.
  if (detail.vault_env && key in detail.vault_env) {
    return { refusal: { reason: 'vault' } }
  }
  const link = bound?.find((b) => b.key === key)
  if (link) {
    const reason = link.source === 'database' ? 'database' : 'linked'
    return { refusal: { reason, source: link.source_name } }
  }
  // Saving an undeclared key would also expose it to the container.
  const secret = secrets.find((s) => s.key === key)
  if (!secret || !detail.secret_env?.includes(key)) {
    return { refusal: { reason: 'elsewhere' } }
  }
  return {
    plan: {
      key,
      updatedAt: secret.updatedAt,
      locked: secret.locked,
      buildTime: secret.buildTime,
      suspended: detail.suspended,
    },
  }
}

export async function saveValue(
  app: string,
  shown: ReplacePlan,
  value: string,
  overwriteLocked: boolean,
): Promise<SaveResult> {
  // A message that repeats the value is dropped rather than shown.
  const safe = (err: unknown) => {
    const text = errorText(err)
    return text.includes(value) ? undefined : text
  }
  // The dialog may have been open a long time: what it showed must still be true.
  let fresh: PlanResult
  try {
    fresh = await loadReplacePlan(app, shown.key)
  } catch (err) {
    return { outcome: 'save_refused', detail: safe(err) }
  }
  if (!fresh.plan) return { outcome: 'refused', refusal: fresh.refusal }
  if (
    fresh.plan.updatedAt !== shown.updatedAt ||
    fresh.plan.locked !== shown.locked
  ) {
    return { outcome: 'changed' }
  }
  try {
    const { warnings } = await setSecret(app, {
      key: shown.key,
      value,
      overwriteLocked,
    })
    return { outcome: 'saved', warnings }
  } catch (err) {
    // A success other than 204 (e.g. 200) is only believed once a read shows the change.
    const odd = err instanceof ApiError && err.status >= 200 && err.status < 300
    if (!odd && definite(err)) {
      return { outcome: 'save_refused', detail: safe(err) }
    }
    const readBack = await fetchSecretKeys(app).then(
      (keys): ReadBack => {
        const now = keys.find((k) => k.key === shown.key)
        if (!now) return 'failed'
        return now.updatedAt === shown.updatedAt ? 'unchanged' : 'stored'
      },
      (): ReadBack => 'failed',
    )
    if (odd && readBack === 'stored') return { outcome: 'saved' }
    return {
      outcome: 'save_unclear',
      detail: odd ? undefined : safe(err),
      readBack,
    }
  }
}

/** date is YYYY-MM-DD, or empty for "does not expire". */
export async function saveExpiry(
  app: string,
  key: string,
  date: string,
): Promise<DateResult> {
  try {
    await apiRequest(
      `${appPath(app)}/secrets/${encodeURIComponent(key)}/expiry`,
      {
        method: 'PUT',
        body: { expires_at: date },
        fallbackMessage: 'set secret expiry failed',
      },
    )
    return { outcome: 'dated' }
  } catch (err) {
    if (definite(err)) {
      return { outcome: 'date_refused', detail: errorText(err) }
    }
    const stored = await fetchSecretKeys(app).then(
      (keys) => {
        const now = keys.find((k) => k.key === key)
        return now !== undefined && (now.expiresAt ?? '').slice(0, 10) === date
      },
      () => false,
    )
    return stored
      ? { outcome: 'dated' }
      : { outcome: 'date_unclear', detail: errorText(err) }
  }
}

/** Undefined when the server cannot say what is waiting. */
export async function readWaiting(
  app: string,
  key: string,
): Promise<Waiting | undefined> {
  const pending = await fetchPendingChanges(app).catch(() => null)
  if (!pending) return undefined
  const keys = pending.changes.flatMap((c) => c.keys ?? [])
  return {
    keys: [...new Set(keys.filter((k) => k !== key))].sort(),
    unnamed: pending.changes.some((c) => !c.keys?.length),
    redeploy: pending.pending && pending.apply_action === 'redeploy',
  }
}

const attempts = async (app: string) =>
  (await fetchDeployAttemptsPage(app)).attempts

/** Waits for the outcome of one restart, never an older or newer one. */
export async function followRestart(
  app: string,
  deployId: string,
): Promise<RestartResult> {
  const deadline = Date.now() + WAIT_LIMIT_MS
  for (;;) {
    let outcome: string | undefined
    try {
      outcome = (await attempts(app)).find((a) => a.id === deployId)?.outcome
    } catch (err) {
      if (definite(err)) {
        return {
          outcome: 'restart_unclear',
          detail: errorText(err),
          deployId,
        }
      }
    }
    if (outcome === 'healthy') return { outcome: 'restarted' }
    // A newer deploy took over, so this one says nothing about the app.
    if (outcome === 'superseded') return { outcome: 'restart_unclear' }
    if (outcome && outcome !== 'in_progress') {
      return { outcome: 'restart_failed', detail: outcome }
    }
    if (Date.now() >= deadline) return { outcome: 'timeout', deployId }
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
}

export async function restartAndFollow(app: string): Promise<RestartResult> {
  let known: Set<string>
  try {
    known = new Set((await attempts(app)).map((a) => a.id))
  } catch (err) {
    return { outcome: 'not_restarted', detail: errorText(err) }
  }
  let failure: unknown
  try {
    await restartApp(app)
  } catch (err) {
    if (definite(err)) {
      return { outcome: 'not_restarted', detail: errorText(err) }
    }
    failure = err
  }
  const attempt = await attempts(app).then(
    (list) => list.find((a) => !known.has(a.id) && a.source === 'restart'),
    () => undefined,
  )
  if (!attempt) {
    return { outcome: 'restart_unclear', detail: errorText(failure) }
  }
  return followRestart(app, attempt.id)
}

// ref: d35ec088f8fd
