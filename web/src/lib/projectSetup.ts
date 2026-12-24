// Pure compare, plan and apply logic behind the project setup card. The CLI twin is projects_setup*.go.
import { ApiError } from './apiError'

export const LIMIT_FIELDS = [
  'max_apps',
  'max_databases',
  'max_memory_mb',
  'max_cpu',
  'max_previews',
] as const
export type LimitField = (typeof LIMIT_FIELDS)[number]

export const DEFAULT_FIELDS = [
  'memory_mb',
  'cpu',
  'request_memory_mb',
  'request_cpu',
] as const
export type DefaultField = (typeof DEFAULT_FIELDS)[number]

export type QuotaLimitSet = Record<LimitField, number>
export type DefaultSet = Record<DefaultField, number>

export interface SetupQuota {
  limits: QuotaLimitSet
  effective_limits: QuotaLimitSet
  usage: {
    apps: number
    databases: number
    memory_mb: number
    cpu: number
    previews: number
  }
}

export interface SetupEnv {
  id: string
  name: string
  kind: string
  protected: boolean
  quota: SetupQuota | null
  defaults: DefaultSet | null
}

export interface SetupSnapshot {
  id: string
  name: string
  defaultEnvId: string
  quota: SetupQuota | null
  retention: { keep_runs: number; keep_days: number; own: boolean } | null
  scan: { policy: string; set: boolean } | null
  signing: { mode: string; effective_mode: string; keys: string[] } | null
  envs: SetupEnv[]
  // Set when a part is not served by this control plane, so it was not compared.
  partial: boolean
}

export type SetupWord = 'on' | 'off' | 'warn' | 'enforce' | 'unset' | 'none'

export type FieldGroup = 'quota' | 'defaults'

export type SetupValue =
  | { type: 'limit'; n: number }
  | { type: 'word'; word: SetupWord }
  | { type: 'retention'; runs: number; days: number }
  | { type: 'name'; name: string }
  | {
      type: 'fields'
      group: FieldGroup
      values: Partial<Record<LimitField | DefaultField, number>>
    }

export interface FieldChange {
  field: LimitField | DefaultField
  now: number
  after: number
  // Enforced values when the change loosens one.
  raised?: { from: number; to: number }
  belowUse?: number
}

export type SetupSetting =
  | 'quota'
  | 'defaults'
  | 'protected'
  | 'retention'
  | 'scan_policy'
  | 'image_signing'
  | 'default_environment'

export type SetupTarget =
  | {
      kind: 'quota'
      scope: 'project' | 'environment'
      id: string
      fields: LimitField[]
    }
  | { kind: 'defaults'; id: string; fields: DefaultField[] }
  | { kind: 'protected'; projectId: string; envId: string }
  | { kind: 'retention'; projectId: string }
  | { kind: 'scan'; projectId: string }
  | { kind: 'signing'; projectId: string }
  | {
      kind: 'defaultEnv'
      projectId: string
      envId: string
      beforeEnvId: string
      beforeName: string
    }

export interface SetupItem {
  key: string
  setting: SetupSetting
  group: FieldGroup | 'other'
  changes?: FieldChange[]
  environment?: string
  now: SetupValue
  after: SetupValue
  // What the other project has; differs from after only for a kept value.
  source: SetupValue
  raises: boolean
  noKeys?: boolean
  dropsArtifacts?: boolean
  // Kept with a side unset, so neither value can be called stricter.
  unsure?: boolean
  // A stricter value the copy leaves alone.
  kept: boolean
  target: SetupTarget
}

const USAGE_OF: Record<LimitField, keyof SetupQuota['usage']> = {
  max_apps: 'apps',
  max_databases: 'databases',
  max_memory_mb: 'memory_mb',
  max_cpu: 'cpu',
  max_previews: 'previews',
}

// 0 is unlimited, so moving to 0 or to a larger number loosens a limit.
export function raisesLimit(now: number, after: number): boolean {
  return now !== 0 && (after === 0 || after > now)
}

export function sameValue(a: SetupValue, b: SetupValue): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

const word = (w: SetupWord): SetupValue => ({ type: 'word', word: w })

export function modeWord(mode: string): SetupWord {
  if (mode === 'off' || mode === 'warn' || mode === 'enforce') return mode
  return 'unset'
}

function rank(mode: string): number {
  if (mode === 'enforce') return 2
  return mode === 'warn' ? 1 : 0
}

export function fieldsValue(
  group: FieldGroup,
  fields: (LimitField | DefaultField)[],
  source: Partial<Record<LimitField | DefaultField, number>>,
): SetupValue {
  const values: Partial<Record<LimitField | DefaultField, number>> = {}
  for (const f of fields) values[f] = source[f] ?? 0
  return { type: 'fields', group, values }
}

