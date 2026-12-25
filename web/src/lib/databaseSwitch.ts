import { fetchAppContainers } from '../queries/appContainers'
import { fetchApp, restartApp } from '../queries/apps'
import { fetchAppStatus } from '../queries/appStatus'
import { applyPending, fetchPendingChanges } from '../queries/appTimeline'
import { fetchCloneRestores } from '../queries/cloneRestore'
import {
  fetchDatabaseLinks,
  replaceDatabaseLink,
  type DatabaseLink,
} from '../queries/databaseLinks'
import { fetchDatabase, fetchDatabaseStatus } from '../queries/databases'
import type { ComposeStack } from '../types/compose'
import type { DatabaseResource } from '../types/databaseDetail'
import type { DeployAttempt } from '../types/deployAttempt'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

// Read per call so a changed value applies without a reload of the module.
const pollMs = () =>
  Number(import.meta.env.VITE_DATABASE_SWITCH_POLL_MS) || 3_000
const rolloutLimitMs = () =>
  Number(import.meta.env.VITE_DATABASE_SWITCH_TIMEOUT_MS) || 300_000
const callLimitMs = () =>
  Number(import.meta.env.VITE_DATABASE_SWITCH_CALL_TIMEOUT_MS) || 120_000

const RUNS_TO_COMPLETION = /^(no|on-failure(:.*)?)$/

export type SwitchReason =
  | 'same'
  | 'engines'
  | 'oldServer'
  | 'notProvisioned'
  | 'targetStopped'
  | 'targetNotReady'
  | 'restoreUnfinished'
  | 'notLinked'
  | 'selectedBlocked'
  | 'changed'
  | 'nowBlocked'
  | 'cannotRestart'
  | 'unreadable'
  | 'linkFailed'
  | 'noNetwork'
  | 'restartFailed'
  | 'noRestart'
  | 'deployFailed'
  | 'timeout'

export interface SwitchDetails {
  from?: string
  to?: string
  app?: string
  envVar?: string
  status?: string
  fromEngine?: string
  toEngine?: string
  blocked?: Blocked
  /** What the server or the browser said. */
  cause?: unknown
}

export class DatabaseSwitchError extends Error {
  readonly reason: SwitchReason
  readonly details: SwitchDetails
  constructor(reason: SwitchReason, details: SwitchDetails = {}) {
    super(reason)
    this.name = 'DatabaseSwitchError'
    this.reason = reason
    this.details = details
  }
}

export interface Blocked {
  code: 'managed' | 'oneShot' | 'stopped' | 'compose' | 'pending'
  /** Stack name, or the names of what waits to be applied. */
  detail?: string
}

export interface SwitchLink {
  envVar: string
  field: string
  kind: string
}

export interface SwitchApp {
  app: string
  links: SwitchLink[]
  blocked?: Blocked
}

export interface SwitchEnd {
  name: string
  instanceId: string
  engine: string
  version: string
  nodeId: string
}

export type SwitchWarning = 'noRestore' | 'versions' | 'backupSchedule'

export interface SwitchPlan {
  from: SwitchEnd
  to: SwitchEnd
  apps: SwitchApp[]
  warnings: SwitchWarning[]
  /** Changes when the databases, a link or a warning changes. */
  id: string
}

export interface LinkRef {
  app: string
  envVar: string
}

export type SwitchState =
  | 'waiting'
  | 'moving'
  | 'moved'
  | 'unverified'
  | 'failed'
  | 'notStarted'
  | 'blocked'

/** What a failed app was left as. */
export type UndoOutcome =
  | 'untouched'
  | 'restored'
  | 'pendingChange'
  | 'restartNeeded'
  /** An unanswered move may still land, so the variable must be checked first. */
  | 'mayChange'
  | 'stuck'

/** Where a link points, read again after a failure. */
export interface ObservedLink {
  envVar: string
  on: 'from' | 'to' | 'unknown'
}

export interface SwitchAppResult {
  app: string
  state: SwitchState
  blocked?: Blocked
  error?: DatabaseSwitchError
  undo?: UndoOutcome
  observed?: ObservedLink[]
}

