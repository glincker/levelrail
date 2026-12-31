// Composes the project setup view from existing routes; there is no setup endpoint.
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import {
  applySetupCopy,
  classifyDeliveries,
  classifyHook,
  fieldsValue,
  modeWord,
  refusesDefaultMove,
  repairHooks,
  stopsSetup,
  type CopyIO,
  type DefaultSet,
  type HookDelivery,
  type HookProblem,
  type HookSource,
  type SetupItem,
  type SetupQuota,
  type SetupResult,
  type SetupSnapshot,
  type SetupTarget,
  type SetupValue,
} from '../lib/projectSetup'
import { environmentDefaultsKeys } from './environmentDefaults'
import { environmentKeys } from './environments'
import { quotaKeys } from './quotas'
import { useApiMutation } from './useApiMutation'

export const projectSetupKeys = {
  all: ['project-setup'] as const,
  snapshot: (id: string) => [...projectSetupKeys.all, 'snapshot', id] as const,
  hooks: (id: string) => [...projectSetupKeys.all, 'hooks', id] as const,
}

const enc = encodeURIComponent
const projectUrl = (id: string) => `/api/v1/projects/${enc(id)}`
const envUrl = (id: string) => `/api/v1/environments/${enc(id)}`
const quotaUrl = (scope: 'project' | 'environment', id: string) =>
  `${scope === 'project' ? projectUrl(id) : envUrl(id)}/quota`
const sourceUrl = (app: string) => `/api/v1/apps/${enc(app)}/git-source`

const get = <T>(url: string, signal?: AbortSignal) =>
  apiRequest<T>(url, { fallbackMessage: 'load project setup failed', signal })

const send = <T>(method: string, url: string, body?: unknown) =>
  apiRequest<T>(url, { method, body, fallbackMessage: 'change failed' })

interface ProjectDoc {
  id: string
  name: string
  default_environment_id?: string
}
interface EnvDoc {
  id: string
  name: string
  kind?: string
  protected: boolean
}
interface RetentionDoc {
  keep_runs: number
  keep_days: number
  own: boolean
}
interface ScanDoc {
  policy: string
  set: boolean
}
interface SigningDoc {
  mode: string
  effective_mode: string
  keys: { pem: string }[]
}

const unserved = (e: unknown) =>
  e instanceof ApiError && (e.status === 404 || e.status === 501)

export async function loadSetupSnapshot(
  id: string,
  signal?: AbortSignal,
): Promise<SetupSnapshot> {
  let partial = false
  const part = async <T>(url: string): Promise<T | null> => {
    try {
      return await get<T>(url, signal)
    } catch (e) {
      if (!unserved(e)) throw e
      partial = true
      return null
    }
  }
  const project = await get<ProjectDoc>(projectUrl(id), signal)
  const quota = await part<SetupQuota>(quotaUrl('project', id))
  const retention = await part<RetentionDoc>(
    `${projectUrl(id)}/artifact-retention`,
  )
  const scan = await part<ScanDoc>(`${projectUrl(id)}/supply-chain-policy`)
  const signing = await part<SigningDoc>(`${projectUrl(id)}/image-signing`)
  const envs =
    (await get<EnvDoc[] | null>(`${projectUrl(id)}/environments`, signal)) ?? []
  const out: SetupSnapshot['envs'] = []
  for (const e of envs) {
    out.push({
      id: e.id,
      name: e.name,
      kind: e.kind ?? '',
      protected: e.protected,
      quota: await part<SetupQuota>(quotaUrl('environment', e.id)),
      defaults: await part<DefaultSet>(`${envUrl(e.id)}/defaults`),
    })
  }
  return {
    id: project.id,
    name: project.name,
    defaultEnvId: project.default_environment_id ?? '',
    quota,
    retention,
    scan,
    signing: signing && {
      mode: signing.mode,
      effective_mode: signing.effective_mode,
      keys: signing.keys.map((k) => k.pem),
    },
    envs: out,
    partial:
      partial ||
      (!!project.default_environment_id &&
        !out.some((e) => e.id === project.default_environment_id)),
  }
}

export interface ProjectHooks {
  problems: HookProblem[]
  // Apps whose webhook could not be read.
  unread: string[]
}

export async function loadProjectHooks(
  id: string,
  signal?: AbortSignal,
): Promise<ProjectHooks> {
  const apps =
    (await get<{ name: string }[] | null>(`${projectUrl(id)}/apps`, signal)) ??
    []
  const sources =
    (await get<{ service_name: string }[] | null>(
      '/api/v1/apps/git-sources',
      signal,
    )) ?? []
  const connected = new Set(sources.map((s) => s.service_name))
  const out: ProjectHooks = { problems: [], unread: [] }
  for (const { name } of apps.filter((a) => connected.has(a.name))) {
    try {
      const source = await get<HookSource>(sourceUrl(name), signal)
      let found = classifyHook(name, source)
      if (!found) {
        const late = classifyDeliveries(
          name,
          (await get<HookDelivery[] | null>(
            `/api/v1/apps/${enc(name)}/webhook-deliveries`,
            signal,
          )) ?? [],
        )
        found = late && { ...late, polled: !!source.poll?.enabled }
      }
      if (found) out.problems.push(found)
    } catch (e) {
      // A plain 403 is about this app; the rest is about the caller.
      if (
        stopsSetup(e) &&
        !(e instanceof ApiError && e.status === 403 && !e.code)
      )
        throw e
      out.unread.push(name)
    }
  }
  return out
}