// One item and one write per scope.
function fieldItem(
  group: FieldGroup,
  id: string,
  changes: FieldChange[],
  target: SetupTarget,
  environment?: string,
): SetupItem[] {
  if (changes.length === 0) return []
  const side = (key: 'now' | 'after') =>
    fieldsValue(
      group,
      changes.map((c) => c.field),
      Object.fromEntries(changes.map((c) => [c.field, c[key]])),
    )
  return [
    {
      key: `${group}:${id}`,
      setting: group,
      group,
      changes,
      environment,
      now: side('now'),
      after: side('after'),
      source: side('after'),
      raises: changes.some((c) => c.raised),
      kept: false,
      target,
    },
  ]
}

// A stored 0 inherits the instance default, so raises and use are judged on what is enforced.
function quotaItems(
  scope: 'project' | 'environment',
  id: string,
  from: SetupQuota | null,
  to: SetupQuota | null,
  environment?: string,
): SetupItem[] {
  if (!from || !to) return []
  const fields = LIMIT_FIELDS.filter((f) => from.limits[f] !== to.limits[f])
  const changes = fields.map((field): FieldChange => {
    // A project's 0 takes the instance default, an environment's means no limit of its own.
    const judged = scope === 'environment' ? 'limits' : 'effective_limits'
    const now = to[judged][field]
    const after = from[judged][field]
    const used = to.usage[USAGE_OF[field]]
    return {
      field,
      now: to.limits[field],
      after: from.limits[field],
      raised: raisesLimit(now, after) ? { from: now, to: after } : undefined,
      belowUse: after !== 0 && used > after ? used : undefined,
    }
  })
  return fieldItem(
    'quota',
    id,
    changes,
    { kind: 'quota', scope, id, fields },
    environment,
  )
}

// A limit sent without its request can be refused, so they go together.
function defaultItems(
  id: string,
  from: DefaultSet | null,
  to: DefaultSet | null,
  environment: string,
): SetupItem[] {
  if (!from || !to) return []
  const fields = DEFAULT_FIELDS.filter((f) => from[f] !== to[f])
  const changes = fields.map((field): FieldChange => ({
    field,
    now: to[field],
    after: from[field],
    raised: raisesLimit(to[field], from[field])
      ? { from: to[field], to: from[field] }
      : undefined,
  }))
  return fieldItem(
    'defaults',
    id,
    changes,
    { kind: 'defaults', id, fields },
    environment,
  )
}

function guarded(
  setting: SetupSetting,
  now: SetupValue,
  source: SetupValue,
  stricter: boolean,
  target: SetupTarget,
  environment?: string,
): SetupItem {
  return {
    key: `${setting}:${environment ?? ''}`,
    setting,
    group: 'other',
    environment,
    now,
    after: stricter ? source : now,
    source,
    raises: false,
    kept: !stricter,
    target,
  }
}

function retentionItems(from: SetupSnapshot, to: SetupSnapshot): SetupItem[] {
  const a = from.retention
  const b = to.retention
  if (!a || !b || !a.own) return []
  if (a.keep_runs === b.keep_runs && a.keep_days === b.keep_days) return []
  const value = (r: typeof a): SetupValue => ({
    type: 'retention',
    runs: r.keep_runs,
    days: r.keep_days,
  })
  return [
    {
      key: 'retention',
      setting: 'retention',
      group: 'other',
      now: value(b),
      after: value(a),
      source: value(a),
      raises:
        raisesLimit(b.keep_runs, a.keep_runs) ||
        raisesLimit(b.keep_days, a.keep_days),
      kept: false,
      dropsArtifacts:
        raisesLimit(a.keep_runs, b.keep_runs) ||
        raisesLimit(a.keep_days, b.keep_days),
      target: { kind: 'retention', projectId: to.id },
    },
  ]
}