export interface SwitchResult {
  apps: SwitchAppResult[]
  /** Exactly the links that were moved, the selection for going back. */
  moved: LinkRef[]
}

/** An answer that rules out the request took effect; any other failure is ambiguous. */
function refusedByServer(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status >= 400 &&
    err.status < 500 &&
    err.status !== 408
  )
}

function unsupported(err: unknown): boolean {
  return refusedByServer(err) || (err instanceof ApiError && err.status === 501)
}

// A call that outlives the limit counts as unanswered: it may still take effect.
function bounded<T>(
  work: Promise<T>,
  ms: number,
  late: () => Error,
): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(late())
    }, ms)
    work.then(resolve, reject).finally(() => {
      clearTimeout(timer)
    })
  })
}

const call = <T>(work: Promise<T>) =>
  bounded(work, callLimitMs(), () => new Error('no answer in time'))

// A write is also cancelled at the limit, so it is less likely to land after the undo.
function write<T>(start: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const controller = new AbortController()
  return bounded(start(controller.signal), callLimitMs(), () => {
    controller.abort()
    return new Error('no answer in time')
  })
}

const sleep = () => new Promise((resolve) => setTimeout(resolve, pollMs()))

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

type Database = DatabaseResource & { instance_id?: string }

async function checkTarget(db: Database) {
  const to = db.name
  if (db.provision_state) {
    throw new DatabaseSwitchError('notProvisioned', {
      to,
      status: db.provision_state,
    })
  }
  if (db.suspended || db.sleeping) {
    throw new DatabaseSwitchError('targetStopped', { to })
  }
  const conditions = await fetchDatabaseStatus(to)
  if (!conditions.some((c) => c.Type === 'Ready' && c.Status === 'True')) {
    throw new DatabaseSwitchError('targetNotReady', { to })
  }
}

// A restore into the target that did not succeed means its data is not complete.
async function restoreRelated(from: string, to: string): Promise<boolean> {
  for (const [source, target] of [
    [from, to],
    [to, from],
  ] as const) {
    // Newest first, so the first match is the current state.
    const row = (await fetchCloneRestores(source)).find(
      (r) => r.new_database_name === target,
    )
    if (!row) continue
    if (row.status === 'succeeded') return true
    if (target === to) {
      throw new DatabaseSwitchError('restoreUnfinished', {
        to,
        status: row.status,
      })
    }
  }
  return false
}

// A compose service is named "<stack>-<key>", so only the app's own name prefixes can be its stack.
async function composeStackOf(app: string): Promise<string> {
  const parts = app.split('-')
  for (let n = parts.length; n > 0; n--) {
    const candidate = parts.slice(0, n).join('-')
    if (!candidate) continue
    try {
      const stack = await apiRequest<ComposeStack>(
        `${appPath(candidate)}/compose`,
        { fallbackMessage: 'load compose stack failed' },
      )
      // The server answers for a plain app too: itself as the only service, with no revision.
      if (!stack.revision && candidate === app) continue
      if (stack.services.some((s) => s.name === app)) return candidate
    } catch (err) {
      const notAStack =
        err instanceof ApiError && [404, 501].includes(err.status)
      if (!notAStack) throw err
    }
  }
  return ''
}

async function blockedReason(name: string): Promise<Blocked | undefined> {
  const app = await fetchApp(name)
  if (app.managed_by_stack) {
    return { code: 'managed', detail: app.managed_by_stack }
  }
  // Restarting it would run its job again.
  if (RUNS_TO_COMPLETION.test(app.health?.restart ?? '')) {
    return { code: 'oneShot' }
  }
  if (app.suspended) return { code: 'stopped' }
  const stack = await composeStackOf(name)
  if (stack) return { code: 'compose', detail: stack }
  const pending = await fetchPendingChanges(name)
  if (!pending) throw new DatabaseSwitchError('oldServer')
  if (!pending.pending) return undefined
  const detail = pending.changes
    .map((c) => `${c.kind} ${[...(c.keys ?? [])].sort().join(', ')}`.trim())
    .join('; ')
  return { code: 'pending', detail }
}

