// Matches internal/hetznerhub and /api/v1/hetzner (root only). Reads and writes share cfRequest for typed error codes.

import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { cfRequest } from './cloudflareApi'

export type HetznerKind =
  'servers' | 'firewalls' | 'volumes' | 'floating_ips' | 'primary_ips'

export const HETZNER_KINDS: readonly HetznerKind[] = [
  'servers',
  'firewalls',
  'volumes',
  'floating_ips',
  'primary_ips',
]

export interface HetznerCheck {
  status: 'active' | 'limited' | 'invalid'
  valid: boolean
  readable_kinds: string[]
  missing_kinds: string[]
  checked_at: string
}

export interface HetznerStatus {
  connected: boolean
  check?: HetznerCheck
  checked_at?: string
  help: { token_url: string; scope: string }
}

export interface HetznerItem {
  provider: string
  kind: string
  id: string
  name: string
  status: string
  location: string
  labels: Record<string, string> | null
  created_at: string
  attrs: Record<string, string> | null
}

export interface HetznerInventory {
  kind: HetznerKind
  items: HetznerItem[]
  total: number
  limit: number
  offset: number
}

export interface HetznerRule {
  direction: string
  protocol: string
  port?: string
  source_ips: string[] | null
  destination_ips: string[] | null
  description?: string
}

export interface HetznerFirewall {
  id: string
  name: string
  rules: HetznerRule[] | null
  applied_to: number
}

export interface HetznerAction {
  id: string
  command: string
  status: string
  progress: number
  started: string
  finished: string
  error?: { code: string; message: string } | null
}

export interface HetznerPlan<TCurrent = unknown, TChange = unknown> {
  dry_run: boolean
  resource: { kind: string; id: string; name: string }
  current: TCurrent
  change: TChange
  critical: boolean
  step_up: { required: boolean; reason?: string }
}

export interface HetznerWriteResult {
  resource: { kind: string; id: string; name: string }
  action?: HetznerAction
  actions: HetznerAction[]
  labels?: Record<string, string>
}

export type ServerVerb = 'poweron' | 'reboot' | 'shutdown'

const BASE = '/api/v1/hetzner'
export const hetznerKey = ['hetzner'] as const
export const hetznerStatusKey = [...hetznerKey, 'status'] as const
const inventoryKey = [...hetznerKey, 'inventory'] as const

// Page size is a deployment knob, never a literal in a component.
export const HETZNER_PAGE_SIZE = (() => {
  const n = Number(import.meta.env.VITE_HETZNER_PAGE_SIZE)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 25
})()

export function hetznerStatusQueryOptions() {
  return queryOptions({
    queryKey: hetznerStatusKey,
    retry: false,
    staleTime: pollMs('steady'),
    queryFn: ({ signal }) =>
      cfRequest<HetznerStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch hetzner connection failed',
      }),
  })
}

export function useHetznerStatus() {
  return useQuery(hetznerStatusQueryOptions())
}

export type ConnectHetznerInput = { token: string; allowNarrower: boolean }

export function useConnectHetzner() {
  return useApiMutation<HetznerStatus, ConnectHetznerInput>({
    meta: { errorToast: false },
    invalidate: [hetznerKey],
    fn: ({ token, allowNarrower }) =>
      cfRequest<HetznerStatus>(BASE, {
        method: 'PUT',
        body: { token, allow_narrower: allowNarrower },
        fallbackMessage: 'connect hetzner failed',
      }),
  })
}

export function useRecheckHetzner() {
  return useApiMutation<HetznerStatus, void>({
    meta: { errorToast: false },
    invalidate: [hetznerKey],
    fn: () =>
      cfRequest<HetznerStatus>(`${BASE}/recheck`, {
        method: 'POST',
        fallbackMessage: 'recheck hetzner failed',
      }),
  })
}

export function useDisconnectHetzner() {
  return useApiMutation<null, void>({
    meta: { errorToast: false },
    invalidate: [hetznerKey],
    fn: () =>
      cfRequest<null>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect hetzner failed',
      }),
  })
}

export function hetznerInventoryQueryOptions(
  kind: HetznerKind,
  limit: number,
  offset: number,
) {
  return queryOptions({
    queryKey: [...inventoryKey, kind, limit, offset] as const,
    retry: false,
    staleTime: pollMs('steady'),
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      cfRequest<HetznerInventory>(
        `${BASE}/inventory?kind=${kind}&limit=${limit}&offset=${offset}`,
        { signal, fallbackMessage: 'fetch hetzner inventory failed' },
      ),
  })
}