// Protections come first so they are in place before anything loosens.
export function planSetupCopy(
  from: SetupSnapshot,
  to: SetupSnapshot,
): SetupItem[] {
  const protect: SetupItem[] = []
  const rest: SetupItem[] = []
  for (const src of from.envs) {
    const dst = to.envs.find((e) => e.name === src.name)
    if (!dst) continue
    if (src.protected !== dst.protected) {
      protect.push(
        guarded(
          'protected',
          word(dst.protected ? 'on' : 'off'),
          word(src.protected ? 'on' : 'off'),
          src.protected,
          { kind: 'protected', projectId: to.id, envId: dst.id },
          src.name,
        ),
      )
    }
    rest.push(
      ...quotaItems('environment', dst.id, src.quota, dst.quota, src.name),
      ...defaultItems(dst.id, src.defaults, dst.defaults, src.name),
    )
  }

  const a = from.scan
  const b = to.scan
  if (a && b && (a.set !== b.set || a.policy !== b.policy)) {
    // An unset policy follows an instance default that may enforce, so only enforce is safe over it.
    const stricter =
      a.set &&
      (b.set ? rank(a.policy) > rank(b.policy) : a.policy === 'enforce')
    const item = guarded(
      'scan_policy',
      word(b.set ? modeWord(b.policy) : 'unset'),
      word(a.set ? modeWord(a.policy) : 'unset'),
      stricter,
      { kind: 'scan', projectId: to.id },
    )
    if (!stricter && !(a.set && b.set)) item.unsure = true
    protect.push(item)
  }
  const s = from.signing
  const t = to.signing
  if (s && t && s.mode !== t.mode) {
    const stricter = rank(s.mode) > rank(t.effective_mode)
    const item = guarded(
      'image_signing',
      word(modeWord(t.mode)),
      word(modeWord(s.mode)),
      stricter,
      { kind: 'signing', projectId: to.id },
    )
    if (stricter && s.mode === 'enforce' && t.keys.length === 0) {
      item.noKeys = true
    }
    if (!stricter && (!s.mode || !t.mode)) item.unsure = true
    protect.push(item)
  }

  const out = [
    ...protect,
    ...quotaItems('project', to.id, from.quota, to.quota),
    ...rest,
    ...retentionItems(from, to),
  ]

  const src = from.envs.find((e) => e.id === from.defaultEnvId)
  const dst = src && to.envs.find((e) => e.name === src.name)
  const cur = to.envs.find((e) => e.id === to.defaultEnvId)
  // A default that is set but not listed cannot be judged, so it is left alone.
  const hidden = to.defaultEnvId !== '' && !cur
  if (src && dst && !hidden && dst.id !== to.defaultEnvId) {
    const loosens = !!cur?.protected && !dst.protected && !src.protected
    out.push(
      guarded(
        'default_environment',
        cur ? { type: 'name', name: cur.name } : word('none'),
        { type: 'name', name: src.name },
        !loosens,
        {
          kind: 'defaultEnv',
          projectId: to.id,
          envId: dst.id,
          beforeEnvId: to.defaultEnvId,
          beforeName: cur?.name ?? '',
        },
      ),
    )
  }
  return out
}

export function hiddenDefault(s: SetupSnapshot): boolean {
  return s.defaultEnvId !== '' && !s.envs.some((e) => e.id === s.defaultEnvId)
}

// Read right before the write: an earlier protect may have failed.
export function refusesDefaultMove(
  currentId: string,
  destId: string,
  envs: { id: string; protected: boolean }[],
): boolean {
  const dst = envs.find((e) => e.id === destId)
  if (!dst) return true
  if (currentId === '') return false
  const cur = envs.find((e) => e.id === currentId)
  return !cur || (cur.protected && !dst.protected)
}

export function missingEnvironments(
  from: SetupSnapshot,
  to: SetupSnapshot,
): SetupEnv[] {
  return from.envs.filter((e) => !to.envs.some((d) => d.name === e.name))
}

export type HookCode =
  | 'webhook_missing'
  | 'webhook_failed'
  | 'webhook_unreachable'
  | 'webhook_delivery_failing'
  | 'git_connection_broken'

export interface HookSource {
  webhook_url_warning?: string
  webhook_registration?: {
    state: string
    error?: string
    missing_permission?: string
  } | null
  connection?: { state?: string; detail?: string } | null
  poll?: { enabled?: boolean; last_webhook_at?: string } | null
}

export interface HookDelivery {
  signature_valid: boolean
  status_code: number
  received_at: string
}

export interface HookProblem {
  app: string
  code: HookCode
  // Server text, sanitized where it is shown.
  detail: string
  repairable: boolean
  // A push still deploys, only later.
  polled?: boolean
}

export function classifyHook(app: string, s: HookSource): HookProblem | null {
  const problem = (
    code: HookCode,
    detail = '',
    repairable = false,
  ): HookProblem => ({
    app,
    code,
    detail,
    repairable,
    polled: !!s.poll?.enabled,
  })
  if (s.connection?.state && s.connection.state !== 'ok') {
    return problem('git_connection_broken', s.connection.detail ?? '')
  }
  const reg = s.webhook_registration
  if (!reg) return null
  if (s.webhook_url_warning) {
    return reg.state === 'failed' || reg.state === 'missing'
      ? problem('webhook_unreachable')
      : null
  }
  if (reg.state === 'failed') {
    return problem(
      'webhook_failed',
      [reg.error, reg.missing_permission].filter(Boolean).join(' · '),
      true,
    )
  }
  // A hook added by hand is never recorded, a delivery proves it is there.
  if (reg.state === 'missing' && !s.poll?.last_webhook_at) {
    return problem('webhook_missing', '', true)
  }
  return null
}