function selectLinks(
  links: DatabaseLink[],
  only: LinkRef[] | undefined,
  from: string,
): DatabaseLink[] {
  if (!only?.length) return links
  const matches = (l: DatabaseLink, want: LinkRef) =>
    l.app === want.app && l.env_var === want.envVar
  for (const want of only) {
    if (!links.some((l) => matches(l, want))) {
      throw new DatabaseSwitchError('notLinked', {
        from,
        app: want.app,
        envVar: want.envVar,
      })
    }
  }
  return links.filter((l) => only.some((want) => matches(l, want)))
}

/** Reads everything the switch depends on and refuses what cannot work. Changes nothing. */
export async function planDatabaseSwitch(
  from: string,
  to: string,
  only?: LinkRef[],
): Promise<SwitchPlan> {
  if (from === to) throw new DatabaseSwitchError('same', { from, to })
  const src: Database = await fetchDatabase(from)
  const dst: Database = await fetchDatabase(to)
  if (src.engine !== dst.engine) {
    throw new DatabaseSwitchError('engines', {
      from,
      to,
      fromEngine: src.engine,
      toEngine: dst.engine,
    })
  }
  if (!src.instance_id || !dst.instance_id) {
    throw new DatabaseSwitchError('oldServer')
  }
  await checkTarget(dst)
  const warnings: SwitchWarning[] = []
  if (!(await restoreRelated(from, to))) warnings.push('noRestore')
  if (src.version !== dst.version) warnings.push('versions')
  if (src.backup_schedule && !dst.backup_schedule) {
    warnings.push('backupSchedule')
  }

  const apps: SwitchApp[] = []
  for (const l of selectLinks(await fetchDatabaseLinks(from), only, from)) {
    if (!l.kind) throw new DatabaseSwitchError('oldServer')
    let app = apps[apps.length - 1]
    // The list is sorted by app.
    if (app?.app !== l.app) {
      app = { app: l.app, links: [] }
      apps.push(app)
    }
    // The server replaces both records when an app stores the same variable twice.
    if (!app.links.some((o) => o.envVar === l.env_var && o.field === l.field)) {
      app.links.push({ envVar: l.env_var, field: l.field, kind: l.kind })
    }
  }
  for (const app of apps) {
    app.blocked = await blockedReason(app.app)
    if (app.blocked && only?.length) {
      throw new DatabaseSwitchError('selectedBlocked', {
        app: app.app,
        blocked: app.blocked,
      })
    }
  }
  const end = (db: Database): SwitchEnd => ({
    name: db.name,
    instanceId: db.instance_id ?? '',
    engine: db.engine,
    version: db.version,
    nodeId: db.node_id ?? '',
  })
  const plan = { from: end(src), to: end(dst), apps, warnings }
  return {
    ...plan,
    id: JSON.stringify([plan.from, plan.to, plan.apps, plan.warnings]),
  }
}

/** Apps linked to `to` that have not restarted since, as a closed tab leaves them. */
export async function findUnrestarted(to: string): Promise<string[]> {
  const links = await fetchDatabaseLinks(to)
  const out: string[] = []
  for (const app of new Set(links.map((l) => l.app))) {
    const vars = links.filter((l) => l.app === app).map((l) => l.env_var)
    const pending = await fetchPendingChanges(app)
    const waits = pending?.changes.some(
      (c) =>
        c.kind === 'env' &&
        (!c.keys?.length || c.keys.some((k) => vars.includes(k))),
    )
    if (pending?.pending && waits) out.push(app)
  }
  return out
}

function fetchDeploy(app: string, id: string): Promise<DeployAttempt> {
  return apiRequest<DeployAttempt>(
    `${appPath(app)}/deploys/${encodeURIComponent(id)}`,
    { fallbackMessage: 'load deploy failed' },
  )
}

async function latestDeployId(app: string): Promise<string> {
  try {
    return (await fetchDeploy(app, 'latest')).id
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return ''
    throw err
  }
}

/** Null when this server cannot list containers. */
async function runningContainers(app: string): Promise<Set<string> | null> {
  try {
    const containers = await fetchAppContainers(app)
    return new Set(
      containers.filter((c) => c.state === 'running').map((c) => c.name),
    )
  } catch (err) {
    if (unsupported(err)) return null
    throw err
  }
}

