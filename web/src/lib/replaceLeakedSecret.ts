// Replaces a leaked app secret from its finding, same order of checks as the CLI's leaks --replace.
// The new value is only ever an argument and one request body: never cached, logged or put in an error.

import { fetchApp, restartApp } from '../queries/apps'
import { fetchDeployAttemptsPage } from '../queries/deployAttempts'
import type { BoundEnvEntry } from '../queries/envProtection'
import type { RotationPolicy } from '../queries/secretRotation'
import { fetchSecretKeys } from '../queries/secrets'
import type { SecretLeak } from '../queries/secretLeaks'
import { fetchProject } from '../queries/projects'
import { scopePath, type SharedEnvScope } from '../queries/sharedEnv'
import type { DeployAttempt } from '../types/deployAttempt'
import type { GlobalEnvironment } from '../types/environment'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const POLL_MS = Number(import.meta.env.VITE_LEAK_REPLACE_POLL_MS) || 2_000
const WAIT_LIMIT_MS =
  Number(import.meta.env.VITE_LEAK_REPLACE_TIMEOUT_MS) || 600_000

export const PREVIOUS_SUFFIX = '_PREVIOUS'

export type RefusalReason =
  | 'not_found'
  | 'dismissed'
  | 'shape'
  | 'previous'
  | 'vault'
  | 'database'
  | 'linked'
  | 'shared'
  | 'elsewhere'
  | 'locked'
  | 'build_time'
  | 'stopped'
  | 'kubernetes'
  | 'app_protected'

export interface Refusal {
  reason: RefusalReason
  /** The database, bucket or scope the reason names. */
  source?: string
}

/** Shown before the run. The server decides, since some callers may go ahead. */
export interface PlanWarning {
  reason: 'stack' | 'env_protected' | 'env_unknown'
  /** The stack that manages the app. */
  source?: string
}

export interface LeakPlan {
  findingId: string
  key: string
  updatedAt: string
  /** Absent when no rotation policy says; the server's default applies. */
  graceHours?: number
  warnings: PlanWarning[]
}

export type PlanResult =
  | { plan: LeakPlan; refusal?: undefined }
  | { plan?: undefined; refusal: Refusal }

export type StepId = 'save' | 'restart' | 'health' | 'close'
export type StepState = 'running' | 'done' | 'failed' | 'unclear'
export type OnStep = (step: StepId, state: StepState) => void

export type Outcome =
  | 'closed'
  | 'refused'
  | 'changed'
  | 'same_value'
  | 'save_refused'
  | 'save_unclear'
  | 'not_restarted'
  | 'restart_unclear'
  | 'health_unclear'
  | 'timeout'
  | 'restart_failed'
  | 'still_printed'
  | 'not_closed'
  | 'close_unclear'

/** What a second read found after an answer that did not settle the question. */
export type ReadBack =
  'stored' | 'unchanged' | 'recorded' | 'missing' | 'closed' | 'open' | 'failed'

/** The deploy record of the restart this run asked for. */
export interface RestartDeploy {
  id: string
  startedAt: string
}

export interface RunResult {
  outcome: Outcome
  detail?: string
  refusal?: Refusal
  readBack?: ReadBack
  previousExpiresAt?: string
  deploy?: RestartDeploy
}

// Kept outside React: a run goes on after its dialog, or the whole page, is gone.
let runs: ReadonlySet<string> = new Set()
const runListeners = new Set<() => void>()

export const runKey = (app: string, findingId: string) => `${app}/${findingId}`

export const activeRuns = () => runs

export function subscribeRuns(listener: () => void): () => void {
  runListeners.add(listener)
  return () => {
    runListeners.delete(listener)
  }
}

function setRuns(next: ReadonlySet<string>) {
  runs = next
  for (const listener of runListeners) listener()
}

