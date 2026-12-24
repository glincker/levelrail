import { fetchApp, restartApp } from '../queries/apps'
import { fetchDeployAttempts } from '../queries/deployAttempts'
import type { SharedKeyUsage } from '../queries/sharedEnvUsage'
import type { DeployAttempt } from '../types/deployAttempt'
import type { GlobalEnvironment } from '../types/environment'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const POLL_MS = Number(import.meta.env.VITE_SHARED_ENV_APPLY_POLL_MS) || 2_000
const WAIT_LIMIT_MS =
  Number(import.meta.env.VITE_SHARED_ENV_APPLY_TIMEOUT_MS) || 600_000

const BUILD_TIME_KEY = /^(NEXT_PUBLIC_|VITE_)/

export interface KeyChanges {
  changed: string[]
  removed: string[]
}

/** What a save left running on the old value. */
export interface ApplyOffer {
  apps: string[]
  /** At least this many apps the user cannot read also use a changed key. */
  hidden: number
  /** Changed keys a restart does not apply. */
  buildKeys: string[]
}

export const EMPTY_OFFER: ApplyOffer = { apps: [], hidden: 0, buildKeys: [] }

export type AppApplyState =
  | 'waiting'
  | 'restarting'
  | 'healthy'
  | 'skipped_stopped'
  | 'skipped_protected'
  | 'refused'
  | 'failed'
  | 'not_restarted'

export type AppApplyReason =
  | 'environment'
  | 'environments'
  | 'app'
  | 'noRecord'
  | 'timeout'
  | 'unhealthy'
  | 'stoppedAfter'

export interface AppApply {
  app: string
  state: AppApplyState
  reason?: AppApplyReason
  /** What the server said, the deploy outcome, or the app that failed. */
  detail?: string
}

export function changedKeys(
  before: Record<string, string>,
  after: Record<string, string>,
): KeyChanges {
  const old = new Map(Object.entries(before))
  const next = new Map(Object.entries(after))
  const removed = [...old.keys()].filter((k) => !next.has(k))
  const written = [...next.keys()].filter((k) => old.get(k) !== next.get(k))
  return { changed: [...written, ...removed], removed }
}

/** A removed key has no usage after the save, so its apps come from before. */
export function buildOffer(
  { changed, removed }: KeyChanges,
  before: SharedKeyUsage[],
  after: SharedKeyUsage[],
): ApplyOffer {
  const gone = new Set(removed)
  const used = changed.flatMap((key) => {
    const usage = (gone.has(key) ? before : after).find((u) => u.key === key)
    return usage ? [usage] : []
  })
  return {
    apps: [...new Set(used.flatMap((u) => u.apps))].sort(),
    hidden: Math.max(0, ...used.map((u) => u.hidden_apps)),
    buildKeys: used.map((u) => u.key).filter((k) => BUILD_TIME_KEY.test(k)),
  }
}

export function mergeOffers(a: ApplyOffer, b: ApplyOffer): ApplyOffer {
  return {
    apps: [...new Set([...a.apps, ...b.apps])].sort(),
    hidden: Math.max(a.hidden, b.hidden),
    buildKeys: [...new Set([...a.buildKeys, ...b.buildKeys])].sort(),
  }
}

