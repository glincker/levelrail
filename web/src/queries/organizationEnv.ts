// Query-key factory and fetchers for an organization's shared env vars
// (internal/api/organization_env.go): full-replace GET/PUT, the same
// wire shape project_env_vars already establishes one tier down
// (internal/store/project_env.go), just with no CLI/UI counterpart yet
// to mirror there.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { organizationKeys } from './organizations'

export function organizationEnvQueryKey(id: string) {
  return [...organizationKeys.detail(id), 'env'] as const
}

export async function fetchOrganizationEnv(
  id: string,
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  return apiRequest<Record<string, string>>(
    `/api/v1/organizations/${encodeURIComponent(id)}/env`,
    { fallbackMessage: 'fetch organization env failed', signal },
  )
}

export function organizationEnvQueryOptions(id: string) {
  return queryOptions({
    queryKey: organizationEnvQueryKey(id),
    queryFn: ({ signal }) => fetchOrganizationEnv(id, signal),
  })
}

export function useOrganizationEnv(id: string) {
  return useSuspenseQuery(organizationEnvQueryOptions(id))
}

export async function setOrganizationEnv(
  id: string,
  vars: Record<string, string>,
): Promise<Record<string, string>> {
  return apiRequest<Record<string, string>>(
    `/api/v1/organizations/${encodeURIComponent(id)}/env`,
    {
      method: 'PUT',
      body: vars,
      fallbackMessage: 'set organization env failed',
    },
  )
}

export function useSetOrganizationEnv(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (vars: Record<string, string>) => setOrganizationEnv(id, vars),
    onSuccess: (updated) => {
      queryClient.setQueryData(organizationEnvQueryKey(id), updated)
    },
  })
}