export function useSetupSnapshot(id: string) {
  return useQuery({
    queryKey: projectSetupKeys.snapshot(id),
    queryFn: ({ signal }) => loadSetupSnapshot(id, signal),
    enabled: id !== '',
    retry: false,
  })
}

export function useProjectHooks(id: string) {
  return useQuery({
    queryKey: projectSetupKeys.hooks(id),
    queryFn: ({ signal }) => loadProjectHooks(id, signal),
    retry: false,
  })
}

async function readTarget(t: SetupTarget): Promise<SetupValue> {
  switch (t.kind) {
    case 'quota':
      return fieldsValue(
        'quota',
        t.fields,
        (await get<SetupQuota>(quotaUrl(t.scope, t.id))).limits,
      )
    case 'defaults':
      return fieldsValue(
        'defaults',
        t.fields,
        await get<DefaultSet>(`${envUrl(t.id)}/defaults`),
      )
    case 'protected': {
      const envs = await get<EnvDoc[]>(
        `${projectUrl(t.projectId)}/environments`,
      )
      const env = envs.find((e) => e.id === t.envId)
      return {
        type: 'word',
        word: env ? (env.protected ? 'on' : 'off') : 'none',
      }
    }
    case 'retention': {
      const r = await get<RetentionDoc>(
        `${projectUrl(t.projectId)}/artifact-retention`,
      )
      return { type: 'retention', runs: r.keep_runs, days: r.keep_days }
    }
    case 'scan': {
      const s = await get<ScanDoc>(
        `${projectUrl(t.projectId)}/supply-chain-policy`,
      )
      return { type: 'word', word: s.set ? modeWord(s.policy) : 'unset' }
    }
    case 'signing': {
      const s = await get<SigningDoc>(
        `${projectUrl(t.projectId)}/image-signing`,
      )
      return { type: 'word', word: modeWord(s.mode) }
    }
    case 'defaultEnv': {
      const id =
        (await get<ProjectDoc>(projectUrl(t.projectId)))
          .default_environment_id ?? ''
      if (id === t.beforeEnvId) {
        return t.beforeName
          ? { type: 'name', name: t.beforeName }
          : { type: 'word', word: 'none' }
      }
      if (id !== t.envId) return { type: 'name', name: id }
      const envs = await get<EnvDoc[]>(
        `${projectUrl(t.projectId)}/environments`,
      )
      return { type: 'name', name: envs.find((e) => e.id === id)?.name ?? id }
    }
  }
}

async function writeTarget(t: SetupTarget, after: SetupValue): Promise<void> {
  switch (t.kind) {
    case 'quota': {
      if (after.type !== 'fields') return
      const url = quotaUrl(t.scope, t.id)
      const cur = await get<SetupQuota>(url)
      await send('PUT', url, { ...cur.limits, ...after.values })
      return
    }
    case 'defaults':
      if (after.type !== 'fields') return
      await send('PUT', `${envUrl(t.id)}/defaults`, after.values)
      return
    case 'protected':
      // Only ever switched on.
      await send('PATCH', envUrl(t.envId), { protected: true })
      return
    case 'retention':
      if (after.type !== 'retention') return
      await send('PUT', `${projectUrl(t.projectId)}/artifact-retention`, {
        keep_runs: after.runs,
        keep_days: after.days,
      })
      return
    case 'scan':
      if (after.type !== 'word') return
      await send('PUT', `${projectUrl(t.projectId)}/supply-chain-policy`, {
        policy: after.word,
      })
      return
    case 'signing': {
      if (after.type !== 'word') return
      const url = `${projectUrl(t.projectId)}/image-signing`
      // The target keeps its own trusted keys, only the mode moves.
      const cur = await get<SigningDoc>(url)
      await send('PUT', url, {
        mode: after.word,
        keys: cur.keys.map((k) => k.pem),
      })
      return
    }
    case 'defaultEnv': {
      const project = await get<ProjectDoc>(projectUrl(t.projectId))
      const envs = await get<EnvDoc[]>(
        `${projectUrl(t.projectId)}/environments`,
      )
      const current = project.default_environment_id ?? ''
      if (refusesDefaultMove(current, t.envId, envs)) {
        throw new ApiError(409, '')
      }
      await send('PUT', `${projectUrl(t.projectId)}/default-environment`, {
        environment_id: t.envId,
      })
    }
  }
}

const copyIO: CopyIO = { read: readTarget, write: writeTarget }

const changedKeys = [
  projectSetupKeys.all,
  quotaKeys.all,
  environmentDefaultsKeys.all,
  environmentKeys.all,
  ['artifact-retention'] as const,
  ['projects'] as const,
]

export function useCopySetup() {
  return useApiMutation<
    void,
    {
      items: SetupItem[]
      onResult: (key: string, result: SetupResult) => void
    }
  >({
    meta: { errorToast: false },
    fn: ({ items, onResult }) => applySetupCopy(items, copyIO, onResult),
    invalidate: changedKeys,
  })
}

export function useRepairWebhooks(projectId: string) {
  return useApiMutation<
    void,
    { apps: string[]; onResult: (app: string, result: SetupResult) => void }
  >({
    meta: { errorToast: false },
    fn: ({ apps, onResult }) =>
      repairHooks(
        apps,
        {
          read: (app) => get<HookSource>(sourceUrl(app)),
          register: (app) =>
            send<HookSource>('POST', `${sourceUrl(app)}/webhook/register`),
        },
        onResult,
      ),
    invalidate: [projectSetupKeys.hooks(projectId)],
  })
}

// ref: 23f5dea4a3e2
