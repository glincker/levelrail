// Matches internal/cloudflarehub (Status, Check, Feature, Help) and /api/v1/cloudflare.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { cfRequest } from './cloudflareApi'
import { cfCache } from './cloudflareQueryOptions'

export interface CloudflareFeature {
  feature: string
  enabled: boolean
  evidence: 'granted' | 'probe_ok' | 'probe_denied' | 'unknown'
  missing_scope: string
  edit_url: string
  edit_proven: boolean
}

export interface CloudflareCheck {
  status: string
  valid: boolean
  token_type: 'user' | 'account' | ''
  account_id: string
  expires_at?: string
  not_before?: string
  permissions_readable: boolean
  permission_groups: string[]
  features: CloudflareFeature[]
  edit_proven_note: string
  checked_at: string
}

export interface CloudflarePermission {
  name: string
  optional: boolean
  features: string[]
}

export interface CloudflareHub {
  connected: boolean
  check?: CloudflareCheck
  checked_at?: string
  help: { token_url: string; recommended_permissions: CloudflarePermission[] }
}

export const cloudflareHubKey = ['cloudflare-hub'] as const
const BASE = '/api/v1/cloudflare'

export function cloudflareHubQueryOptions() {
  return queryOptions({
    ...cfCache('slow'),
    queryKey: cloudflareHubKey,
    retry: false,
    queryFn: ({ signal }) =>
      cfRequest<CloudflareHub>(BASE, {
        signal,
        fallbackMessage: 'fetch cloudflare connection failed',
      }),
  })
}

export function useCloudflareHub() {
  return useQuery(cloudflareHubQueryOptions())
}

export type ConnectCloudflareInput = { token: string; allowNarrower?: boolean }

export function useConnectCloudflare() {
  return useApiMutation<CloudflareHub, ConnectCloudflareInput>({
    meta: { errorToast: false },
    invalidate: [cloudflareHubKey],
    fn: ({ token, allowNarrower }) =>
      apiRequest<CloudflareHub>(BASE, {
        method: 'PUT',
        body: { token, allow_narrower: allowNarrower === true },
        fallbackMessage: 'connect cloudflare failed',
      }),
  })
}

export function useRecheckCloudflare() {
  return useApiMutation<CloudflareHub, void>({
    meta: { errorToast: false },
    invalidate: [cloudflareHubKey],
    fn: () =>
      apiRequest<CloudflareHub>(`${BASE}/recheck`, {
        method: 'POST',
        fallbackMessage: 'recheck cloudflare failed',
      }),
  })
}

// Rolls the stored user token at Cloudflare; the server answers 409 when it cannot roll.
export function useRollCloudflare() {
  return useApiMutation<CloudflareHub, void>({
    meta: { errorToast: false },
    invalidate: [cloudflareHubKey],
    fn: () =>
      apiRequest<CloudflareHub>(`${BASE}/roll`, {
        method: 'POST',
        fallbackMessage: 'roll cloudflare token failed',
      }),
  })
}

export function useDisconnectCloudflare() {
  return useApiMutation<CloudflareHub, void>({
    meta: { errorToast: false },
    invalidate: [cloudflareHubKey],
    fn: () =>
      apiRequest<CloudflareHub>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect cloudflare failed',
      }),
  })
}

// ref: c721413d514e
