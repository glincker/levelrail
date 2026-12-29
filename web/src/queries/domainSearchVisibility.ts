// GET/PUT /api/v1/apps/{name}/domains/{domain}/search-visibility
// (internal/api/domain_search_visibility.go): whether a domain asks
// search engines to stay away.
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface DomainSearchVisibility {
  domain: string
  hidden: boolean
}

export const domainSearchVisibilityKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'search-visibility'] as const,
}

function path(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/search-visibility`
}

async function fetchDomainSearchVisibility(
  appName: string,
  domain: string,
  signal?: AbortSignal,
): Promise<DomainSearchVisibility> {
  return apiRequest<DomainSearchVisibility>(path(appName, domain), {
    fallbackMessage: 'fetch search visibility failed',
    signal,
  })
}

export function domainSearchVisibilityQueryOptions(
  appName: string,
  domain: string,
) {
  return queryOptions({
    queryKey: domainSearchVisibilityKeys.detail(appName, domain),
    queryFn: ({ signal }) =>
      fetchDomainSearchVisibility(appName, domain, signal),
    enabled: appName.length > 0 && domain.length > 0,
    staleTime: 30_000,
  })
}

export function useDomainSearchVisibility(appName: string, domain: string) {
  return useQuery(domainSearchVisibilityQueryOptions(appName, domain))
}

export function useSetDomainSearchVisibility(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<DomainSearchVisibility, ApiError, boolean>({
    mutationFn: async (hidden) => {
      return apiRequest<DomainSearchVisibility>(path(appName, domain), {
        method: 'PUT',
        body: { hidden },
        fallbackMessage: 'update search visibility failed',
      })
    },
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainSearchVisibilityKeys.detail(appName, domain),
        updated,
      )
    },
  })
}