/** Marks the finding as running until the action settles. */
export async function trackRun(
  app: string,
  findingId: string,
  action: () => Promise<RunResult>,
): Promise<RunResult> {
  const key = runKey(app, findingId)
  setRuns(new Set(runs).add(key))
  try {
    return await action()
  } finally {
    setRuns(new Set([...runs].filter((k) => k !== key)))
  }
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

const errorText = (err: unknown) => (err instanceof Error ? err.message : '')

const isSameScopeId = (s: {
  scope: SharedEnvScope
  id: string | undefined
}): s is { scope: SharedEnvScope; id: string } => Boolean(s.id)

// A scope the caller may not read is skipped: it only changes which refusal is shown.
async function sharedScopeOf(
  key: string,
  environmentId: string | undefined,
  projectId: string | undefined,
): Promise<SharedEnvScope | undefined> {
  const orgId = projectId
    ? await fetchProject(projectId).then(
        (p) => p.org_id,
        () => undefined,
      )
    : undefined
  const scopes = [
    { scope: 'environment' as const, id: environmentId },
    { scope: 'project' as const, id: projectId },
    { scope: 'organization' as const, id: orgId },
  ].filter(isSameScopeId)
  for (const { scope, id } of scopes) {
    const keys = await apiRequest<string[] | null>(
      `${scopePath(scope, id)}/env/secrets`,
      { fallbackMessage: 'list shared secrets failed' },
    ).catch(() => null)
    if (keys?.includes(key)) return scope
  }
  return undefined
}

async function graceHoursOf(app: string, key: string) {
  const policies = await apiRequest<RotationPolicy[] | null>(
    `${appPath(app)}/secret-rotation`,
    { fallbackMessage: 'list rotation policies failed' },
  ).catch(() => null)
  return policies?.find((p) => p.key === key)?.grace_hours
}

async function planWarnings(
  stack: string | undefined,
  environmentId: string | undefined,
): Promise<PlanWarning[]> {
  const warnings: PlanWarning[] = []
  if (stack) warnings.push({ reason: 'stack', source: stack })
  if (environmentId) {
    const envs = await apiRequest<GlobalEnvironment[] | null>(
      '/api/v1/environments',
      { fallbackMessage: 'list environments failed' },
    ).catch(() => null)
    const env = envs?.find((e) => e.id === environmentId)
    if (!env) warnings.push({ reason: 'env_unknown' })
    else if (env.protected) warnings.push({ reason: 'env_protected' })
  }
  return warnings
}

const refuse = (reason: RefusalReason, source?: string): PlanResult => ({
  refusal: { reason, source },
})

/** Reads everything fresh. Throws when a check that can refuse has no answer, so nothing is allowed on a guess. */
export async function loadLeakPlan(
  app: string,
  findingId: string,
): Promise<PlanResult> {
  const leaks = await apiRequest<
    (SecretLeak & { dismissed_at?: string })[] | null
  >(`${appPath(app)}/secret-leaks?include_dismissed=true`, {
    fallbackMessage: 'load secret findings failed',
  })
  const leak = leaks?.find((l) => l.id === findingId)
  if (!leak) return refuse('not_found')
  if (leak.dismissed_at) return refuse('dismissed')
  if (leak.kind === 'shape') return refuse('shape')
  const key = leak.name
  if (key.endsWith(PREVIOUS_SUFFIX)) return refuse('previous')

  const [detail, secrets, bound] = await Promise.all([
    fetchApp(app),
    fetchSecretKeys(app),
    apiRequest<BoundEnvEntry[] | null>(`${appPath(app)}/env/bound`, {
      fallbackMessage: 'load linked variables failed',
    }),
  ])
  // External references and links win over the app's own secret at container start.
  if (detail.vault_env && key in detail.vault_env) return refuse('vault')
  const link = bound?.find((b) => b.key === key)
  if (link) {
    return refuse(
      link.source === 'database' ? 'database' : 'linked',
      link.source_name,
    )
  }
  const secret = secrets.find((s) => s.key === key)
  if (!secret || !detail.secret_env?.includes(key)) {
    const scope = await sharedScopeOf(
      key,
      detail.environment_id,
      detail.project_id,
    )
    return scope ? refuse('shared', scope) : refuse('elsewhere')
  }
  if (secret.locked) return refuse('locked')
  if (secret.buildTime) return refuse('build_time')
  if (detail.suspended) return refuse('stopped')
  if (detail.target) return refuse('kubernetes')

  const protection = await apiRequest<{ protected: boolean }>(
    `${appPath(app)}/protection`,
    { fallbackMessage: 'check app protection failed' },
  )
  if (protection.protected) return refuse('app_protected')
  return {
    plan: {
      findingId,
      key,
      updatedAt: secret.updatedAt,
      graceHours: await graceHoursOf(app, key),
      warnings: await planWarnings(
        detail.managed_by_stack,
        detail.environment_id,
      ),
    },
  }
}

// A server answer below 500 is a definite no; anything else may or may not have happened.
function definite(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status < 500 &&
    err.status !== 408 &&
    err.status !== 429
  )
}

