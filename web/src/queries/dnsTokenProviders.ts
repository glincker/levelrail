// GET/PUT/DELETE and POST .../test on /api/v1/settings/dns-providers/{provider}
// (internal/api/dns_token_providers.go). The credential is write-only.

import { queryOptions } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import type { DnsValidation } from './dnsProviderHelp'
import type { DnsTokenVerification } from './dnsVerification'
import { methodRequest } from '@/lib/apiRequest'

export type DnsTokenProviderName =
  'godaddy' | 'namecheap' | 'ovh' | 'infomaniak'

export interface DnsTokenProviderSettings {
  provider: string
  enabled: boolean
  has_key: boolean
  verification?: DnsTokenVerification
}

export interface DnsTokenTestResult {
  ok: boolean
  zones?: string[]
  error?: string
  validation?: DnsValidation
}

export const dnsTokenProviderKeys = {
  one: (name: DnsTokenProviderName) => ['dns-token-provider', name] as const,
}

const path = (name: DnsTokenProviderName) =>
  `/api/v1/settings/dns-providers/${name}`

export function dnsTokenProviderQueryOptions(name: DnsTokenProviderName) {
  return queryOptions({
    queryKey: dnsTokenProviderKeys.one(name),
    queryFn: ({ signal }) =>
      methodRequest<DnsTokenProviderSettings>(
        'GET',
        path(name),
        undefined,
        signal,
      ),
    staleTime: 60_000,
  })
}

export function useUpdateDnsTokenProvider(name: DnsTokenProviderName) {
  return useApiMutation<
    DnsTokenProviderSettings,
    { enabled: boolean; credential?: string }
  >({
    fn: (req) =>
      methodRequest<DnsTokenProviderSettings>('PUT', path(name), req),
    invalidate: [dnsTokenProviderKeys.one(name), ['dns', 'zones']],
  })
}

export function useDisconnectDnsTokenProvider(name: DnsTokenProviderName) {
  return useApiMutation<DnsTokenProviderSettings>({
    fn: () => methodRequest<DnsTokenProviderSettings>('DELETE', path(name)),
    invalidate: [dnsTokenProviderKeys.one(name), ['dns', 'zones']],
  })
}

export function useTestDnsTokenProvider(name: DnsTokenProviderName) {
  return useApiMutation<
    DnsTokenTestResult,
    { zone?: string; credential?: string } | undefined
  >({
    // A credential here is checked without being saved.
    fn: (req) =>
      methodRequest<DnsTokenTestResult>(
        'POST',
        `${path(name)}/test`,
        req ?? {},
      ),
    invalidate: [],
  })
}
