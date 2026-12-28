// Query-key factory and fetcher for GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/redirect
// (internal/api/domain_redirect.go's domainRedirectResource): an opt-in
// redirect to a target URL for one of an app's domains, enforced by the
// embedded Caddy ingress on the next reconcile pass. Mirrors
// queries/domainWaf.ts's shape: this resource carries real fields
// (target URL, status code), so set takes a full request body.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

// Mirrors internal/api's domainRedirectResource wire shape exactly.
export interface DomainRedirect {
  domain: string
  enabled: boolean
  target_url?: string
  status_code: number
}

// Mirrors internal/api's setDomainRedirectRequest wire shape exactly.
export interface SetDomainRedirectRequest {
  target_url: string
  status_code?: number
}

export const domainRedirectKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'redirect'] as const,
}

function redirectPath(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/redirect`
}

export async function fetchDomainRedirect(
  appName: string,
  domain: string,
  signal?: AbortSignal,
): Promise<DomainRedirect> {
  return apiRequest<DomainRedirect>(redirectPath(appName, domain), {
    fallbackMessage: 'fetch domain redirect failed',
    signal,
  })
}

export function domainRedirectQueryOptions(appName: string, domain: string) {
  return queryOptions({
    queryKey: domainRedirectKeys.detail(appName, domain),
    queryFn: ({ signal }) => fetchDomainRedirect(appName, domain, signal),
    enabled: domain.length > 0,
    staleTime: 30_000,
  })
}

export function useDomainRedirect(appName: string, domain: string) {
  return useQuery(domainRedirectQueryOptions(appName, domain))
}

export async function setDomainRedirect(
  appName: string,
  domain: string,
  req: SetDomainRedirectRequest,
): Promise<DomainRedirect> {
  return apiRequest<DomainRedirect>(redirectPath(appName, domain), {
    method: 'PUT',
    body: req,
    fallbackMessage: 'set domain redirect failed',
  })
}

export function useSetDomainRedirect(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<DomainRedirect, ApiError, SetDomainRedirectRequest>({
    mutationFn: (req) => setDomainRedirect(appName, domain, req),
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainRedirectKeys.detail(appName, domain),
        updated,
      )
    },
  })
}

async function clearDomainRedirect(
  appName: string,
  domain: string,
): Promise<DomainRedirect> {
  return apiRequest<DomainRedirect>(redirectPath(appName, domain), {
    method: 'DELETE',
    fallbackMessage: 'clear domain redirect failed',
  })
}

export function useClearDomainRedirect(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<DomainRedirect, ApiError, void>({
    mutationFn: () => clearDomainRedirect(appName, domain),
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainRedirectKeys.detail(appName, domain),
        updated,
      )
    },
  })
}
