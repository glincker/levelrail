// Query-key factory and fetchers for an environment's shared env vars
// (internal/api/environment_env.go): full-replace GET/PUT, the same wire
// shape queries/organizationEnv.ts already establishes one tier up.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { getPlainEnv, offerEnvReload, putPlainEnv } from './sharedEnvRevision'
import { environmentKeys } from './environments'

export function environmentEnvQueryKey(id: string) {
  return [...environmentKeys.detail(id), 'env'] as const
}

export async function fetchEnvironmentEnv(
  id: string,
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  return getPlainEnv(
    `/api/v1/environments/${encodeURIComponent(id)}/env`,
    'fetch environment env failed',
    signal,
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
  return putPlainEnv(
    `/api/v1/environments/${encodeURIComponent(id)}/env`,
    vars,
    'set environment env failed',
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
    onError: (error) => {
      offerEnvReload(error, queryClient, environmentEnvQueryKey(id))
    },
  })
}