async function newestAttempts(app: string): Promise<DeployAttempt[]> {
  return (await fetchDeployAttemptsPage(app)).attempts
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
      if (!seen || definite(err)) throw err
    }
    if (Date.now() >= deadline) return undefined
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
}

async function readFinding(app: string, findingId: string): Promise<ReadBack> {
  try {
    const leaks = await apiRequest<
      { id: string; dismissed_at?: string }[] | null
    >(`${appPath(app)}/secret-leaks?include_dismissed=true`, {
      fallbackMessage: 'load secret findings failed',
    })
    const leak = leaks?.find((l) => l.id === findingId)
    if (!leak) return 'failed'
    return leak.dismissed_at ? 'closed' : 'open'
  } catch {
    return 'failed'
  }
}

/** Waits for this restart's deploy, then asks the server to close the finding. */
export async function followRestart(
  app: string,
  findingId: string,
  deploy: RestartDeploy,
  onStep: OnStep,
): Promise<RunResult> {
  onStep('health', 'running')
  let outcome: DeployAttempt['outcome']
  try {
    outcome = await waitForOutcome(app, deploy.id)
  } catch (err) {
    onStep('health', 'unclear')
    return { outcome: 'health_unclear', detail: errorText(err), deploy }
  }
  if (!outcome) {
    onStep('health', 'unclear')
    return { outcome: 'timeout', deploy }
  }
  if (outcome !== 'healthy') {
    onStep('health', 'failed')
    return { outcome: 'restart_failed', detail: outcome }
  }
  onStep('health', 'done')

  onStep('close', 'running')
  try {
    // The server checks its logs since the restart began before it closes.
    await apiRequest(
      `${appPath(app)}/secret-leaks/${encodeURIComponent(findingId)}/dismiss`,
      {
        method: 'POST',
        body: { resolved_since: deploy.startedAt },
        fallbackMessage: 'close finding failed',
      },
    )
  } catch (err) {
    const code = err instanceof ApiError ? err.code : undefined
    if (code === 'secret_seen_again') {
      onStep('close', 'failed')
      return { outcome: 'still_printed' }
    }
    if (definite(err) || code === 'secret_leaks_unchecked') {
      onStep('close', 'failed')
      return { outcome: 'not_closed', detail: errorText(err), deploy }
    }
    onStep('close', 'unclear')
    return {
      outcome: 'close_unclear',
      detail: errorText(err),
      readBack: await readFinding(app, findingId),
      deploy,
    }
  }
  onStep('close', 'done')
  return { outcome: 'closed' }
}

