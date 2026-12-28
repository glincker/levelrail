// /api/v1/settings/ingress/lan (internal/api/lan_https.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { PreviewDnsResult } from './previewDomain'

export interface LanDomainStatus {
  domain: string
  enabled: boolean
  address?: string
  address_auto: boolean
  provider?: string
  zone?: string
  wildcard_record: boolean
  record_value?: string
  certificate: 'ok' | 'failing' | 'unknown' | 'not_applicable'
  next_actions: string[]
}

export interface LanDomainSetup {
  dry_run: boolean
  enabled: boolean
  domain: string
  address: string
  dns: PreviewDnsResult
}

export interface LanDomainSetupInput {
  domain: string
  address: string
  confirm: boolean
  replace: boolean
}

const BASE = '/api/v1/settings/ingress/lan'

export const lanDomainKeys = {
  all: ['lan-domain'] as const,
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export const lanDomainStatusQueryOptions = () =>
  queryOptions({
    queryKey: lanDomainKeys.all,
    queryFn: async ({ signal }) => {
      return apiRequest<LanDomainStatus>(BASE, {
        fallbackMessage: 'fetch LAN domain status failed',
        signal,
      })
    },
    staleTime: 10_000,
    retry: false,
  })

// Polls while a domain is on and its certificate is not yet ok.
export function useLanDomainStatus(refetchMs: number) {
  return useQuery({
    ...lanDomainStatusQueryOptions(),
    refetchInterval: (q) => {
      const d = q.state.data
      return d?.enabled && d.certificate !== 'ok' ? refetchMs : false
    },
  })
}

export function useLanDomainSetup() {
  return useApiMutation<LanDomainSetup, LanDomainSetupInput>({
    meta: { errorToast: false },
    invalidate: (input) => (input.confirm ? [lanDomainKeys.all] : []),
    fn: async (input) => {
      const res = await fetch(`${BASE}/setup`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(input),
      })
      // A refused record still carries the plan, which says why.
      const body = (await res
        .clone()
        .json()
        .catch(() => null)) as LanDomainSetup | null
      if (body && typeof body === 'object' && 'dns' in body) return body
      return fail(res, 'LAN domain setup')
    },
  })
}

export function useDisableLanDomain() {
  return useApiMutation<{ disabled: boolean; domain?: string }>({
    meta: { errorToast: false },
    invalidate: [lanDomainKeys.all],
    fn: async () => {
      return apiRequest<{ disabled: boolean; domain?: string }>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'turn off LAN domain failed',
      })
    },
  })
}

// ref: eacb28c8a48a
