import type { AttentionItem } from './attention'
import type { ActionSpec, SuggestionSpec } from './fleetSuggestions'
import { errorCause, type ErrorCause } from './plainError'

export type ProblemResource =
  'app' | 'server' | 'domain' | 'database' | 'system'

export type HeadlineKey =
  | 'appStart'
  | 'appFailing'
  | 'updateFailed'
  | 'copy'
  | 'portTaken'
  | 'runtime'
  | 'diskFull'
  | 'diskLow'
  | 'check'
  | 'backup'
  | 'tokens'
  | 'capacity'
  | 'appsDiskFull'
  | 'plain'
  | 'generic'

export type WhyKey =
  | ErrorCause
  | 'unknown'
  | 'copy'
  | 'port'
  | 'runtime'
  | 'disk'
  | 'check'
  | 'backup'
  | 'tokens'
  | 'capacity'
  | 'task'
  | 'node'
  | 'cert'
  | 'generic'

export type ActionKey =
  | 'recreate'
  | 'restart'
  | 'rollback'
  | 'redeploy'
  | 'cleanup'
  | 'seeCheck'
  | 'backup'
  | 'review'
  | 'retryCopy'
  | 'backupNow'
  | 'drill'
  | 'runTask'

export interface Problem {
  id: string
  // Every attention id folded into this row, for silencing.
  ids: string[]
  tone: 'danger' | 'warning'
  resource: ProblemResource
  name: string
  image?: string
  headline: { key: HeadlineKey; name: string; count: number; port: string }
  why: WhyKey
  // A label is only set when the server already named the action plainly.
  action: { key: ActionKey; label?: string; spec: ActionSpec }
  logs?: ActionSpec
  raw: string
  askAi?: ActionSpec
}

const MAX_TITLE = 70
const MAX_LABEL = 24

function isPlain(text: string): boolean {
  return text.length <= MAX_TITLE && !text.includes('\n') && !errorCause(text)
}