/** Restarts the app and follows the deploy record of that restart, never an older one. */
export async function restartAndClose(
  app: string,
  findingId: string,
  onStep: OnStep,
): Promise<RunResult> {
  onStep('restart', 'running')
  let known: Set<string>
  try {
    known = new Set((await newestAttempts(app)).map((a) => a.id))
  } catch (err) {
    onStep('restart', 'failed')
    return { outcome: 'not_restarted', detail: errorText(err) }
  }
  const findNew = async () =>
    (await newestAttempts(app)).find(
      (a) => !known.has(a.id) && a.source === 'restart',
    )
  try {
    await restartApp(app)
  } catch (err) {
    if (definite(err)) {
      onStep('restart', 'failed')
      return { outcome: 'not_restarted', detail: errorText(err) }
    }
    onStep('restart', 'unclear')
    const readBack = await findNew().then(
      (a): ReadBack => (a ? 'recorded' : 'missing'),
      (): ReadBack => 'failed',
    )
    return { outcome: 'restart_unclear', detail: errorText(err), readBack }
  }
  let attempt: DeployAttempt | undefined
  try {
    attempt = await findNew()
  } catch (err) {
    onStep('restart', 'unclear')
    return {
      outcome: 'restart_unclear',
      detail: errorText(err),
      readBack: 'failed',
    }
  }
  if (!attempt) {
    onStep('restart', 'unclear')
    return { outcome: 'restart_unclear', readBack: 'missing' }
  }
  onStep('restart', 'done')
  return followRestart(
    app,
    findingId,
    { id: attempt.id, startedAt: attempt.started_at },
    onStep,
  )
}

type Stored =
  { ok: true; previousExpiresAt?: string } | { ok: false; result: RunResult }

async function storeValue(
  app: string,
  plan: LeakPlan,
  value: string,
): Promise<Stored> {
  try {
    const policy = await apiRequest<RotationPolicy>(
      `${appPath(app)}/secrets/${encodeURIComponent(plan.key)}/rotate`,
      {
        method: 'POST',
        body: { value },
        fallbackMessage: 'replace secret failed',
      },
    )
    return { ok: true, previousExpiresAt: policy.previous_expires_at }
  } catch (err) {
    if (err instanceof ApiError && err.code === 'secret_same_value') {
      return { ok: false, result: { outcome: 'same_value' } }
    }
    // A message that repeats the value is dropped rather than shown.
    const text = errorText(err)
    const detail = text.includes(value) ? undefined : text
    if (err instanceof ApiError && err.status < 500) {
      return { ok: false, result: { outcome: 'save_refused', detail } }
    }
    const readBack = await fetchSecretKeys(app).then(
      (keys): ReadBack => {
        const now = keys.find((k) => k.key === plan.key)
        if (!now) return 'failed'
        return now.updatedAt === plan.updatedAt ? 'unchanged' : 'stored'
      },
      (): ReadBack => 'failed',
    )
    return {
      ok: false,
      result: { outcome: 'save_unclear', detail, readBack },
    }
  }
}

export async function replaceLeakedSecret(
  app: string,
  shown: LeakPlan,
  value: string,
  onStep: OnStep,
): Promise<RunResult> {
  onStep('save', 'running')
  // The dialog may have been open a long time: what it showed must still be true.
  let fresh: PlanResult
  try {
    fresh = await loadLeakPlan(app, shown.findingId)
  } catch (err) {
    onStep('save', 'failed')
    const text = errorText(err)
    return {
      outcome: 'save_refused',
      detail: text.includes(value) ? undefined : text,
    }
  }
  if (!fresh.plan) {
    onStep('save', 'failed')
    return { outcome: 'refused', refusal: fresh.refusal }
  }
  if (
    fresh.plan.updatedAt !== shown.updatedAt ||
    fresh.plan.key !== shown.key
  ) {
    onStep('save', 'failed')
    return { outcome: 'changed' }
  }
  const stored = await storeValue(app, fresh.plan, value)
  if (!stored.ok) {
    onStep(
      'save',
      stored.result.outcome === 'save_unclear' ? 'unclear' : 'failed',
    )
    return stored.result
  }
  onStep('save', 'done')
  const result = await restartAndClose(app, shown.findingId, onStep)
  return { ...result, previousExpiresAt: stored.previousExpiresAt }
}

// ref: 01ffd24e7c0b