export function classifyDeliveries(
  app: string,
  deliveries: HookDelivery[],
): HookProblem | null {
  const last = [...deliveries].sort((a, b) =>
    b.received_at.localeCompare(a.received_at),
  )[0]
  if (!last || (last.signature_valid && last.status_code < 400)) return null
  return {
    app,
    code: 'webhook_delivery_failing',
    detail: String(last.status_code),
    repairable: false,
  }
}

export type SetupStatus =
  | 'changed'
  | 'repaired'
  | 'already_ok'
  | 'registering'
  | 'hook_exists'
  | 'failed'
  | 'refused'
  | 'unclear'
  | 'not_tried'
  | 'not_checked'
  | 'changed_since_plan'

export interface SetupResult {
  status: SetupStatus
  detail?: string
}

const statusOf = (e: unknown): number => (e instanceof ApiError ? e.status : 0)
const textOf = (e: unknown): string =>
  e instanceof Error ? e.message : String(e)

// After these nothing else about the project can be trusted to work.
export const stopsSetup = (e: unknown): boolean =>
  [401, 403, 429].includes(statusOf(e))

const refused = (e: unknown): boolean => {
  const s = statusOf(e)
  return (s >= 400 && s < 500) || s === 501
}

export interface CopyIO {
  read: (target: SetupTarget) => Promise<SetupValue>
  write: (target: SetupTarget, after: SetupValue) => Promise<void>
}

// One setting at a time: read again, write once, never resend.
export async function applySetupCopy(
  items: SetupItem[],
  io: CopyIO,
  onResult: (key: string, result: SetupResult) => void,
): Promise<void> {
  let stopped = false
  for (const item of items) {
    if (item.kept) continue
    const done = (status: SetupStatus, detail?: string) => {
      onResult(item.key, { status, detail })
    }
    if (stopped) {
      done('not_tried')
      continue
    }
    let current: SetupValue
    try {
      current = await io.read(item.target)
    } catch (e) {
      stopped = stopsSetup(e)
      done('not_checked', textOf(e))
      continue
    }
    if (!sameValue(current, item.now)) {
      done('changed_since_plan')
      continue
    }
    try {
      await io.write(item.target, item.after)
      done('changed')
    } catch (e) {
      stopped = stopsSetup(e)
      if (refused(e)) {
        done('refused', textOf(e))
        continue
      }
      const got = await io.read(item.target).catch(() => null)
      done(got && sameValue(got, item.after) ? 'changed' : 'unclear', textOf(e))
    }
  }
}

export interface RepairIO {
  read: (app: string) => Promise<HookSource>
  register: (app: string) => Promise<HookSource>
}

function outcome(s: HookSource): SetupResult {
  const reg = s.webhook_registration
  switch (reg?.state) {
    case 'registered':
      return { status: 'repaired' }
    case 'found':
      return { status: 'hook_exists' }
    case 'registering':
      return { status: 'registering' }
    case 'failed':
      return { status: 'failed', detail: reg.error }
    default:
      return { status: 'unclear' }
  }
}

export async function repairHooks(
  apps: string[],
  io: RepairIO,
  onResult: (app: string, result: SetupResult) => void,
): Promise<void> {
  let stopped = false
  // A 403 with a code is about the account, without one it is about that app.
  const account = (e: unknown) =>
    statusOf(e) === 401 ||
    statusOf(e) === 429 ||
    (statusOf(e) === 403 && e instanceof ApiError && !!e.code)
  for (const app of apps) {
    if (stopped) {
      onResult(app, { status: 'not_tried' })
      continue
    }
    let current: HookSource
    try {
      current = await io.read(app)
    } catch (e) {
      stopped = account(e)
      onResult(app, { status: 'not_checked', detail: textOf(e) })
      continue
    }
    const problem = classifyHook(app, current)
    if (!problem?.repairable) {
      onResult(app, { status: problem ? 'changed_since_plan' : 'already_ok' })
      continue
    }
    try {
      onResult(app, outcome(await io.register(app)))
    } catch (e) {
      stopped = account(e)
      if (refused(e)) {
        onResult(app, { status: 'refused', detail: textOf(e) })
        continue
      }
      const got = await io.read(app).catch(() => null)
      onResult(
        app,
        got && ['repaired', 'hook_exists'].includes(outcome(got).status)
          ? outcome(got)
          : { status: 'unclear', detail: textOf(e) },
      )
    }
  }
}

// ref: afa947fb5c33