/** Apps the run did not apply the change to and that are worth another try. */
export function leftApps(results: AppApply[]): string[] {
  return results
    .filter((r) => ['failed', 'not_restarted', 'refused'].includes(r.state))
    .map((r) => r.app)
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

const errorText = (err: unknown) => (err instanceof Error ? err.message : '')

async function protectedByEnvironment(): Promise<Map<string, boolean>> {
  const envs = await apiRequest<GlobalEnvironment[] | null>(
    '/api/v1/environments',
    { fallbackMessage: 'list environments failed' },
  )
  return new Map((envs ?? []).map((e) => [e.id, e.protected]))
}

// Returns the deploy record of this restart, never an older one.
async function restartForDeploy(app: string): Promise<string | undefined> {
  const known = new Set((await fetchDeployAttempts(app)).map((a) => a.id))
  await restartApp(app)
  const after = await fetchDeployAttempts(app)
  return after.find((a) => !known.has(a.id) && a.source === 'restart')?.id
}

function transient(err: unknown): boolean {
  return !(
    err instanceof ApiError &&
    err.status < 500 &&
    err.status !== 408 &&
    err.status !== 429
  )
}

/** Resolves to the final outcome, or undefined when the time limit passed. */
async function waitForOutcome(
  app: string,
  id: string,
): Promise<DeployAttempt['outcome']> {
  const deadline = Date.now() + WAIT_LIMIT_MS
  let seen = false
  for (;;) {
    try {
      const deploy = await apiRequest<DeployAttempt>(
        `${appPath(app)}/deploys/${encodeURIComponent(id)}`,
        { fallbackMessage: 'load deploy failed' },
      )
      seen = true
      if (deploy.outcome && deploy.outcome !== 'in_progress') {
        return deploy.outcome
      }
    } catch (err) {
      if (!seen || !transient(err)) throw err
    }
    if (Date.now() >= deadline) return undefined
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
}

// Same order of checks as the CLI's shared-env --apply.
async function applyToApp(
  name: string,
  envs: Map<string, boolean>,
  onRestart: () => void,
): Promise<AppApply> {
  const result = (
    state: AppApplyState,
    reason?: AppApplyReason,
    detail?: string,
  ): AppApply => ({ app: name, state, reason, detail })
  try {
    const app = await fetchApp(name)
    // An environment the caller cannot see is treated as protected.
    if (app.environment_id && envs.get(app.environment_id) !== false) {
      return result('skipped_protected', 'environment')
    }
    if (app.suspended) return result('skipped_stopped')
    const protection = await apiRequest<{ protected: boolean }>(
      `${appPath(name)}/protection`,
      { fallbackMessage: 'check app protection failed' },
    )
    if (protection.protected) return result('skipped_protected', 'app')
    onRestart()
    let id: string | undefined
    try {
      id = await restartForDeploy(name)
    } catch (err) {
      const refused =
        err instanceof ApiError && (err.status === 409 || err.status === 423)
      return result(refused ? 'refused' : 'failed', undefined, errorText(err))
    }
    if (!id) return result('failed', 'noRecord')
    const outcome = await waitForOutcome(name, id)
    if (!outcome) return result('failed', 'timeout')
    if (outcome !== 'healthy') return result('failed', 'unhealthy', outcome)
    return result('healthy')
  } catch (err) {
    return result('failed', undefined, errorText(err))
  }
}

/**
 * Restarts apps one at a time and stops at the first that does not come back
 * healthy. shouldStop ends the run before the next app.
 */
export async function runSharedEnvApply(
  apps: string[],
  onChange: (results: AppApply[]) => void,
  shouldStop: () => boolean,
): Promise<AppApply[]> {
  let results: AppApply[] = apps.map((app) => ({ app, state: 'waiting' }))
  const set = (next: AppApply) => {
    results = results.map((r) => (r.app === next.app ? next : r))
    onChange(results)
  }
  onChange(results)

  let envs: Map<string, boolean>
  try {
    envs = await protectedByEnvironment()
  } catch (err) {
    for (const app of apps) {
      set({
        app,
        state: 'not_restarted',
        reason: 'environments',
        detail: errorText(err),
      })
    }
    return results
  }

  let failed = ''
  for (const app of apps) {
    if (shouldStop()) break
    if (failed) {
      set({
        app,
        state: 'not_restarted',
        reason: 'stoppedAfter',
        detail: failed,
      })
      continue
    }
    const done = await applyToApp(app, envs, () => {
      set({ app, state: 'restarting' })
    })
    set(done)
    if (done.state === 'failed') failed = app
  }
  return results
}

// ref: 5407238b3e1a
