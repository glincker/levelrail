// Pure logic of "Recover from an outage": what may be ticked, and the one at a
// time run that reads each item again before sending and never sends twice.
import { ApiError } from './apiError'
import {
  WINDOWS,
  parseSearch,
  type RecoveryWindow,
  type RecoverySearch,
} from './outageRecoverySearch'

export type RecoveryKindName =
  | 'backup'
  | 'control_plane'
  | 'mail'
  | 'job'
  | 'function'
  | 'webhook'
  | 'deploy'
  | 'pipeline'
export type SideEffect =
  'deploys' | 'runs_command' | 'sends_call' | 'starts_pipelines'

export interface RerunEffects {
  known: boolean
  targets?: string[]
  hidden_targets?: number
  starts?: string[]
  newer_deployment?: boolean
}

export interface RecoveryItem {
  kind: RecoveryKindName
  id: string
  run_id?: string
  app?: string
  database?: string
  volume?: string
  service?: string
  target_id?: string
  project_id?: string
  name: string
  status: string
  failed_at: string
  failure: string
  failures: number
  can_rerun: boolean
  blocked?: string
  blocked_text?: string
  side_effects: SideEffect[]
  needs_pick?: boolean
  pick_reasons?: string[]
  pick_text?: string
  rerun?: RerunEffects
}

export interface RecoveryKind {
  kind: RecoveryKindName
  state: 'ok' | 'not_checked' | 'no_access' | 'off'
  note?: string
  more: boolean
  items: RecoveryItem[]
}

export interface Recovery {
  since: string
  until: string
  generated_at: string
  failed: number
  can_rerun: number
  needs_pick?: number
  not_checked: RecoveryKindName[]
  kinds: RecoveryKind[]
}

export interface RecoveryQuery {
  since: string
  until?: string
  kind?: RecoveryKindName
  app?: string
}

export function recoveryUrl({
  since,
  until,
  kind,
  app,
}: RecoveryQuery): string {
  const q = new URLSearchParams({ since })
  if (until) q.set('until', until)
  if (kind) q.set('kind', kind)
  if (app) q.set('app', app)
  return `/api/v1/recovery?${q.toString()}`
}

export { WINDOWS, parseSearch, type RecoveryWindow, type RecoverySearch }

/** The read a URL asks for, null while an own range has no start yet. */
export function queryOf(search: RecoverySearch): RecoveryQuery | null {
  const window = search.window ?? '24h'
  if (window !== 'custom') return { since: window, app: search.app }
  if (!search.since) return null
  return { since: search.since, until: search.until, app: search.app }
}

// A backup row is one database or volume: its id changes with each attempt.
export function rowKey(item: RecoveryItem): string {
  if (item.kind === 'backup') {
    return `backup:${item.database ?? `${item.app ?? ''}/${item.service ? `compose/${item.service}` : (item.volume ?? '')}`}`
  }
  return `${item.kind}:${item.id}`
}

function rerunPath(item: RecoveryItem): string | null {
  const e = encodeURIComponent
  const { id, app, database, volume } = item
  switch (item.kind) {
    case 'backup':
      if (!item.target_id) return null
      if (database) return `/api/v1/databases/${e(database)}/backups`
      if (app && item.service)
        return `/api/v1/apps/${e(app)}/compose-db-services/${e(item.service)}/backups`
      if (!app || !volume) return null
      return `/api/v1/apps/${e(app)}/volumes/${e(volume)}/backups`
    case 'control_plane':
      return id === 'offbox'
        ? '/api/v1/system/control-plane-dr/run'
        : '/api/v1/system/backups'
    case 'mail':
      return app ? '/api/v1/mail/backups' : null
    case 'job':
      return app ? `/api/v1/apps/${e(app)}/jobs/${e(id)}/run` : null
    case 'function':
      return `/api/v1/function-invocations/${e(id)}/retry`
    case 'webhook':
      return `/api/v1/event-webhook-deliveries/${e(id)}/replay`
    case 'deploy':
      return app ? `/api/v1/apps/${e(app)}/builds/${e(id)}/retry` : null
    case 'pipeline':
      return app
        ? `/api/v1/apps/${e(app)}/pipeline-runs/${e(id)}/rerun?failed=true`
        : null
    default:
      return null
  }
}

export function rerunRequest(
  item: RecoveryItem,
): { path: string; body?: { target_id: string } | { app: string } } | null {
  const path = rerunPath(item)
  if (!path) return null
  if (item.kind === 'mail' && item.app) return { path, body: { app: item.app } }
  return item.kind === 'backup' && item.target_id
    ? { path, body: { target_id: item.target_id } }
    : { path }
}

export function canSend(item: RecoveryItem): boolean {
  return item.can_rerun && !item.blocked && rerunPath(item) !== null
}

const PLAIN_EFFECTS: readonly string[] = ['runs_command', 'sends_call']

/** Only ticked by hand. A pipeline the server said nothing about is one. */
export function needsPick(item: RecoveryItem): boolean {
  if (item.needs_pick === true) return true
  // The server says which deploys a plain rerun covers.
  if (item.kind === 'deploy') return item.needs_pick !== false
  if (item.kind === 'pipeline' && item.needs_pick === undefined) return true
  return !item.side_effects.every((s) => PLAIN_EFFECTS.includes(s))
}

export function tickedByDefault(item: RecoveryItem): boolean {
  return canSend(item) && !needsPick(item)
}

export interface KindCount {
  kind: RecoveryKindName
  count: number
  runsCommand: number
  sendsCall: number
}