async function appReady(app: string): Promise<boolean> {
  try {
    const { conditions } = await fetchAppStatus(app)
    return !conditions.some((c) => c.Type === 'Ready' && c.Status !== 'True')
  } catch (err) {
    return unsupported(err)
  }
}

async function hasNewContainer(app: string, before: Set<string>) {
  const containers = await fetchAppContainers(app).catch(() => [])
  return containers.some(
    (c) =>
      c.state === 'running' &&
      !before.has(c.name) &&
      ['', 'none', 'healthy'].includes(c.health?.status ?? ''),
  )
}

// An older pass can report the deploy healthy, so wait for a container that did not run before.
async function waitForRollout(
  app: string,
  prior: string,
  before: Set<string> | null,
  deadline: number,
): Promise<boolean> {
  const next = async () => {
    if (Date.now() >= deadline)
      throw new DatabaseSwitchError('timeout', { app })
    await sleep()
  }
  const id = await latestDeployId(app)
  if (id === prior) throw new DatabaseSwitchError('noRestart', { app })
  for (;;) {
    const deploy = await fetchDeploy(app, id).catch((err: unknown) => {
      if (refusedByServer(err)) throw err
      return undefined
    })
    if (deploy?.outcome === 'healthy') break
    if (deploy?.outcome && deploy.outcome !== 'in_progress') {
      throw new DatabaseSwitchError('deployFailed', {
        app,
        cause: new Error(deploy.outcome_reason ?? deploy.outcome),
      })
    }
    await next()
  }
  for (;;) {
    if (await appReady(app)) {
      if (!before) return false
      if (await hasNewContainer(app, before)) return true
    }
    await next()
  }
}

// Covers a move whose answer was lost and that never took effect.
async function stillLinked(database: string, app: string, link: SwitchLink) {
  const links = await call(fetchDatabaseLinks(database)).catch(() => [])
  return links.some(
    (l) => l.app === app && l.env_var === link.envVar && l.field === link.field,
  )
}

async function observeLinks(
  plan: SwitchPlan,
  app: SwitchApp,
): Promise<ObservedLink[]> {
  const read = (name: string) =>
    call(fetchDatabaseLinks(name)).catch(() => [] as DatabaseLink[])
  const [from, to] = await Promise.all([
    read(plan.from.name),
    read(plan.to.name),
  ])
  return app.links.map((link) => {
    const has = (links: DatabaseLink[]) =>
      links.some(
        (l) =>
          l.app === app.app &&
          l.env_var === link.envVar &&
          l.field === link.field,
      )
    return {
      envVar: link.envVar,
      on: has(to) ? 'to' : has(from) ? 'from' : 'unknown',
    }
  })
}

// Puts the links that were tried back.
async function undoSwitch(
  plan: SwitchPlan,
  app: SwitchApp,
  { tried, restart, unanswered }: Failure,
): Promise<UndoOutcome> {
  if (tried === 0) return 'untouched'
  let stuck = false
  let mayChange = false
  for (const [i, link] of app.links.slice(0, tried).entries()) {
    try {
      await write((signal) =>
        replaceDatabaseLink(
          plan.to.name,
          plan.from.name,
          { app: app.app, ...link },
          signal,
        ),
      )
    } catch {
      if (!(await stillLinked(plan.from.name, app.app, link))) stuck = true
      // The link was never seen on the new database, so the move may still land.
      else if (unanswered && i === tried - 1) mayChange = true
    }
  }
  if (stuck) return 'stuck'
  if (mayChange) return 'mayChange'
  // The write itself marks the app as changed, which blocks the next try until applied.
  if (!restart) return 'pendingChange'
  return write((signal) => restartApp(app.app, signal)).then(
    () => 'restored' as const,
    () => 'restartNeeded' as const,
  )
}

interface Failure {
  error: DatabaseSwitchError
  tried: number
  /** A container may already use the new links. */
  restart: boolean
  /** The move of the last tried link got no clear answer. */
  unanswered?: boolean
}

