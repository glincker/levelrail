// Copies one plain config file of an app to other apps, one app at a time.

import { fetchAppFiles, type AppFile } from '../queries/appFiles'
import { restartApp } from '../queries/apps'
import type { DeployAttempt } from '../types/deployAttempt'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const POLL_MS = Number(import.meta.env.VITE_COPY_FILE_POLL_MS) || 3_000
const HEALTH_LIMIT_MS =
  Number(import.meta.env.VITE_COPY_FILE_TIMEOUT_MS) || 600_000

export interface SourceFile {
  path: string
  mode: string
  content: string
}

/** What a target app held at the path; null when it had no file there. */
export type Seen = { content: string; mode: string; secret: boolean } | null

export type TargetPlan = { app: string } & (
  | { seen: Seen; error?: undefined }
  | { seen?: undefined; error: string; halt?: boolean; notSent?: boolean }
)

export type PlanState =
  'new' | 'same' | 'different' | 'secret' | 'unread' | 'notSent'

export type CopyState =
  | 'waiting'
  | 'copied'
  | 'already'
  | 'refused'
  | 'unclear'
  | 'changed'
  | 'secret'
  | 'unread'
  | 'notSent'

export type RestartState =
  'needed' | 'restarting' | 'healthy' | 'refused' | 'unhealthy' | 'unknown'

export interface CopyResult {
  app: string
  state: CopyState
  restart?: RestartState
  message?: string
  /** A 401 or 429: nothing more is sent after this app. */
  halt?: boolean
}

export interface CopyChoices {
  copyMode: boolean
  restart: boolean
}

/** A secret or masked file has no readable text, so there is nothing safe to copy. */
export function isCopyable(file: AppFile): boolean {
  return !file.secret && !file.redacted
}

const message = (error: unknown) =>
  error instanceof Error ? error.message : String(error)

// An ended session or a rate limit would fail every later request too.
const endsRun = (error: unknown) =>
  error instanceof ApiError && (error.status === 401 || error.status === 429)

const serverRefused = (error: unknown) =>
  error instanceof ApiError && error.status < 500

async function readTarget(app: string, path: string): Promise<Seen> {
  const { files } = await fetchAppFiles(app)
  const file = (files ?? []).find((f) => f.path === path)
  if (!file) return null
  const secret = !isCopyable(file)
  // The server omits content for an empty file.
  return { content: file.content ?? '', mode: file.mode, secret }
}

export async function planTarget(
  app: string,
  path: string,
): Promise<TargetPlan> {
  try {
    return { app, seen: await readTarget(app, path) }
  } catch (error) {
    return { app, error: message(error), halt: endsRun(error) }
  }
}

/** Reads one app at a time; after a 401 or 429 the rest is not read. */
export async function planTargets(
  apps: string[],
  path: string,
  alive: () => boolean,
): Promise<TargetPlan[]> {
  const plans: TargetPlan[] = []
  let halted = false
  for (const app of apps) {
    if (!alive()) break
    const plan: TargetPlan = halted
      ? { app, error: '', notSent: true }
      : await planTarget(app, path)
    if (plan.seen === undefined && plan.halt) halted = true
    plans.push(plan)
  }
  return plans
}

const sameMode = (a: string, b: string) => parseInt(a, 8) === parseInt(b, 8)

function holds(seen: Seen, source: SourceFile, copyMode: boolean): boolean {
  return (
    seen !== null &&
    !seen.secret &&
    seen.content === source.content &&
    (!copyMode || sameMode(seen.mode, source.mode))
  )
}

export function planState(
  plan: TargetPlan,
  source: SourceFile,
  copyMode: boolean,
): PlanState {
  if (plan.seen === undefined) return plan.notSent ? 'notSent' : 'unread'
  if (plan.seen === null) return 'new'
  if (plan.seen.secret) return 'secret'
  return holds(plan.seen, source, copyMode) ? 'same' : 'different'
}

const unchangedSince = (before: Seen, now: Seen) =>
  before === null || now === null
    ? before === now
    : before.secret === now.secret &&
      before.content === now.content &&
      before.mode === now.mode

