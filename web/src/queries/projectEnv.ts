// Query-key factory and fetchers for a project's shared env vars
// (internal/api/project_env.go): full-replace GET/PUT, the same wire
// shape queries/organizationEnv.ts and queries/environmentEnv.ts already
// establish one tier above and below.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { getPlainEnv, offerEnvReload, putPlainEnv } from './sharedEnvRevision'
import { projectKeys } from './projects'

export function projectEnvQueryKey(id: string) {
  return [...projectKeys.detail(id), 'env'] as const
}

export async function fetchProjectEnv(
  id: string,
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  return getPlainEnv(
    `/api/v1/projects/${encodeURIComponent(id)}/env`,
    'fetch project env failed',
    signal,
  )
}

export function projectEnvQueryOptions(id: string) {
  return queryOptions({
    queryKey: projectEnvQueryKey(id),
    queryFn: ({ signal }) => fetchProjectEnv(id, signal),
  })
}

export function useProjectEnv(id: string) {
  return useSuspenseQuery(projectEnvQueryOptions(id))
}

export async function setProjectEnv(
  id: string,
  vars: Record<string, string>,
): Promise<Record<string, string>> {
  return putPlainEnv(
    `/api/v1/projects/${encodeURIComponent(id)}/env`,
    vars,
    'set project env failed',
  )
}

export function useSetProjectEnv(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (vars: Record<string, string>) => setProjectEnv(id, vars),
    onSuccess: (updated) => {
      queryClient.setQueryData(projectEnvQueryKey(id), updated)
    },
    onError: (error) => {
      offerEnvReload(error, queryClient, projectEnvQueryKey(id))
    },
  })
}
