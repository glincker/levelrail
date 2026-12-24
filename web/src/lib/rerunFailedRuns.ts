// Plans and sends a rerun of the runs that failed in the last day, one request
// at a time. A rerun can deploy, so anything unknown is left out or unticked.
import { ApiError } from './apiError'
import type {
  PipelineRunRow,
  PipelineRunRowsPage,
} from '../types/pipelineOverview'
import type { PipelineRerunEffects, PipelineRun } from '../types/pipelines'
import type { GlobalEnvironment } from '../types/environment'

export const MAX_RUNS = 50
const MAX_PAGES = 3
const DAY_MS = 24 * 60 * 60 * 1000
const EFFECT_KINDS = ['run-job', 'backup', 'release']

export interface RerunRequests {
  listRuns: (query: {
    status?: 'failed'
    app?: string
    pipeline?: string
    cursor?: string
  }) => Promise<PipelineRunRowsPage>
  getRun: (app: string, id: string) => Promise<PipelineRun>
  getApp: (name: string) => Promise<{ environment_id?: string }>
  listEnvironments: () => Promise<GlobalEnvironment[]>
  rerun: (app: string, id: string) => Promise<unknown>
}

export interface RerunTarget {
  name: string
  environment?: string
  /** null when it could not be read. */
  protected: boolean | null
}

export type LeftOut = 'newer' | 'changed' | 'unchecked' | 'sent'

export interface RerunCandidate {
  row: PipelineRunRow
  leftOut?: LeftOut
  deploy: 'no' | 'yes' | 'unknown'
  targets: RerunTarget[]
  /** Targets the user may not see. */
  hiddenTargets: number
  /** Pipelines the result of the run starts. */
  starts: string[]
  newerDeployment: boolean
  /** false when the server could not read everything. */
  known: boolean
  /** What the server said when listed, compared again before sending. */
  effects: string
  otherEffects: boolean
  attempts: number
  preselected: boolean
}

export interface RerunPlan {
  candidates: RerunCandidate[]
  more: boolean
}

export type RerunStop = 'auth' | 'forbidden' | 'limited'
export type RerunState =
  | 'started'
  | 'refused'
  | 'newer'
  | 'deployed'
  | 'changed'
  | 'unchecked'
  | 'unclear'
  | 'notSent'

export interface RerunResult {
  id: string
  state: RerunState
  message?: string
}

export class RerunStopError extends Error {
  readonly stop: RerunStop
  constructor(stop: RerunStop) {
    super(stop)
    this.stop = stop
  }
}

export function stopFor(error: unknown): RerunStop | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 401) return 'auth'
  if (error.status === 403) return 'forbidden'
  return error.status === 429 ? 'limited' : null
}

async function soft<T>(read: () => Promise<T>): Promise<T | null> {
  try {
    return await read()
  } catch (error) {
    const stop = stopFor(error)
    if (stop) throw new RerunStopError(stop)
    return null
  }
}

/** Runs of the same pipeline created since this one, null when not all were read. */
async function newerRuns(
  row: PipelineRunRow,
  requests: RerunRequests,
): Promise<PipelineRunRow[] | null> {
  const at = Date.parse(row.created_at)
  const newer: PipelineRunRow[] = []
  let cursor: string | undefined
  for (let page = 0; page < MAX_PAGES; page++) {
    const res = await requests.listRuns({
      app: row.app,
      pipeline: row.pipeline,
      cursor,
    })
    for (const other of res.runs) {
      if (other.id === row.id) continue
      if (Date.parse(other.created_at) < at) return newer
      newer.push(other)
    }
    if (!res.next_cursor) return newer
    cursor = res.next_cursor
  }
  return null
}

// A deploy of another branch or tag can also be newer than what is live.
function supersedes(
  newer: PipelineRunRow[],
  row: PipelineRunRow,
  canDeploy: boolean,
): boolean {
  return newer.some((o) => canDeploy || (o.ref ?? '') === (row.ref ?? ''))
}

function effectsOf(run: PipelineRun): PipelineRerunEffects {
  return run.rerun ?? { known: false }
}

function attemptsOf(run: PipelineRun): number {
  return (run.jobs ?? []).reduce((sum, job) => sum + job.attempt, 0)
}

async function targetsOf(
  names: readonly string[],
  requests: RerunRequests,
  environments: GlobalEnvironment[] | null,
): Promise<RerunTarget[]> {
  const targets: RerunTarget[] = []
  for (const name of names) {
    const app = await soft(() => requests.getApp(name))
    const env = environments?.find((e) => e.id === app?.environment_id)
    let isProtected: boolean | null = null
    if (app && !app.environment_id) isProtected = false
    else if (env) isProtected = env.protected
    targets.push({ name, environment: env?.name, protected: isProtected })
  }
  return targets
}