// Reads the target again right before the write; an unclear write is read, never resent.
async function writeTarget(
  source: SourceFile,
  app: string,
  seen: Seen,
  copyMode: boolean,
): Promise<CopyResult> {
  let now: Seen
  try {
    now = await readTarget(app, source.path)
  } catch (error) {
    return {
      app,
      state: 'unread',
      message: message(error),
      halt: endsRun(error),
    }
  }
  if (now?.secret) return { app, state: 'secret' }
  if (holds(now, source, copyMode)) return { app, state: 'already' }
  if (!unchangedSince(seen, now)) return { app, state: 'changed' }
  const mode = now && !copyMode ? now.mode : source.mode
  try {
    await apiRequest(`/api/v1/apps/${encodeURIComponent(app)}/files`, {
      method: 'PUT',
      body: {
        path: source.path,
        content: source.content,
        mode,
        secret: false,
      },
      fallbackMessage: 'save app file failed',
    })
    return { app, state: 'copied' }
  } catch (error) {
    if (serverRefused(error)) {
      return {
        app,
        state: 'refused',
        message: message(error),
        halt: endsRun(error),
      }
    }
    let after: Seen | undefined
    let halt = false
    try {
      after = await readTarget(app, source.path)
    } catch (readError) {
      halt = endsRun(readError)
    }
    if (after && holds(after, source, copyMode) && sameMode(after.mode, mode)) {
      return { app, state: 'copied' }
    }
    return { app, state: 'unclear', message: message(error), halt }
  }
}

function fetchDeploy(app: string, id: string): Promise<DeployAttempt> {
  return apiRequest<DeployAttempt>(
    `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(id)}`,
    { fallbackMessage: 'load deploy failed' },
  )
}

async function latestDeployId(app: string): Promise<string> {
  try {
    return (await fetchDeploy(app, 'latest')).id
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return ''
    throw error
  }
}

type Restarted = Pick<CopyResult, 'restart' | 'message' | 'halt'>

// Healthy only when the restart's own attempt says so; anything unknown is not.
async function restartAndWait(
  app: string,
  alive: () => boolean,
): Promise<Restarted> {
  let before: string
  try {
    before = await latestDeployId(app)
  } catch (error) {
    return {
      restart: 'refused',
      message: message(error),
      halt: endsRun(error),
    }
  }
  if (!alive()) return { restart: 'needed' }
  try {
    await restartApp(app)
  } catch (error) {
    return {
      restart: serverRefused(error) ? 'refused' : 'unhealthy',
      message: message(error),
      halt: endsRun(error),
    }
  }
  const deadline = Date.now() + HEALTH_LIMIT_MS
  let id = ''
  while (alive()) {
    try {
      if (!id) {
        const latest = await latestDeployId(app)
        if (latest !== before) id = latest
      }
      if (id) {
        const deploy = await fetchDeploy(app, id)
        if (deploy.outcome === 'healthy') return { restart: 'healthy' }
        if (deploy.outcome && deploy.outcome !== 'in_progress') {
          return {
            restart: 'unhealthy',
            message: deploy.outcome_reason ?? deploy.outcome,
          }
        }
      }
    } catch (error) {
      // Other failed polls are retried until the limit.
      if (endsRun(error)) {
        return { restart: 'unknown', message: message(error), halt: true }
      }
    }
    if (Date.now() >= deadline) break
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
  return { restart: 'unhealthy' }
}

export async function copyToApps(
  source: SourceFile,
  targets: { app: string; seen: Seen }[],
  choices: CopyChoices,
  onProgress: (results: CopyResult[]) => void,
  alive: () => boolean,
): Promise<void> {
  const results: CopyResult[] = targets.map(({ app }) => ({
    app,
    state: 'waiting',
  }))
  const report = (index: number, result: CopyResult) => {
    results[index] = result
    onProgress([...results])
  }
  onProgress([...results])
  let stopped = false
  for (const [index, { app, seen }] of targets.entries()) {
    if (!alive()) return
    if (stopped) {
      report(index, { app, state: 'notSent' })
      continue
    }
    const result = await writeTarget(source, app, seen, choices.copyMode)
    if (result.state === 'copied') result.restart = 'needed'
    if (
      choices.restart &&
      result.state === 'copied' &&
      !result.halt &&
      alive()
    ) {
      report(index, { ...result, restart: 'restarting' })
      Object.assign(result, await restartAndWait(app, alive))
      stopped = result.restart === 'unhealthy'
    }
    if (result.halt) stopped = true
    // With restarts on, an unclear write may leave an app nobody is watching.
    if (choices.restart && result.state === 'unclear') stopped = true
    report(index, result)
  }
}

// ref: abe1e4a8b5ce
