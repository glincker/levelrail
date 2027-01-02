import { queryOptions } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { methodRequest } from '@/lib/apiRequest'

export type QuotaScope = 'team' | 'project' | 'environment'

export type QuotaResourceKey =
  'apps' | 'databases' | 'memory' | 'cpu' | 'previews'

export interface QuotaLimits {
  max_apps: number
  max_databases: number
  max_memory_mb: number
  max_cpu: number
  max_previews: number
}

export interface QuotaUsage {
  apps: number
  databases: number
  memory_mb: number
  cpu: number
  previews: number
}

export interface QuotaLiveUsage {
  memory_mb: number
  cpu: number
  sampled_apps: number
  total_apps: number
}

export interface QuotaHeadroom {
  resource: QuotaResourceKey
  // Memory is bytes and cpu is nano-CPUs, as the API stores them.
  left: number
  unlimited: boolean
}

export interface QuotaResource {
  scope: QuotaScope
  scope_id: string
  name: string
  limits: QuotaLimits
  effective_limits: QuotaLimits
  usage: QuotaUsage
  live_usage?: QuotaLiveUsage
  warn_percent: number
  can_manage: boolean
  headroom?: QuotaHeadroom[]
}

export const quotaKeys = {
  all: ['quotas'] as const,
  one: (scope: QuotaScope, id: string) =>
    [...quotaKeys.all, scope, id] as const,
}

const quotaPath = (scope: QuotaScope, id: string) =>
  `/api/v1/${scope}s/${encodeURIComponent(id)}/quota`

export function quotaQueryOptions(scope: QuotaScope, id: string) {
  return queryOptions({
    queryKey: quotaKeys.one(scope, id),
    queryFn: ({ signal }) =>
      methodRequest<QuotaResource>(
        'GET',
        quotaPath(scope, id),
        undefined,
        signal,
      ),
    enabled: id !== '',
  })
}

export function useSetQuota(scope: QuotaScope, id: string) {
  return useApiMutation({
    fn: (limits: QuotaLimits) =>
      methodRequest<QuotaResource>('PUT', quotaPath(scope, id), limits),
    invalidate: [quotaKeys.all],
  })
}

export function useClearQuota(scope: QuotaScope, id: string) {
  return useApiMutation({
    fn: () => methodRequest<QuotaResource>('DELETE', quotaPath(scope, id)),
    invalidate: [quotaKeys.all],
  })
}
