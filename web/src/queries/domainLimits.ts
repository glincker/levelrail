// GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/limits
// (internal/api/domain_limits.go): per-domain body cap and timeouts.
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface DomainLimits {
  domain: string
  configured: boolean
  max_body_bytes: number
  read_timeout_seconds: number
  write_timeout_seconds: number
  min_body_bytes: number
  ceiling_body_bytes: number
  ceiling_timeout_seconds: number
  updated_at?: string
}

export interface DomainLimitsInput {
  max_body_bytes: number
  read_timeout_seconds: number
  write_timeout_seconds: number
}

export const domainLimitsKeys = {
  detail: (appName: string, domain: string) =>
    ['apps', appName, 'domains', domain, 'limits'] as const,
  uploadHint: (appName: string, cap: number | null) =>
    ['apps', appName, 'upload-limit-hint', cap] as const,
}

export interface UploadLimitHint {
  count: number
  truncated: boolean
  window_seconds: number
  limit_bytes: number
  suggested_bytes: number
  domain?: string
}

// The cap is part of the key so a saved change refetches the count.
export function uploadLimitHintQueryOptions(
  appName: string,
  cap: number | null,
) {
  return queryOptions({
    queryKey: domainLimitsKeys.uploadHint(appName, cap),
    queryFn: async ({ signal }) => {
      return apiRequest<UploadLimitHint>(
        `/api/v1/apps/${encodeURIComponent(appName)}/ingress-limits/upload-hint`,
        { fallbackMessage: 'upload hint failed', signal },
      )
    },
    retry: false,
    staleTime: 30_000,
  })
}

function path(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}/limits`
}

export function domainLimitsQueryOptions(appName: string, domain: string) {
  return queryOptions({
    queryKey: domainLimitsKeys.detail(appName, domain),
    queryFn: ({ signal }) =>
      apiRequest<DomainLimits>(path(appName, domain), {
        signal,
        fallbackMessage: 'fetch limits failed',
      }),
    enabled: domain.length > 0,
    staleTime: 30_000,
  })
}

export function useDomainLimits(appName: string, domain: string) {
  return useQuery(domainLimitsQueryOptions(appName, domain))
}

export function useSetDomainLimits(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<DomainLimits, ApiError, DomainLimitsInput>({
    mutationFn: (input) =>
      apiRequest<DomainLimits>(path(appName, domain), {
        method: 'PUT',
        body: input,
        fallbackMessage: 'update limits failed',
      }),
    onSuccess: (updated) => {
      queryClient.setQueryData(
        domainLimitsKeys.detail(appName, domain),
        updated,
      )
    },
  })
}

export function useResetDomainLimits(appName: string, domain: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, void>({
    mutationFn: async () => {
      await apiRequest(path(appName, domain), {
        method: 'DELETE',
        fallbackMessage: 'reset limits failed',
      })
    },
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: domainLimitsKeys.detail(appName, domain),
      }),
  })
}
