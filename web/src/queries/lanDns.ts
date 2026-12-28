// /api/v1/settings/lan-dns (internal/api/lan_dns.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type LanDnsKind =
  'pihole' | 'adguard' | 'technitium' | 'opnsense' | 'mikrotik' | 'unifi'

export interface LanDnsRecord {
  name: string
  type: string
  value: string
}

export interface LanDnsTaken {
  name: string
  want: string
  have: string[]
}

/** A name that is published only after a person confirms it. */
export interface LanDnsHeld {
  name: string
  app: string
}

export interface LanDnsPlan {
  address?: string
  add: LanDnsRecord[]
  remove: LanDnsRecord[]
  conflicts: LanDnsTaken[]
  present: LanDnsRecord[]
  skipped: string[]
  new_zones: string[]
  pending: LanDnsHeld[]
  hash: string
}

export interface LanDnsRun {
  at: string
  trigger: string
  actor?: string
  added: LanDnsRecord[]
  removed: LanDnsRecord[]
  conflicts: LanDnsTaken[]
  skipped: string[]
  pending: LanDnsHeld[]
  error?: string
}

export interface LanDnsResult {
  dry_run: boolean
  plan: LanDnsPlan
  run?: LanDnsRun
  leftover?: LanDnsRecord[]
  leftover_zones?: string[]
  /** plan_changed: nothing was written, plan is the current one. */
  code?: string
}

export interface LanDnsStatus {
  connected: boolean
  kind: LanDnsKind | ''
  url: string
  username?: string
  zone: string
  address?: string
  effective_address?: string
  connected_by?: string
  records: LanDnsRecord[]
  last_run?: LanDnsRun
}

export type LanDnsAction =
  | {
      action: 'connect'
      kind: LanDnsKind
      url: string
      username: string
      credential: string
      zone: string
      address: string
    }
  | { action: 'sync' }
  | { action: 'disconnect'; force: boolean }

const BASE = '/api/v1/settings/lan-dns'

export const LAN_DNS_PRIVATE_SETTING = 'networking.lan_dns_allow_private'

export const lanDnsKeys = {
  all: ['lan-dns'] as const,
}

export const lanDnsStatusQueryOptions = () =>
  queryOptions({
    queryKey: lanDnsKeys.all,
    queryFn: async () => {
      const res = await fetch(BASE)
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `local DNS status failed: ${res.status}`),
        )
      }
      return (await res.json()) as LanDnsStatus
    },
    staleTime: 10_000,
    retry: false,
  })

export function useLanDnsStatus(enabled: boolean, refetchMs: number) {
  return useQuery({
    ...lanDnsStatusQueryOptions(),
    enabled,
    refetchInterval: (q) => (q.state.data?.connected ? refetchMs : false),
  })
}

/** Without planHash the server only returns the plan. */
export function useLanDnsAction() {
  return useApiMutation<
    LanDnsResult,
    { request: LanDnsAction; planHash?: string }
  >({
    meta: { errorToast: false },
    gcTime: 0,
    invalidate: (_, data) => (data.run ? [lanDnsKeys.all] : []),
    fn: async ({ request, planHash }) => {
      const { action, ...body } = request
      const res = await fetch(`${BASE}/${action}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          ...body,
          confirm: planHash !== undefined,
          plan_hash: planHash,
        }),
      })
      if (res.status === 409) {
        const changed = (await res
          .clone()
          .json()
          .catch(() => null)) as LanDnsResult | null
        if (changed?.code === 'plan_changed') return changed
      }
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `local DNS failed: ${res.status}`),
        )
      }
      return (await res.json()) as LanDnsResult
    },
  })
}

// ref: 99b38560846a
