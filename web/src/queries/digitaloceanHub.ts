// Matches internal/dohub and /api/v1/digitalocean (root only). Reads and writes share cfRequest for typed error codes.

import {
  keepPreviousData,
  queryOptions,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type { HubPlan } from '../components/hubWrite/HubWriteFlow'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { CfApiError, cfRequest, readCfError } from './cloudflareApi'

export type DoKind =
  | 'droplets'
  | 'domains'
  | 'volumes'
  | 'firewalls'
  | 'load_balancers'
  | 'kubernetes_clusters'

export const DO_KINDS: readonly DoKind[] = [
  'droplets',
  'domains',
  'volumes',
  'firewalls',
  'load_balancers',
  'kubernetes_clusters',
]

export interface DoCheck {
  status: 'active' | 'limited' | 'invalid'
  valid: boolean
  account_readable: boolean
  account_status?: string
  readable_kinds: string[]
  missing_kinds: string[]
  not_readable_kinds: string[]
  counts: Partial<Record<string, number>>
  checked_at: string
}

export interface DoStatus {
  connected: boolean
  check?: DoCheck
  checked_at?: string
  help: { token_url: string; scope: string }
}

export interface DoItem {
  provider: string
  kind: string
  id: string
  name: string
  status: string
  region: string
  size: string
  ips: string[] | null
  tags: string[] | null
  created_at: string
  attrs: Record<string, string> | null
}

export interface DoInventory {
  kind: string
  domain?: string
  items: DoItem[]
  total: number
  limit: number
  offset: number
}

export interface DoRuleTarget {
  addresses?: string[]
  droplet_ids?: number[]
  load_balancer_uids?: string[]
  kubernetes_ids?: string[]
  tags?: string[]
}

export interface DoRule {
  protocol: string
  ports?: string
  sources?: DoRuleTarget
  destinations?: DoRuleTarget
}

export interface DoFirewall {
  id: string
  name: string
  inbound_rules: DoRule[] | null
  outbound_rules: DoRule[] | null
}

export interface DoRuleChange {
  direction: 'inbound' | 'outbound'
  rule: DoRule
}

export interface DoRecord {
  id?: string
  type: string
  name: string
  data: string
  ttl?: number
  priority?: number
  port?: number
  weight?: number
  flags?: number
  tag?: string
}

export interface DoAction {
  id: string
  type: string
  // in-progress, completed or errored
  status: string
  started: string
  completed: string
}

export type DoPlan = HubPlan

export interface DoWriteResult {
  resource: { kind: string; id: string; name: string; domain?: string }
  action?: DoAction
  actions: DoAction[]
}

export type DropletVerb =
  'power_on' | 'power_cycle' | 'reboot' | 'shutdown' | 'power_off'

export interface DoWriteReq {
  method: 'POST' | 'PUT' | 'DELETE'
  path: string
  body?: Record<string, unknown>
}

const BASE = '/api/v1/digitalocean'
export const doKey = ['digitalocean'] as const
export const doStatusKey = [...doKey, 'status'] as const
const inventoryKey = [...doKey, 'inventory'] as const

// Page size is a deployment knob, never a literal in a component.
export const DO_PAGE_SIZE = (() => {
  const n = Number(import.meta.env.VITE_DIGITALOCEAN_PAGE_SIZE)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 25
})()

// Prefill for new DNS records; DigitalOcean's own default when unset.
export const DO_DEFAULT_TTL = (() => {
  const n = Number(import.meta.env.VITE_DIGITALOCEAN_DEFAULT_TTL)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 1800
})()

export function doStatusQueryOptions() {
  return queryOptions({
    queryKey: doStatusKey,
    retry: false,
    staleTime: pollMs('steady'),
    queryFn: ({ signal }) =>
      cfRequest<DoStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch digitalocean connection failed',
      }),
  })
}

export function useDoStatus() {
  return useQuery(doStatusQueryOptions())
}

export type ConnectDoInput = { token: string; allowNarrower: boolean }

export function useConnectDo() {
  return useApiMutation<DoStatus, ConnectDoInput>({
    meta: { errorToast: false },
    invalidate: [doKey],
    fn: ({ token, allowNarrower }) =>
      cfRequest<DoStatus>(BASE, {
        method: 'PUT',
        body: { token, allow_narrower: allowNarrower },
        fallbackMessage: 'connect digitalocean failed',
      }),
  })
}

export function useRecheckDo() {
  return useApiMutation<DoStatus, void>({
    meta: { errorToast: false },
    invalidate: [doKey],
    fn: () =>
      cfRequest<DoStatus>(`${BASE}/recheck`, {
        method: 'POST',
        fallbackMessage: 'recheck digitalocean failed',
      }),
  })
}

export function useDisconnectDo() {
  return useApiMutation<null, void>({
    meta: { errorToast: false },
    invalidate: [doKey],
    fn: () =>
      cfRequest<null>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect digitalocean failed',
      }),
  })
}

