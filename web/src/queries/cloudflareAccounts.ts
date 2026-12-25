import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { cfRequest } from './cloudflareApi'
import { cfCache } from './cloudflareQueryOptions'
import { cloudflareHubKey, type CloudflareCheck } from './cloudflareHub'

export interface CloudflareAccount {
  id: string
  name: string
  primary: boolean
  check?: CloudflareCheck
  checked_at?: string
  zones: string[]
}

const BASE = '/api/v1/cloudflare/accounts'

// Under the hub key, so connect, recheck and disconnect refresh the list too.
export const cloudflareAccountsKey = [...cloudflareHubKey, 'accounts'] as const

// An account change also moves which zones and domains are reachable.
const AFFECTED = [
  cloudflareHubKey,
  ['cloudflare'],
  ['dns-setup'],
  ['dns-zone-lookup'],
]

export function cloudflareAccountsQueryOptions() {
  return queryOptions({
    ...cfCache('slow'),
    queryKey: cloudflareAccountsKey,
    retry: false,
    queryFn: ({ signal }) =>
      cfRequest<{ accounts: CloudflareAccount[] }>(BASE, {
        signal,
        fallbackMessage: 'fetch cloudflare accounts failed',
      }),
  })
}

// Root only on the server, so callers pass the root flag as `enabled`.
export function useCloudflareAccounts(enabled: boolean) {
  return useQuery({ ...cloudflareAccountsQueryOptions(), enabled })
}

export function useAddCloudflareAccount() {
  return useApiMutation<CloudflareAccount, { name: string; token: string }>({
    meta: { errorToast: false },
    invalidate: AFFECTED,
    gcTime: 0,
    fn: (body) =>
      cfRequest<CloudflareAccount>(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'add cloudflare account failed',
      }),
  })
}

export function useRenameCloudflareAccount() {
  return useApiMutation<unknown, { id: string; name: string }>({
    meta: { errorToast: false },
    invalidate: AFFECTED,
    fn: ({ id, name }) =>
      cfRequest<unknown>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body: { name },
        fallbackMessage: 'rename cloudflare account failed',
      }),
  })
}

export function useRemoveCloudflareAccount() {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    invalidate: AFFECTED,
    fn: (id) =>
      cfRequest<null>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'remove cloudflare account failed',
      }),
  })
}

// ref: ae62865bab35