async function moveApp(
  plan: SwitchPlan,
  app: SwitchApp,
): Promise<{ verified: boolean } | Failure> {
  const name = app.app
  const from = plan.from.name
  const to = plan.to.name
  const failed = (
    reason: SwitchReason,
    cause: unknown,
    tried = 0,
    restart = false,
    details: SwitchDetails = {},
  ): Failure => ({
    error:
      cause instanceof DatabaseSwitchError
        ? cause
        : new DatabaseSwitchError(reason, {
            app: name,
            from,
            to,
            cause,
            ...details,
          }),
    tried,
    restart,
  })

  let prior: string
  let before: Set<string> | null
  try {
    // Earlier apps may have taken minutes, so look at this one again.
    const blocked = await call(blockedReason(name))
    if (blocked) return failed('nowBlocked', undefined, 0, false, { blocked })
  } catch (err) {
    return failed('unreadable', err)
  }
  try {
    // Only this route refuses a protected environment. Nothing is pending, so it changes nothing itself.
    await call(applyPending(name))
  } catch (err) {
    return failed('cannotRestart', err)
  }
  try {
    prior = await call(latestDeployId(name))
    before = await call(runningContainers(name))
  } catch (err) {
    return failed('unreadable', err)
  }

  for (const [i, link] of app.links.entries()) {
    const details = { envVar: link.envVar }
    try {
      const answer = await write((signal) =>
        replaceDatabaseLink(from, to, { app: name, ...link }, signal),
      )
      if (answer.cross_node && !answer.mesh_dns) {
        return failed('noNetwork', undefined, i + 1, false, details)
      }
    } catch (err) {
      if (refusedByServer(err)) {
        return failed('linkFailed', err, i, false, details)
      }
      return {
        ...failed('linkFailed', err, i + 1, false, details),
        unanswered: true,
      }
    }
  }
  const all = app.links.length
  try {
    await write((signal) => restartApp(name, signal))
  } catch (err) {
    return failed('restartFailed', err, all, !refusedByServer(err))
  }
  try {
    const limit = rolloutLimitMs()
    const verified = await bounded(
      waitForRollout(name, prior, before, Date.now() + limit),
      limit + callLimitMs(),
      () => new DatabaseSwitchError('timeout', { app: name, to }),
    )
    return { verified }
  } catch (err) {
    return failed('deployFailed', err, all, true)
  }
}

/**
 * Reads the plan again and refuses when it changed, then moves one app at a
 * time and stops at the first that fails, putting that one back. shouldStop is
 * asked before each app only, so a started app is always finished or put back.
 */
export async function runDatabaseSwitch(
  plan: SwitchPlan,
  only: LinkRef[] | undefined,
  onProgress: (apps: SwitchAppResult[]) => void,
  shouldStop: () => boolean,
): Promise<SwitchResult> {
  const now = await call(planDatabaseSwitch(plan.from.name, plan.to.name, only))
  if (now.id !== plan.id) throw new DatabaseSwitchError('changed')
  const apps: SwitchAppResult[] = now.apps.map((a) => ({
    app: a.app,
    state: a.blocked ? 'blocked' : 'waiting',
    blocked: a.blocked,
  }))
  const moved: LinkRef[] = []
  let stopped = false
  const set = (i: number, next: Partial<SwitchAppResult>) => {
    const row = apps[i]
    if (row) apps[i] = { ...row, ...next }
    onProgress([...apps])
  }
  for (const [i, app] of now.apps.entries()) {
    if (app.blocked) continue
    if (stopped || shouldStop()) {
      set(i, { state: 'notStarted' })
      continue
    }
    set(i, { state: 'moving' })
    const outcome = await moveApp(now, app)
    if ('verified' in outcome) {
      set(i, { state: outcome.verified ? 'moved' : 'unverified' })
      moved.push(...app.links.map((l) => ({ app: app.app, envVar: l.envVar })))
      continue
    }
    stopped = true
    const undo = await undoSwitch(now, app, outcome)
    const observed = await observeLinks(now, app)
    set(i, { state: 'failed', error: outcome.error, undo, observed })
  }
  return { apps, moved }
}

// ref: 7839b26252f7