async function inspect(
  row: PipelineRunRow,
  requests: RerunRequests,
  environments: GlobalEnvironment[] | null,
): Promise<RerunCandidate> {
  const base: RerunCandidate = {
    row,
    deploy: 'unknown',
    targets: [],
    hiddenTargets: 0,
    starts: [],
    newerDeployment: false,
    known: false,
    effects: '',
    otherEffects: false,
    attempts: 0,
    preselected: false,
  }
  const newer = await soft(() => newerRuns(row, requests))
  if (!newer) return { ...base, leftOut: 'unchecked' }
  if (supersedes(newer, row, false)) return { ...base, leftOut: 'newer' }
  const run = await soft(() => requests.getRun(row.app, row.id))
  if (!run) return { ...base, leftOut: 'unchecked' }
  if (run.status !== 'failed') return { ...base, leftOut: 'changed' }
  const effects = effectsOf(run)
  const names = effects.targets ?? []
  const starts = effects.starts ?? []
  const hiddenTargets = effects.hidden_targets ?? 0
  const newerDeployment = effects.newer_deployment ?? false
  let deploy: RerunCandidate['deploy'] = effects.known ? 'no' : 'unknown'
  if (names.length > 0 || hiddenTargets > 0) deploy = 'yes'
  if (supersedes(newer, row, deploy !== 'no')) {
    return { ...base, deploy, leftOut: 'newer' }
  }
  const otherEffects = (run.jobs ?? []).some((j) =>
    j.steps.some((s) => EFFECT_KINDS.includes(s.kind)),
  )
  return {
    ...base,
    deploy,
    targets: await targetsOf(names, requests, environments),
    hiddenTargets,
    starts,
    newerDeployment,
    known: effects.known,
    effects: JSON.stringify(effects),
    otherEffects,
    attempts: attemptsOf(run),
    preselected: deploy === 'no' && starts.length === 0 && !otherEffects,
  }
}

export async function planRerun(
  requests: RerunRequests,
  sent: ReadonlySet<string>,
  now: number,
  alive: () => boolean = () => true,
): Promise<RerunPlan> {
  const rows: PipelineRunRow[] = []
  let cursor: string | undefined
  let more = false
  try {
    for (let page = 0; ; page++) {
      const res = await requests.listRuns({ status: 'failed', cursor })
      let old = false
      for (const row of res.runs) {
        if (now - Date.parse(row.created_at) >= DAY_MS) {
          old = true
          continue
        }
        // Held and approval runs are decided elsewhere, never rerun here.
        if (row.hold_pending || row.approval_pending) continue
        if (!row.app || row.app.startsWith('@')) continue
        if (rows.length === MAX_RUNS) more = true
        else rows.push(row)
      }
      cursor = res.next_cursor
      if (old || more || !cursor) break
      if (page + 1 === MAX_PAGES || rows.length === MAX_RUNS) {
        more = true
        break
      }
    }
  } catch (error) {
    const stop = stopFor(error)
    if (stop) throw new RerunStopError(stop)
    throw error
  }
  const environments = rows.length
    ? await soft(() => requests.listEnvironments())
    : []
  const candidates: RerunCandidate[] = []
  for (const row of rows) {
    if (!alive()) break
    const candidate = await inspect(row, requests, environments)
    candidates.push(
      sent.has(row.id)
        ? { ...candidate, leftOut: 'sent', preselected: false }
        : candidate,
    )
  }
  return { candidates, more }
}

type One = { result: RerunResult; stop: RerunStop | null }

async function one(
  item: RerunCandidate,
  requests: RerunRequests,
  unclear: Set<string>,
  alive: () => boolean,
): Promise<One> {
  const { id, app } = item.row
  const as = (state: RerunState, message?: string): One => ({
    result: { id, state, message },
    stop: null,
  })
  try {
    const run = await requests.getRun(app, id)
    if (run.status !== 'failed' || attemptsOf(run) !== item.attempts) {
      return as('changed')
    }
    const effects = effectsOf(run)
    if (effects.newer_deployment && !item.newerDeployment) {
      return as('deployed')
    }
    if (JSON.stringify(effects) !== item.effects) return as('changed')
    const newer = await newerRuns(item.row, requests)
    if (!newer) return as('unchecked')
    if (supersedes(newer, item.row, item.deploy !== 'no')) return as('newer')
  } catch (error) {
    return { ...as('unchecked'), stop: stopFor(error) }
  }
  if (!alive()) return as('notSent')
  try {
    await requests.rerun(app, id)
    return as('started')
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (error instanceof ApiError && error.status < 500) {
      return { ...as('refused', message), stop: stopFor(error) }
    }
    // No clear answer: read again, never resend.
    try {
      const now = await requests.getRun(app, id)
      if (now.status !== 'failed' || attemptsOf(now) > item.attempts) {
        return as('started')
      }
    } catch (readError) {
      unclear.add(id)
      return { ...as('unclear', message), stop: stopFor(readError) }
    }
    unclear.add(id)
    return as('unclear', message)
  }
}

export async function runRerun(
  items: readonly RerunCandidate[],
  requests: RerunRequests,
  unclear: Set<string>,
  alive: () => boolean,
  onResult: (result: RerunResult) => void,
): Promise<RerunStop | null> {
  let stopped: RerunStop | null = null
  const seen = new Set<string>()
  for (const item of items) {
    const { id } = item.row
    if (seen.has(id) || unclear.has(id)) continue
    seen.add(id)
    if (stopped || !alive()) {
      onResult({ id, state: 'notSent' })
      continue
    }
    const { result, stop } = await one(item, requests, unclear, alive)
    stopped = stop
    onResult(result)
  }
  return stopped
}

export type RerunOutcome = 'passed' | 'failedAgain' | 'running' | 'unknown'

/** Reads each started run once: started says nothing about passing. */
export async function readOutcomes(
  items: readonly RerunCandidate[],
  requests: RerunRequests,
  alive: () => boolean,
): Promise<{
  outcomes: Record<string, RerunOutcome>
  stopped: RerunStop | null
}> {
  const outcomes: Record<string, RerunOutcome> = {}
  for (const { row } of items) {
    if (!alive()) break
    try {
      const run = await requests.getRun(row.app, row.id)
      if (run.status === 'succeeded') outcomes[row.id] = 'passed'
      else if (run.status === 'failed') outcomes[row.id] = 'failedAgain'
      else outcomes[row.id] = 'running'
    } catch (error) {
      outcomes[row.id] = 'unknown'
      const stopped = stopFor(error)
      if (stopped) return { outcomes, stopped }
    }
  }
  return { outcomes, stopped: null }
}

// ref: 49154e534267
