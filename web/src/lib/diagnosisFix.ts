import type { AppDetail } from '../types/appDetail'
import type { Diagnosis, DiagnosisChange } from '../types/diagnosis'

export class StaleFixError extends Error {
  constructor(detail: string) {
    super(`The app changed since the diagnosis (${detail}). Run it again.`)
    this.name = 'StaleFixError'
  }
}

// Applies a fix's changes to a fresh copy of the app, refusing when the
// current value differs from the one the diagnosis saw. Only the field
// kinds the server emits are supported.
export function patchApp(
  app: AppDetail,
  changes: DiagnosisChange[],
  inputs: Record<string, string>,
): AppDetail {
  const next: AppDetail = structuredClone(app)
  for (const change of changes) {
    const to = change.needs_input ? (inputs[change.field] ?? '') : change.to
    if (change.needs_input && to === '') {
      throw new Error(`A value is required for ${change.field}.`)
    }
    applyChange(next, change, to)
  }
  return next
}

function applyChange(app: AppDetail, change: DiagnosisChange, to: string) {
  const { field, from } = change
  if (field === 'port') {
    if (from !== '' && String(app.port) !== from) {
      throw new StaleFixError(`port is ${app.port}`)
    }
    app.port = toInt(to, field)
    return
  }
  if (field === 'resources.memory_bytes') {
    const current = app.resources?.memory_bytes
    if (!app.resources || (from !== '' && String(current) !== from)) {
      throw new StaleFixError(`memory limit is ${current ?? 'unset'}`)
    }
    const memory = toInt(to, field)
    // Swap is memory plus swap combined, so it moves with memory or Docker refuses it.
    const swap = app.resources.swap_memory_bytes
    if (swap && swap > 0) {
      const headroom = current ? Math.max(swap - current, 0) : 0
      app.resources.swap_memory_bytes = memory + headroom
    }
    app.resources.memory_bytes = memory
    return
  }
  if (field === 'health.readiness.path') {
    const probe = app.health?.readiness
    if (!probe || probe.path !== from) {
      throw new StaleFixError(`readiness path is ${probe?.path ?? 'unset'}`)
    }
    probe.path = to
    return
  }
  if (field === 'command') {
    if (to.trim() === '') {
      throw new Error('A start command is required.')
    }
    if (app.command?.length) {
      throw new StaleFixError('a start command is already set')
    }
    // Shell form so the user's own quoting and arguments work as typed.
    app.command = ['sh', '-c', to]
    return
  }
  if (field === 'hooks.pre_deploy') {
    if (to.trim() === '') {
      throw new Error('A pre-deploy command is required.')
    }
    if ((app.hooks?.pre_deploy ?? '') !== from) {
      throw new StaleFixError('a pre-deploy command is already set')
    }
    app.hooks = { ...app.hooks, pre_deploy: to.trim() }
    return
  }
  if (field.startsWith('env.')) {
    const key = field.slice('env.'.length)
    if (
      (app.env?.[key] ?? '') !== from ||
      app.vault_env?.[key] ||
      app.database_env?.[key] ||
      app.database_attachment?.env_var === key
    ) {
      throw new StaleFixError(`${key} changed`)
    }
    app.env = { ...(app.env ?? {}), [key]: to }
    return
  }
  throw new Error(`Unsupported fix field ${field}.`)
}

// Env values the diagnosis filled in itself. A shared value added since is not
// on the app, so only a new diagnosis can tell whether they still hold.
export function readyEnvChanges(changes: DiagnosisChange[]) {
  return changes.filter((c) => c.field.startsWith('env.') && !c.needs_input)
}

export function stillOffered(diagnosis: Diagnosis, change: DiagnosisChange) {
  return (diagnosis.causes ?? []).some((cause) =>
    cause.fixes.some((fix) =>
      fix.changes.some(
        (c) =>
          c.field === change.field &&
          c.from === change.from &&
          c.to === change.to &&
          Boolean(c.needs_input) === Boolean(change.needs_input),
      ),
    ),
  )
}

const CONNECTION_PREFIX = 'connection.'

// The env var a "connect a database" fix injects, undefined for other fixes.
export function connectionEnvVar(changes: DiagnosisChange[]) {
  return changes
    .find((c) => c.field.startsWith(CONNECTION_PREFIX))
    ?.field.slice(CONNECTION_PREFIX.length)
}

export type EnvBinding =
  | { kind: 'none' }
  | { kind: 'database'; value: string }
  | { kind: 'secret' }
  // The server masks this value, so a change to it cannot be noticed here.
  | { kind: 'hidden' }
  | { kind: 'value'; value: string; raw: string }

// What the app has under envVar today, so a connect shows what it replaces.
export function envBinding(app: AppDetail, envVar: string): EnvBinding {
  const linked =
    app.database_env?.[envVar]?.database ??
    (app.database_attachment?.env_var === envVar
      ? app.database_attachment.database_name
      : undefined)
  if (linked) return { kind: 'database', value: linked }
  if (app.env_meta?.[envVar]?.value_redacted) return { kind: 'hidden' }
  const raw = app.env?.[envVar]
  if (raw) return { kind: 'value', value: maskedValue(raw), raw }
  if (app.secret_env?.includes(envVar)) return { kind: 'secret' }
  return { kind: 'none' }
}

// Only the scheme and host of a URL: a path can carry a token too.
function maskedValue(value: string): string {
  try {
    const u = new URL(value)
    if (u.host) return `${u.protocol}//${u.host}`
  } catch {
    // Not a URL, so nothing of it is safe to show.
  }
  return '***'
}

function toInt(value: string, field: string): number {
  const n = Number(value)
  if (!Number.isSafeInteger(n)) {
    throw new Error(`Invalid number for ${field}.`)
  }
  return n
}

export function formatChangeValue(field: string, value: string): string {
  if (field === 'resources.memory_bytes' && value !== '') {
    const mib = Number(value) / (1024 * 1024)
    return `${Math.round(mib)} MiB`
  }
  return value === '' ? 'unset' : value
}
