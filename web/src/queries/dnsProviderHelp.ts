// GET /api/v1/field-descriptors/dns-providers (providers[]) and the validation
// object returned by the DNS provider test and save routes.

import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface DnsProviderHelp {
  id: string
  name: string
  status: 'stable' | 'beta'
  status_note: string
  steps: string[]
  scopes: string[]
  ip_allowlist: boolean
  eligibility: string
  doc_url: string
  key_page_url: string
  cred_fields: string[]
}

export type DnsValidationOutcome =
  | 'ok'
  | 'invalid'
  | 'denied'
  | 'unreachable'
  | 'ip_blocked'
  | 'not_eligible'
  | 'rate_limited'
  | 'error'

export interface DnsValidation {
  provider: string
  outcome: DnsValidationOutcome
  ok: boolean
  scopes_found: string[] | null
  missing_scopes: string[] | null
  zones_visible: number
  zone_names: string[] | null
  write_proven: boolean
  expires_at?: string
  fix_hint: string
  help_key: string
  retryable: boolean
}

export function dnsProviderHelpQueryOptions() {
  return queryOptions({
    queryKey: ['field-descriptors', 'dns-providers', 'help'] as const,
    staleTime: Infinity,
    retry: false,
    queryFn: async ({ signal }): Promise<DnsProviderHelp[]> => {
      const body = await apiRequest<{ providers?: DnsProviderHelp[] }>(
        '/api/v1/field-descriptors/dns-providers',
        { fallbackMessage: 'load provider help failed', signal },
      )
      return body.providers ?? []
    },
  })
}

// ref: e7367225a74e
