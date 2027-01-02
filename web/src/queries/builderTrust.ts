// Builder trust: PUT /api/v1/nodes/{id}/build-trust and GET/PUT
// /api/v1/environments/{id}/builders (internal/api/builder_trust.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { buildRunnerKeys } from './buildRunners'
import { apiRequest } from '@/lib/apiRequest'

export const BUILD_TRUST_TIERS = ['server', 'managed', 'personal'] as const
export type BuildTrustTier = (typeof BUILD_TRUST_TIERS)[number]

export function isBuildTrustTier(value: string): value is BuildTrustTier {
  return (BUILD_TRUST_TIERS as readonly string[]).includes(value)
}

export interface EnvironmentBuilders {
  environment_id: string
  kind: string
  // Tier names and node ids, as stored.
  allowed_builders: string[]
  personal_allowed: boolean
}

export const environmentBuildersKeys = {
  one: (envId: string) => ['environment-builders', envId] as const,
}

function buildersUrl(envId: string): string {
  return `/api/v1/environments/${encodeURIComponent(envId)}/builders`
}

export function environmentBuildersOptions(envId: string) {
  return queryOptions({
    queryKey: environmentBuildersKeys.one(envId),
    queryFn: async ({ signal }) =>
      apiRequest<EnvironmentBuilders>(buildersUrl(envId), {
        signal,
        fallbackMessage: 'fetch environment builders failed',
      }),
    retry: false,
  })
}

export function useEnvironmentBuilders(envId: string) {
  return useQuery(environmentBuildersOptions(envId))
}

export function useSaveEnvironmentBuilders(envId: string) {
  const queryClient = useQueryClient()
  return useMutation<EnvironmentBuilders, ApiError, string[]>({
    mutationFn: async (allowed) =>
      apiRequest<EnvironmentBuilders>(buildersUrl(envId), {
        method: 'PUT',
        body: { allowed_builders: allowed },
        fallbackMessage: 'save environment builders failed',
      }),
    onSuccess: (view) => {
      queryClient.setQueryData(environmentBuildersKeys.one(envId), view)
    },
  })
}

export function useSetNodeBuildTrust() {
  const queryClient = useQueryClient()
  return useMutation<
    { id: string; build_trust: string },
    ApiError,
    { id: string; tier: BuildTrustTier }
  >({
    mutationFn: async ({ id, tier }) =>
      apiRequest(`/api/v1/nodes/${encodeURIComponent(id)}/build-trust`, {
        method: 'PUT',
        body: { build_trust: tier },
        fallbackMessage: 'set build trust failed',
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: buildRunnerKeys.all })
    },
  })
}