export function useHetznerInventory(
  kind: HetznerKind,
  limit: number,
  offset: number,
  enabled = true,
) {
  return useQuery({
    ...hetznerInventoryQueryOptions(kind, limit, offset),
    enabled,
  })
}

const isDone = (a: HetznerAction | undefined) =>
  a?.status === 'success' || a?.status === 'error'

// Polls on the live tier until the action settles, then stops.
export function useHetznerAction(id: string) {
  return useQuery<HetznerAction>({
    queryKey: [...hetznerKey, 'action', id] as const,
    retry: false,
    refetchInterval: (q) => (isDone(q.state.data) ? false : pollMs('live')),
    queryFn: ({ signal }) =>
      cfRequest<HetznerAction>(`${BASE}/actions/${encodeURIComponent(id)}`, {
        signal,
        fallbackMessage: 'fetch hetzner action failed',
      }),
  })
}

export function useHetznerFirewall(id: string) {
  return useQuery({
    queryKey: [...hetznerKey, 'firewall', id] as const,
    retry: false,
    gcTime: 0,
    queryFn: ({ signal }) =>
      // An empty dry run replace answers the current rules without changing anything.
      cfRequest<HetznerPlan<HetznerFirewall>>(
        `${BASE}/firewalls/${encodeURIComponent(id)}/rules`,
        {
          method: 'PUT',
          body: { rules: [], dry_run: true },
          signal,
          fallbackMessage: 'fetch hetzner firewall failed',
        },
      ),
  })
}

const serverPath = (id: string) => `${BASE}/servers/${encodeURIComponent(id)}`

export const planServerAction = (id: string, verb: ServerVerb) =>
  cfRequest<HetznerPlan>(`${serverPath(id)}/actions/${verb}`, {
    method: 'POST',
    body: { dry_run: true },
    fallbackMessage: 'plan hetzner action failed',
  })

export const planServerDelete = (id: string) =>
  cfRequest<HetznerPlan>(serverPath(id), {
    method: 'DELETE',
    body: { dry_run: true },
    fallbackMessage: 'plan hetzner delete failed',
  })

export const planServerLabels = (id: string, labels: Record<string, string>) =>
  cfRequest<HetznerPlan>(`${serverPath(id)}/labels`, {
    method: 'PATCH',
    body: { labels, dry_run: true },
    fallbackMessage: 'plan hetzner labels failed',
  })

export const planFirewallRules = (id: string, rules: HetznerRule[]) =>
  cfRequest<
    HetznerPlan<HetznerFirewall, { rules: HetznerRule[]; removed: number }>
  >(`${BASE}/firewalls/${encodeURIComponent(id)}/rules`, {
    method: 'PUT',
    body: { rules, dry_run: true },
    fallbackMessage: 'plan hetzner rules failed',
  })

export type ApplyVars =
  | { op: 'action'; id: string; verb: ServerVerb }
  | { op: 'delete'; id: string; confirm: string }
  | { op: 'labels'; id: string; labels: Record<string, string> }
  | { op: 'rules'; id: string; rules: HetznerRule[] }

function applyRequest(v: ApplyVars): Promise<HetznerWriteResult> {
  const fallbackMessage = 'hetzner write failed'
  switch (v.op) {
    case 'action':
      return cfRequest(`${serverPath(v.id)}/actions/${v.verb}`, {
        method: 'POST',
        body: { dry_run: false },
        fallbackMessage,
      })
    case 'delete':
      return cfRequest(serverPath(v.id), {
        method: 'DELETE',
        body: { dry_run: false, confirm: v.confirm },
        fallbackMessage,
      })
    case 'labels':
      return cfRequest(`${serverPath(v.id)}/labels`, {
        method: 'PATCH',
        body: { labels: v.labels, dry_run: false },
        fallbackMessage,
      })
    case 'rules':
      return cfRequest(`${BASE}/firewalls/${encodeURIComponent(v.id)}/rules`, {
        method: 'PUT',
        body: { rules: v.rules, dry_run: false },
        fallbackMessage,
      })
  }
}

// Only called after a plan was shown; refreshes the lists the write touched.
export function useApplyHetznerWrite() {
  return useApiMutation<HetznerWriteResult, ApplyVars>({
    meta: { errorToast: false },
    invalidate: [inventoryKey, [...hetznerKey, 'firewall']],
    fn: applyRequest,
  })
}

// ref: 7398a549e5ff