export function doInventoryQueryOptions(
  kind: string,
  limit: number,
  offset: number,
  domain?: string,
) {
  const extra = domain ? `&domain=${encodeURIComponent(domain)}` : ''
  return queryOptions({
    queryKey: [...inventoryKey, kind, domain ?? '', limit, offset] as const,
    retry: false,
    staleTime: pollMs('steady'),
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      cfRequest<DoInventory>(
        `${BASE}/inventory?kind=${kind}&limit=${limit}&offset=${offset}${extra}`,
        { signal, fallbackMessage: 'fetch digitalocean inventory failed' },
      ),
  })
}

export function useDoInventory(
  kind: string,
  limit: number,
  offset: number,
  domain?: string,
) {
  return useQuery(doInventoryQueryOptions(kind, limit, offset, domain))
}

const isDone = (a: DoAction | undefined) =>
  a?.status === 'completed' || a?.status === 'errored'

// Polls on the live tier until the action settles, then stops.
export function useDoAction(id: string) {
  return useQuery<DoAction>({
    queryKey: [...doKey, 'action', id] as const,
    retry: false,
    refetchInterval: (q) => (isDone(q.state.data) ? false : pollMs('live')),
    queryFn: ({ signal }) =>
      cfRequest<DoAction>(`${BASE}/actions/${encodeURIComponent(id)}`, {
        signal,
        fallbackMessage: 'fetch digitalocean action failed',
      }),
  })
}

const enc = encodeURIComponent

export const rulesReq = (
  id: string,
  inbound: DoRule[],
  outbound: DoRule[],
): DoWriteReq => ({
  method: 'PUT',
  path: `/firewalls/${enc(id)}/rules`,
  body: { inbound_rules: inbound, outbound_rules: outbound },
})

export const dropletActionReq = (
  id: string,
  verb: DropletVerb,
): DoWriteReq => ({
  method: 'POST',
  path: `/droplets/${enc(id)}/actions/${verb}`,
})

export const snapshotReq = (id: string, name: string): DoWriteReq => ({
  method: 'POST',
  path: `/droplets/${enc(id)}/snapshot`,
  body: { name },
})

export const tagsReq = (id: string, tags: string[]): DoWriteReq => ({
  method: 'PUT',
  path: `/droplets/${enc(id)}/tags`,
  body: { tags },
})

export const recordSaveReq = (domain: string, rec: DoRecord): DoWriteReq => ({
  method: rec.id ? 'PUT' : 'POST',
  path: rec.id
    ? `/domains/${enc(domain)}/records/${enc(rec.id)}`
    : `/domains/${enc(domain)}/records`,
  body: { ...rec, id: undefined },
})

export const recordDeleteReq = (domain: string, id: string): DoWriteReq => ({
  method: 'DELETE',
  path: `/domains/${enc(domain)}/records/${enc(id)}`,
})

export const planDoWrite = (r: DoWriteReq) =>
  cfRequest<DoPlan>(`${BASE}${r.path}`, {
    method: r.method,
    body: { ...r.body, dry_run: true },
    fallbackMessage: 'plan digitalocean change failed',
  })

export function useDoFirewall(id: string) {
  return useQuery({
    queryKey: [...doKey, 'firewall', id] as const,
    retry: false,
    gcTime: 0,
    queryFn: ({ signal }) =>
      // An empty inbound dry run answers the current rules without changing anything.
      cfRequest<HubPlan<DoFirewall>>(`${BASE}/firewalls/${enc(id)}/rules`, {
        method: 'PUT',
        body: { inbound_rules: [], dry_run: true },
        signal,
        fallbackMessage: 'fetch digitalocean firewall failed',
      }),
  })
}

// A partly applied tag change answers 502 with the tags the droplet has now.
export class DoTagsError extends CfApiError {
  readonly tags: string[]

  constructor(cause: CfApiError, tags: string[]) {
    super(cause.status, cause.message, cause.code ?? '')
    this.tags = tags
  }
}

export const isDoTagsError = (e: unknown): e is DoTagsError =>
  e instanceof DoTagsError

async function doWrite(r: DoWriteReq): Promise<DoWriteResult> {
  const res = await fetch(`${BASE}${r.path}`, {
    method: r.method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...r.body, dry_run: false }),
  })
  if (res.ok) return (await res.json()) as DoWriteResult
  const partial = (await res
    .clone()
    .json()
    .catch(() => null)) as { tags?: unknown } | null
  const err = await readCfError(res, 'digitalocean write failed')
  const tags = partial?.tags
  if (Array.isArray(tags) && tags.every((x) => typeof x === 'string'))
    throw new DoTagsError(err, tags)
  throw err
}

// Only called after a plan was shown; refreshes the lists the write touched.
export function useApplyDoWrite() {
  const queryClient = useQueryClient()
  return useApiMutation<DoWriteResult, DoWriteReq>({
    meta: { errorToast: false },
    invalidate: [inventoryKey, [...doKey, 'firewall']],
    fn: doWrite,
    // The droplet changed even though the call failed, so the list is stale.
    onError: (e) => {
      if (isDoTagsError(e))
        void queryClient.invalidateQueries({ queryKey: inventoryKey })
    },
  })
}

// ref: e771bee4c060