function rawOf(items: AttentionItem[]): string {
  const lines = items.flatMap((i) => [i.title, i.detail, i.copy?.technical])
  const unique = [...new Set(lines.filter((l): l is string => Boolean(l)))]
  // Feed rows carry cut-off copies of the same error; keep only the whole one.
  return unique
    .filter((l) => {
      const stem = l.replace(/^[^"]*?: (?=create )|\.\.\.$/g, '')
      return !(
        l.endsWith('...') && unique.some((o) => o !== l && o.includes(stem))
      )
    })
    .join('\n')
}

function appOf(item: AttentionItem): string | null {
  if (item.target.kind === 'app') return item.target.name
  if (item.target.kind === 'deploy') return item.target.app
  return null
}

function groupKeyOf(item: AttentionItem): string {
  const app = appOf(item)
  if (app) return `app:${app}`
  return item.copy?.code ? `copy:${item.copy.code}` : item.id
}

type Built = Pick<Problem, 'resource' | 'name' | 'why' | 'action'> & {
  key: HeadlineKey
  port?: string
  image?: string
  logs?: ActionSpec
}

function appProblem(name: string, items: AttentionItem[]): Built {
  const failing = items.find((i) => i.target.kind === 'app')
  const deploy = items.find((i) => i.target.kind === 'deploy')?.target
  const cause = errorCause(rawOf(items))
  const image = deploy?.kind === 'deploy' ? deploy.image : undefined
  const rollback = deploy?.kind === 'deploy' ? deploy.lastGoodImage : undefined

  // A restart bumps the container name, which is what clears a name clash.
  let action: Problem['action'] = {
    key: cause === 'nameTaken' ? 'recreate' : 'restart',
    spec: { kind: 'restart', app: name },
  }
  if (cause === 'disk') {
    action = { key: 'cleanup', spec: { kind: 'cleanup' } }
  } else if (cause !== 'nameTaken') {
    if (rollback) {
      action = {
        key: 'rollback',
        spec: { kind: 'redeploy', app: name, image: rollback },
      }
    } else if (failing?.fix) {
      action = {
        key: 'review',
        label: failing.fix.label,
        spec: { kind: 'path', to: failing.fix.to },
      }
    } else if (image) {
      action = { key: 'redeploy', spec: { kind: 'redeploy', app: name, image } }
    }
  }
  const stopped =
    cause !== null || /CreateFailed|StartFailed/.test(rawOf(items))
  return {
    resource: 'app',
    name,
    image,
    key: !failing ? 'updateFailed' : stopped ? 'appStart' : 'appFailing',
    why: cause ?? 'unknown',
    action,
    logs: { kind: 'logs', app: name },
  }
}

function doctorProblem(item: AttentionItem, fallback: Built): Built {
  const code = item.legacyIds?.[0]?.replace(/^doctor:/, '') ?? ''
  const name = item.id.replace(/^doctor:/, '')
  const base: Built = {
    ...fallback,
    resource: 'system',
    name,
    action: { key: 'seeCheck', spec: { kind: 'system' } },
  }
  const port = /^port_(\d+)$/.exec(code)?.[1]
  if (port) {
    return errorCause(item.detail) === 'portTaken'
      ? { ...base, key: 'portTaken', port, why: 'port' }
      : { ...base, key: 'check', why: 'check' }
  }
  if (code === 'container_runtime') {
    return { ...base, key: 'runtime', why: 'runtime' }
  }
  return { ...base, key: 'check', why: errorCause(item.detail) ?? 'check' }
}

function singleProblem(
  item: AttentionItem,
  spec: SuggestionSpec | undefined,
): Built | null {
  const primary = spec?.actions.find((a) => a.primary) ?? spec?.actions[0]
  if (!primary) return null
  const short = primary.label.length <= MAX_LABEL
  const fallback: Built = {
    resource: 'system',
    name: item.title,
    key: isPlain(item.title) ? 'plain' : 'generic',
    why: errorCause(item.detail) ?? 'generic',
    action: {
      key: 'review',
      label: short ? primary.label : undefined,
      spec: primary.spec,
    },
  }
  if (item.id.startsWith('doctor:')) return doctorProblem(item, fallback)
  if (item.id === 'disk') {
    return {
      ...fallback,
      key: item.severity === 'critical' ? 'diskFull' : 'diskLow',
      why: 'disk',
      action: { key: 'cleanup', spec: primary.spec },
    }
  }
  switch (item.kind) {
    case 'scheduled_task_failing':
      return {
        ...fallback,
        resource: 'app',
        why: 'task',
        action:
          primary.spec.kind === 'run-task'
            ? { key: 'runTask', spec: primary.spec }
            : fallback.action,
      }
    case 'backup_unprotected':
      return {
        ...fallback,
        resource: 'database',
        key: 'backup',
        why: 'backup',
        action: { key: 'backup', spec: primary.spec },
      }
    case 'backup_overdue':
      // A late volume backup links to its app and has no database action.
      if (
        primary.spec.kind === 'path' &&
        primary.spec.to.startsWith('/apps/')
      ) {
        return { ...fallback, resource: 'app', why: 'backup' }
      }
      return {
        ...fallback,
        resource: 'database',
        action: { key: 'backupNow', spec: primary.spec },
      }
    case 'restore_drill_failed':
      return {
        ...fallback,
        resource: 'database',
        action: { key: 'drill', spec: primary.spec },
      }
    case 'token_expired_in_use':
      return { ...fallback, key: 'tokens', why: 'tokens' }
    case 'node_capacity':
      return {
        ...fallback,
        resource: 'server',
        name: item.id.slice(item.id.indexOf(':') + 1),
        key: 'capacity',
        why: 'capacity',
      }
  }
  if (item.target.kind === 'node') {
    return { ...fallback, resource: 'server', why: 'node' }
  }
  if (item.target.kind === 'domain') {
    return { ...fallback, resource: 'domain', why: 'cert' }
  }
  return fallback
}

/** buildProblems folds attention items into one row per root cause, worst first. */
export function buildProblems(
  items: AttentionItem[],
  specs: SuggestionSpec[],
): Problem[] {
  const specById = new Map(specs.map((s) => [s.id, s]))
  const groups = new Map<string, AttentionItem[]>()
  for (const item of items) {
    // Info items never reach the suggestion list, so they never make a row.
    if (!specById.has(item.id)) continue
    const key = groupKeyOf(item)
    groups.set(key, [...(groups.get(key) ?? []), item])
  }
  const out: Problem[] = []
  for (const [key, members] of groups) {
    const first = members[0]
    if (!first) continue
    const app = appOf(first)
    const spec = specById.get(first.id)
    let built: Built | null
    if (app) built = appProblem(app, members)
    else if (first.copy?.code && spec) {
      const database = first.copy.database
      built = {
        resource: 'database',
        name: database ?? '',
        key: 'copy',
        why: 'copy',
        action: {
          key: database ? 'retryCopy' : 'review',
          spec: spec.actions[0]?.spec ?? { kind: 'system' },
        },
      }
    } else built = singleProblem(first, spec)
    if (!built) continue
    const { key: headline, port = '', ...rest } = built
    out.push({
      ...rest,
      id: key,
      ids: members.map((m) => m.id),
      tone: members.some((m) => m.severity === 'critical')
        ? 'danger'
        : 'warning',
      headline: {
        key: headline,
        name: built.name,
        count: members.length,
        port,
      },
      raw: rawOf(members),
      askAi: spec?.actions.find((a) => a.spec.kind === 'ask-ai')?.spec,
    })
  }
  return foldDiskFull(out).sort(
    (a, b) => Number(b.tone === 'danger') - Number(a.tone === 'danger'),
  )
}

// One cleanup fixes every app a full disk stopped, so they share a row.
function foldDiskFull(problems: Problem[]): Problem[] {
  const apps = problems.filter((p) => p.resource === 'app' && p.why === 'disk')
  const first = apps[0]
  if (!first || apps.length < 2) return problems
  const members = [...apps, ...problems.filter((p) => p.id === 'disk')]
  const merged: Problem = {
    id: 'apps-disk-full',
    ids: members.flatMap((p) => p.ids),
    tone: members.some((p) => p.tone === 'danger') ? 'danger' : 'warning',
    resource: 'server',
    name: apps.map((p) => p.name).join(', '),
    headline: {
      key: 'appsDiskFull',
      name: '',
      count: apps.length,
      port: '',
    },
    why: 'disk',
    action: { key: 'cleanup', spec: { kind: 'cleanup' } },
    raw: members.map((p) => `${p.name}: ${p.raw}`).join('\n'),
    askAi: first.askAi,
  }
  return [merged, ...problems.filter((p) => !members.includes(p))]
}

// ref: 4d3600098430
