// What runs when a certificate renews, /api/v1/tls/renewal-hooks (root only).
import { queryOptions } from '@tanstack/react-query'
import { ensureOk, getJSON, retry, sendJSON } from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export interface RenewHooks {
  webhooks: { id: string; name: string; enabled: boolean }[] | null
  pipelines:
    | {
        id: string
        name: string
        owner: string
        enabled: boolean
        hosts: string[] | null
      }[]
    | null
}

const BASE = '/api/v1/tls/renewal-hooks'

export function renewHooksQueryOptions() {
  return queryOptions({
    queryKey: ['tls-renewal-hooks'] as const,
    queryFn: ({ signal }) =>
      getJSON<RenewHooks>(BASE, 'fetch renewal hooks', signal),
    retry,
    staleTime: 10_000,
  })
}

export function useTestRenewHook() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (host: string) => {
      await ensureOk(
        await sendJSON(`${BASE}/test`, 'POST', { host }),
        'send test event',
      )
    },
    invalidate: [],
  })
}

// ref: 62fd883681f5
