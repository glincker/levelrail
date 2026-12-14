// Matches POST /api/v1/domains/attach and /detach. Both take dry_run and
// answer with the same steps strip, including inside a 502 body.

import { CfApiError, readCfError } from './cloudflareApi'
import { useApiMutation } from './useApiMutation'
import { domainKeys } from './domains'

export type AttachTarget = 'server_ip' | 'tunnel' | 'custom'
export type StepId =
  'resolve_zone' | 'tunnel_route' | 'dns_record' | 'app_domain' | 'cert'
export interface AttachStep {
  id: StepId
  status: 'done' | 'planned' | 'skipped' | 'failed'
  detail?: string
}

export interface AttachInput {
  app_id: string
  hostname: string
  target: AttachTarget
  custom_target?: string
  tunnel_id?: string
  service?: string
  proxied: boolean
}

export interface AttachRecord {
  type: string
  name: string
  content: string
  proxied?: boolean
}

export interface AttachResult {
  hostname: string
  app_id: string
  zone_id?: string
  zone?: string
  manual?: boolean
  dry_run?: boolean
  record?: AttachRecord
  records?: AttachRecord[]
  tunnel_route?: { tunnel_id: string; hostname: string; service: string } | null
  steps: AttachStep[]
  status: string
}

export interface DetachInput {
  app_id: string
  hostname: string
  remove_dns: boolean
  force: boolean
}

export interface DetachResult {
  hostname: string
  removed_domain: boolean
  dns: { planned: AttachRecord[]; removed: AttachRecord[] } | null
  steps: AttachStep[]
  status: 'detached' | 'planned'
}

// Carries the steps a 502 body reports so the strip still renders.
export class AttachError extends CfApiError {
  readonly steps: AttachStep[]
  constructor(base: CfApiError, steps: AttachStep[]) {
    super(base.status, base.message, base.code ?? '', {
      action: base.action,
      hostname: base.hostname,
    })
    this.steps = steps
  }
}

export const stepsOf = (e: unknown): AttachStep[] =>
  e instanceof AttachError ? e.steps : []

async function post<T>(path: string, body: unknown, fallback: string) {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (res.ok) return (await res.json()) as T
  const steps = ((await res
    .clone()
    .json()
    .catch(() => null)) ?? {}) as { steps?: AttachStep[] }
  const err = await readCfError(res, fallback)
  throw new AttachError(err, Array.isArray(steps.steps) ? steps.steps : [])
}

export const attachRequest = (input: AttachInput, dry_run: boolean) =>
  post<AttachResult>(
    '/api/v1/domains/attach',
    { ...input, dry_run },
    'Could not attach the domain',
  )

export const detachRequest = (input: DetachInput, dry_run: boolean) =>
  post<DetachResult>(
    '/api/v1/domains/detach',
    { ...input, dry_run },
    'Could not detach the domain',
  )

const refresh = () => [domainKeys.all, ['dns'], ['apps']]

export function useAttachDomain() {
  return useApiMutation<AttachResult, { input: AttachInput; dryRun: boolean }>({
    meta: { errorToast: false },
    fn: ({ input, dryRun }) => attachRequest(input, dryRun),
    invalidate: (v) => (v.dryRun ? [] : refresh()),
  })
}

export function useDetachDomain() {
  return useApiMutation<DetachResult, { input: DetachInput; dryRun: boolean }>({
    meta: { errorToast: false },
    fn: ({ input, dryRun }) => detachRequest(input, dryRun),
    invalidate: (v) => (v.dryRun ? [] : refresh()),
  })
}

export const isDnsNotManaged = (e: unknown) =>
  e instanceof CfApiError && e.code === 'dns_not_managed'

// ref: b611053a77aa
