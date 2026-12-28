// Query-key factory and fetchers for an environment's shared env vars
// (internal/api/environment_env.go): full-replace GET/PUT, the same wire
// shape queries/organizationEnv.ts already establishes one tier up.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { environmentKeys } from './environments'

export function environmentEnvQueryKey(id: string) {
  return [...environmentKeys.detail(id), 'env'] as const
}

export async function fetchEnvironmentEnv(
  id: string,
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  return apiRequest<Record<string, string>>(
    `/api/v1/environments/${encodeURIComponent(id)}/env`,
    { fallbackMessage: 'fetch environment env failed', signal },
  )
}

export function environmentEnvQueryOptions(id: string) {
  return queryOptions({
    queryKey: environmentEnvQueryKey(id),
    queryFn: ({ signal }) => fetchEnvironmentEnv(id, signal),
  })
}

export function useEnvironmentEnv(id: string) {
  return useSuspenseQuery(environmentEnvQueryOptions(id))
}

export async function setEnvironmentEnv(
  id: string,
  vars: Record<string, string>,
): Promise<Record<string, string>> {
  return apiRequest<Record<string, string>>(
    `/api/v1/environments/${encodeURIComponent(id)}/env`,
    {
      method: 'PUT',
      body: vars,
      fallbackMessage: 'set environment env failed',
    },
  )
}

export function useSetEnvironmentEnv(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (vars: Record<string, string>) => setEnvironmentEnv(id, vars),
    onSuccess: (updated) => {
      queryClient.setQueryData(environmentEnvQueryKey(id), updated)
    },
  })
}