export function summarize(items: readonly RecoveryItem[]): {
  picks: RecoveryItem[]
  kinds: KindCount[]
} {
  const kinds: KindCount[] = []
  for (const item of items) {
    let row = kinds.find((k) => k.kind === item.kind)
    if (!row) {
      row = {
        kind: item.kind,
        count: 0,
        runsCommand: 0,
        sendsCall: 0,
      }
      kinds.push(row)
    }
    row.count++
    if (item.side_effects.includes('runs_command')) row.runsCommand++
    if (item.side_effects.includes('sends_call')) row.sendsCall++
  }
  const deploys = (i: RecoveryItem) =>
    Number(i.side_effects.includes('deploys'))
  return {
    picks: items.filter(needsPick).sort((a, b) => deploys(b) - deploys(a)),
    kinds,
  }
}

/** Kinds whose list cannot be taken as complete. */
export function unread(data: Recovery): {
  notChecked: RecoveryKindName[]
  noAccess: RecoveryKindName[]
  more: RecoveryKindName[]
} {
  const notChecked = new Set(data.not_checked)
  for (const k of data.kinds) {
    if (k.state === 'not_checked') notChecked.add(k.kind)
  }
  return {
    notChecked: [...notChecked],
    noAccess: data.kinds
      .filter((k) => k.state === 'no_access')
      .map((k) => k.kind),
    more: data.kinds.filter((k) => k.more).map((k) => k.kind),
  }
}

export type SkipReason =
  'stopped' | 'gone' | 'blocked' | 'changed' | 'unchecked'
export type StopReason = 'auth' | 'limited'

export interface ItemResult {
  state: 'sending' | 'started' | 'refused' | 'unclear' | 'skipped'
  reason?: SkipReason
  blocked?: string
  message?: string
}

export interface RecoveryRequests {
  read: (query: RecoveryQuery) => Promise<Recovery>
  send: (item: RecoveryItem) => Promise<void>
}

export interface RunOptions {
  window: { since: string; until: string; app?: string }
  requests: RecoveryRequests
  shouldStop: () => boolean
  onResult: (key: string, result: ItemResult) => void
}

function stopFor(error: unknown): StopReason | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 401) return 'auth'
  return error.status === 429 ? 'limited' : null
}

async function readRow(item: RecoveryItem, options: RunOptions) {
  const data = await options.requests.read({
    ...options.window,
    // Narrowing to the item's app keeps its row inside the per kind limit.
    app: item.app ?? options.window.app,
    kind: item.kind,
  })
  const kind = data.kinds.find((k) => k.kind === item.kind)
  const key = rowKey(item)
  return {
    // A list that was not read, or is cut off, cannot show that a row is gone.
    complete: kind?.state === 'ok' && !kind.more,
    row:
      kind?.state === 'ok' ? kind.items.find((i) => rowKey(i) === key) : null,
  }
}

// Everything the confirmation named about a picked row, order aside.
function pickFacts(item: RecoveryItem): string {
  const sorted = (list: string[] = []) => [...list].sort()
  const { rerun } = item
  return JSON.stringify([
    needsPick(item),
    sorted(item.pick_reasons),
    rerun?.known,
    sorted(rerun?.targets),
    rerun?.hidden_targets ?? 0,
    sorted(rerun?.starts),
    rerun?.newer_deployment ?? false,
  ])
}

// The confirmation covered what was shown, so a different row is not sent.
function differs(now: RecoveryItem, planned: RecoveryItem): boolean {
  return (
    now.id !== planned.id ||
    now.failed_at !== planned.failed_at ||
    now.target_id !== planned.target_id ||
    pickFacts(now) !== pickFacts(planned) ||
    now.side_effects.some((s) => !planned.side_effects.includes(s))
  )
}

interface Step {
  result: ItemResult
  stop: StopReason | null
}

const skipped = (
  reason: SkipReason,
  extra: Partial<ItemResult> = {},
  stop: StopReason | null = null,
): Step => ({ result: { state: 'skipped', reason, ...extra }, stop })

async function one(item: RecoveryItem, options: RunOptions): Promise<Step> {
  let fresh: RecoveryItem
  try {
    const { row, complete } = await readRow(item, options)
    if (!row) return skipped(complete ? 'gone' : 'unchecked')
    if (!canSend(row)) return skipped('blocked', { blocked: row.blocked })
    if (differs(row, item)) return skipped('changed')
    fresh = row
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    return skipped('unchecked', { message }, stopFor(error))
  }
  if (options.shouldStop()) return skipped('stopped')
  try {
    await options.requests.send(fresh)
    return { result: { state: 'started' }, stop: null }
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (
      error instanceof ApiError &&
      error.status < 500 &&
      error.status !== 408
    ) {
      return { result: { state: 'refused', message }, stop: stopFor(error) }
    }
    // No clear answer: read again, never send again.
    const unclear: ItemResult = { state: 'unclear', message }
    try {
      const { row, complete } = await readRow(item, options)
      const started =
        (!row && complete) ||
        row?.blocked === 'running' ||
        row?.blocked === 'succeeded_since'
      return { result: started ? { state: 'started' } : unclear, stop: null }
    } catch (readError) {
      return { result: unclear, stop: stopFor(readError) }
    }
  }
}

/** Sends the items in order, one at a time. Returns why it ended early. */
export async function runRecovery(
  items: readonly RecoveryItem[],
  options: RunOptions,
): Promise<StopReason | null> {
  let stopped: StopReason | null = null
  const seen = new Set<string>()
  for (const item of items) {
    const key = rowKey(item)
    if (seen.has(key)) continue
    seen.add(key)
    if (stopped || options.shouldStop()) {
      options.onResult(key, { state: 'skipped', reason: 'stopped' })
      continue
    }
    options.onResult(key, { state: 'sending' })
    const step = await one(item, options)
    stopped = step.stop
    options.onResult(key, step.result)
  }
  return stopped
}

// ref: e2fd7327d46a
