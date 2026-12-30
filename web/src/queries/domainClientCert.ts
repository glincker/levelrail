// GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/client-certificate
// (internal/api/domain_client_cert.go). Only public CA certificates travel.

import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface DomainClientCert {
  domain: string
  required: boolean
  ca_subjects?: string[]
  ca_not_after?: string
  refused?: boolean
  pending?: boolean
}

export const domainClientCertKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'client-certificate'] as const,
}

function clientCertPath(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/client-certificate`
}

export function domainClientCertQueryOptions(appName: string, domain: string) {
  return queryOptions({
    queryKey: domainClientCertKeys.detail(appName, domain),
    queryFn: ({ signal }) =>
      apiRequest<DomainClientCert>(clientCertPath(appName, domain), {
        fallbackMessage: 'fetch client certificate setting failed',
        signal,
      }),
    enabled: domain.length > 0,
    staleTime: 30_000,
  })
}

export function useDomainClientCert(appName: string, domain: string) {
  return useQuery(domainClientCertQueryOptions(appName, domain))
}

export function useSetDomainClientCert(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useApiMutation<DomainClientCert, string, ApiError>({
    fn: (caPem) =>
      apiRequest<DomainClientCert>(clientCertPath(appName, domain), {
        method: 'PUT',
        // Only called after the server-wide effect was confirmed in a dialog.
        body: { ca_pem: caPem, confirm: true },
        fallbackMessage: 'save client certificate setting failed',
      }),
    invalidate: [],
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainClientCertKeys.detail(appName, domain),
        updated,
      )
    },
  })
}

export function useClearDomainClientCert(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useApiMutation<DomainClientCert, void, ApiError>({
    fn: () =>
      apiRequest<DomainClientCert>(clientCertPath(appName, domain), {
        method: 'DELETE',
        fallbackMessage: 'remove client certificate setting failed',
      }),
    invalidate: [],
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainClientCertKeys.detail(appName, domain),
        updated,
      )
    },
  })
}

// ref: 30288c09e421
