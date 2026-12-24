// Moves everything that uses one notification channel to another, then deletes it.
// Own requests (not the query modules') so each one is aborted on timeout.

import { toAlertRouteRequest } from '../queries/alertRoutes'
import type { AlertRoute } from '../types/alertRoutes'
import type { AlertRule } from '../types/alerts'
import type { DeployNotifyTarget } from '../types/deployNotify'
import type { UserResource } from '../queries/users'
import { ApiError, readErrorMessage } from './apiError'
import { getStoredUsername } from './authStore'
import { getTeamScope } from './teamScope'

const DEFAULT_TIMEOUT_MS = 30_000
const DEFAULT_CONCURRENCY = 4
// Platform default alert rules are routed here and no app lists them (internal/alerting/default_routing.go).
const DEFAULT_ADMIN_CHANNEL_ID = 'chn_default_admin_email'

function envPositive(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

export interface RuleUse {
  kind: 'rule'
  app: string
  id: string
  name: string
}

export interface DeployUse {
  kind: 'deploy'
  app: string
  id: string
}

export interface RouteUse {
  kind: 'route'
  id: string
  name: string
}

export type ChannelUse = RuleUse | DeployUse | RouteUse

export interface Unchecked {
  what: 'apps' | 'rules' | 'deploys' | 'routes' | 'defaults' | 'visibility'
  app?: string
  message: string
}

export interface ChannelScan {
  uses: ChannelUse[]
  unchecked: Unchecked[]
}

export type MoveState =
  'moved' | 'gone' | 'needsEscalation' | 'failed' | 'unclear'

export interface MoveResult {
  use: ChannelUse
  state: MoveState
  message: string
}

export type DeleteState =
  | { state: 'deleted' }
  | { state: 'refused'; message: string }
  | { state: 'unclear'; message: string }

export type ReplaceOutcome =
  | { kind: 'test_failed'; unclear: boolean; message: string }
  | {
      kind: 'moved'
      moves: MoveResult[]
      left: ChannelScan
      channel: DeleteState | { state: 'kept' }
    }

export interface MoveProgress {
  done: number
  total: number
}

export function itemKey(use: ChannelUse): string {
  return `${use.kind}:${use.id}`
}

// A server message can quote the destination, which is often the credential.
function scrub(message: string): string {
  return message.replace(/\b[a-z][a-z0-9+.-]*:\/\/\S+/gi, '(hidden)')
}

function errorText(err: unknown): string {
  return err instanceof ApiError ? scrub(err.message) : ''
}

// Only a 4xx says for sure that nothing changed.
function isRefusal(err: unknown): boolean {
  return err instanceof ApiError && err.status < 500
}

async function send(url: string, init: RequestInit = {}): Promise<Response> {
  const timeout = envPositive(
    import.meta.env.VITE_CHANNEL_REPLACE_TIMEOUT_MS,
    DEFAULT_TIMEOUT_MS,
  )
  const res = await fetch(url, {
    ...init,
    signal: AbortSignal.timeout(timeout),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return res
}

// A 501 means the feature is off on this server, so nothing there uses a channel.
async function list<T>(url: string): Promise<T[]> {
  try {
    const res = await send(url)
    return ((await res.json()) as T[] | null) ?? []
  } catch (err) {
    if (err instanceof ApiError && err.status === 501) return []
    throw err
  }
}

function jsonInit(method: string, body: object): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`
const channelPath = (id: string) =>
  `/api/v1/notification-channels/${encodeURIComponent(id)}`
const listRules = (app: string) => list<AlertRule>(`${appPath(app)}/alerts`)
const listTargets = (app: string) =>
  list<DeployNotifyTarget>(`${appPath(app)}/deploy-notify-targets`)
const listRoutes = () => list<AlertRoute>('/api/v1/alert-routes')

const ruleUses = (rule: AlertRule, channelId: string) =>
  rule.channel_id === channelId || rule.escalate_channel_id === channelId

async function pool(jobs: (() => Promise<void>)[]): Promise<void> {
  const limit = envPositive(
    import.meta.env.VITE_CHANNEL_REPLACE_CONCURRENCY,
    DEFAULT_CONCURRENCY,
  )
  let next = 0
  async function worker() {
    for (let job = jobs[next++]; job; job = jobs[next++]) await job()
  }
  await Promise.all(Array.from({ length: Math.ceil(limit) }, worker))
}

const HIDDEN: Unchecked = { what: 'visibility', message: '' }

// The scope cookies narrow the lists for root too.
function isScoped(): boolean {
  const { team, project } = getTeamScope()
  return team !== '' || project !== ''
}

// A cached answer can outlive the access, so the user list is read again.
async function stillRoot(): Promise<boolean> {
  try {
    const users = await list<UserResource>('/api/v1/users')
    const name = getStoredUsername()
    return users.some((u) => u.email === name && u.abilities.includes('root'))
  } catch {
    return false
  }
}

/** seesAll is true only for root: lists silently drop what other callers may not see. */
export async function scanChannelUses(
  channelId: string,
  seesAll: boolean,
): Promise<ChannelScan> {
  const uses = new Map<string, ChannelUse>()
  const unchecked: Unchecked[] = []
  const scopedAtStart = isScoped()
  if (channelId === DEFAULT_ADMIN_CHANNEL_ID) {
    unchecked.push({ what: 'defaults', message: '' })
  }
  const add = (use: ChannelUse) => uses.set(itemKey(use), use)
  const miss = (what: Unchecked['what'], err: unknown, app?: string) =>
    unchecked.push({ what, app, message: errorText(err) })

  let apps: string[] = []
  try {
    apps = (await list<{ name: string }>('/api/v1/apps')).map((a) => a.name)
  } catch (err) {
    miss('apps', err)
  }

  const jobs = apps.flatMap((app) => [
    async () => {
      try {
        for (const rule of await listRules(app)) {
          if (!ruleUses(rule, channelId)) continue
          add({ kind: 'rule', app, id: rule.id, name: rule.name })
        }
      } catch (err) {
        miss('rules', err, app)
      }
    },
    async () => {
      try {
        for (const target of await listTargets(app)) {
          if (target.channel_id !== channelId) continue
          add({ kind: 'deploy', app, id: target.id })
        }
      } catch (err) {
        miss('deploys', err, app)
      }
    },
  ])
  jobs.push(async () => {
    try {
      for (const route of await listRoutes()) {
        if (route.channel_id !== channelId) continue
        add({ kind: 'route', id: route.id, name: route.name })
      }
    } catch (err) {
      miss('routes', err)
    }
  })
  await pool(jobs)
  if (!seesAll || scopedAtStart || isScoped()) {
    unchecked.push(HIDDEN)
  }

  const order = { rule: 0, deploy: 1, route: 2 }
  const sortKey = (u: ChannelUse) =>
    `${order[u.kind]} ${u.kind === 'route' ? '' : u.app} ${u.id}`
  return {
    uses: [...uses.values()].sort((a, b) =>
      sortKey(a).localeCompare(sortKey(b)),
    ),
    unchecked,
  }
}

type Settled = Pick<MoveResult, 'state' | 'message'>
const moved: Settled = { state: 'moved', message: '' }
// Someone else deleted or re-pointed it, so this run did not move it.
const gone: Settled = { state: 'gone', message: '' }

// Without a clear answer the state is read again; only a confirmed change counts.
async function writeThenVerify(
  write: () => Promise<unknown>,
  applied: () => Promise<boolean>,
): Promise<Settled> {
  try {
    await write()
    return moved
  } catch (err) {
    if (isRefusal(err)) return { state: 'failed', message: errorText(err) }
    const confirmed = await applied().catch(() => false)
    return confirmed ? moved : { state: 'unclear', message: errorText(err) }
  }
}

async function removed(url: string): Promise<void> {
  try {
    await send(url, { method: 'DELETE' })
  } catch (err) {
    if (!(err instanceof ApiError && err.status === 404)) throw err
  }
}

async function moveRule(
  use: RuleUse,
  rule: AlertRule | undefined,
  from: string,
  to: string,
): Promise<Settled> {
  if (!rule || !ruleUses(rule, from)) return gone
  // Only the channel ids: keep_unset keeps the rest, including a hidden notify URL.
  const body: { channel_id?: string; escalate_channel_id?: string } = {}
  if (rule.channel_id === from) body.channel_id = to
  if (rule.escalate_channel_id === from) body.escalate_channel_id = to
  // Escalating to the channel that already got the alert would reach nobody new.
  const next = { ...rule, ...body }
  if (next.channel_id === next.escalate_channel_id) {
    return { state: 'needsEscalation', message: '' }
  }
  return writeThenVerify(
    () =>
      send(
        `${appPath(use.app)}/alerts/${encodeURIComponent(use.id)}?keep_unset=true`,
        jsonInit('PUT', body),
      ),
    async () => {
      const now = (await listRules(use.app)).find((r) => r.id === use.id)
      return now !== undefined && !ruleUses(now, from)
    },
  )
}

// Targets have no update route: create the new one first, so the app is never left silent.
async function moveTarget(
  use: DeployUse,
  from: string,
  to: string,
): Promise<Settled> {
  const targets = await listTargets(use.app)
  const old = targets.find((t) => t.id === use.id && t.channel_id === from)
  if (!old) return gone
  const covers = (t: DeployNotifyTarget) =>
    t.channel_id === to && (t.enabled || !old.enabled)
  if (!targets.some(covers)) {
    const created = await writeThenVerify(
      () =>
        send(
          `${appPath(use.app)}/deploy-notify-targets`,
          jsonInit('POST', { channel_id: to, enabled: old.enabled }),
        ),
      async () => (await listTargets(use.app)).some(covers),
    )
    if (created.state !== 'moved') return created
  }
  return writeThenVerify(
    () =>
      removed(
        `${appPath(use.app)}/deploy-notify-targets/${encodeURIComponent(use.id)}`,
      ),
    async () => !(await listTargets(use.app)).some((t) => t.id === use.id),
  )
}

async function moveRoute(
  use: RouteUse,
  from: string,
  to: string,
): Promise<Settled> {
  const route = (await listRoutes()).find((r) => r.id === use.id)
  if (!route || route.channel_id !== from) return gone
  return writeThenVerify(
    () =>
      send(
        `/api/v1/alert-routes/${encodeURIComponent(use.id)}`,
        jsonInit('PUT', toAlertRouteRequest({ ...route, channel_id: to })),
      ),
    async () =>
      (await listRoutes()).some((r) => r.id === use.id && r.channel_id === to),
  )
}

async function moveUses(
  from: string,
  to: string,
  uses: ChannelUse[],
  onProgress: (p: MoveProgress) => void,
): Promise<MoveResult[]> {
  const results = new Map<string, MoveResult>()
  const settle = async (use: ChannelUse, move: () => Promise<Settled>) => {
    let settled: Settled
    try {
      settled = await move()
    } catch (err) {
      // A read before the write failed, so nothing was changed.
      settled = { state: 'failed', message: errorText(err) }
    }
    results.set(itemKey(use), { use, ...settled })
    onProgress({ done: results.size, total: uses.length })
  }
  onProgress({ done: 0, total: uses.length })

  // One app's items run in turn so two old targets cannot both create a new one.
  const groups = new Map<string, ChannelUse[]>()
  for (const use of uses) {
    const key = use.kind === 'route' ? itemKey(use) : `${use.kind}:${use.app}`
    groups.set(key, [...(groups.get(key) ?? []), use])
  }
  await pool(
    [...groups.values()].map((group) => async () => {
      let rules: Promise<AlertRule[]> | undefined
      for (const use of group) {
        if (use.kind === 'rule') {
          await settle(use, async () => {
            rules ??= listRules(use.app)
            const rule = (await rules).find((r) => r.id === use.id)
            return moveRule(use, rule, from, to)
          })
        } else if (use.kind === 'deploy') {
          await settle(use, () => moveTarget(use, from, to))
        } else {
          await settle(use, () => moveRoute(use, from, to))
        }
      }
    }),
  )
  return uses.flatMap((use) => results.get(itemKey(use)) ?? [])
}

export async function deleteChannel(id: string): Promise<DeleteState> {
  try {
    await removed(channelPath(id))
    return { state: 'deleted' }
  } catch (err) {
    if (isRefusal(err)) return { state: 'refused', message: errorText(err) }
    const gone = await list<{ id: string }>('/api/v1/notification-channels')
      .then((all) => !all.some((c) => c.id === id))
      .catch(() => false)
    return gone
      ? { state: 'deleted' }
      : { state: 'unclear', message: errorText(err) }
  }
}

export async function replaceChannel(
  from: string,
  to: string,
  uses: ChannelUse[],
  onProgress: (p: MoveProgress) => void,
  seesAll: boolean,
): Promise<ReplaceOutcome> {
  try {
    await send(`${channelPath(to)}/test`, { method: 'POST' })
  } catch (err) {
    return {
      kind: 'test_failed',
      unclear: !(err instanceof ApiError),
      message: errorText(err),
    }
  }
  const moves = await moveUses(from, to, uses, onProgress)
  // Read again: the channel goes only when nothing known still points at it.
  const left = await scanChannelUses(from, seesAll)
  const clean =
    moves.every((m) => m.state === 'moved' || m.state === 'gone') &&
    left.uses.length === 0 &&
    left.unchecked.length === 0
  const allowed = clean && (await stillRoot())
  if (clean && !allowed) left.unchecked.push(HIDDEN)
  return {
    kind: 'moved',
    moves,
    left,
    channel: allowed ? await deleteChannel(from) : { state: 'kept' },
  }
}

// ref: ac0cee669d2e
