import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export type DeployUrlCopiesMode = 'off' | 'private' | 'public'

// Matches internal/api's deployURLCopiesResource.
export interface DeployUrlCopies {
  mode: DeployUrlCopiesMode
  source: 'stored' | 'env' | 'default'
  default: DeployUrlCopiesMode
  modes: DeployUrlCopiesMode[]
}

export const deployUrlCopiesKeys = {
  all: ['deploy-url-copies'] as const,
}

const ENDPOINT = '/api/v1/settings/deploy-url-copies'

async function fetchDeployUrlCopies(
  signal?: AbortSignal,
): Promise<DeployUrlCopies> {
  return apiRequest<DeployUrlCopies>(ENDPOINT, {
    fallbackMessage: 'fetch deploy url copies failed',
    signal,
  })
}

export function deployUrlCopiesQueryOptions() {
  return queryOptions({
    queryKey: deployUrlCopiesKeys.all,
    queryFn: ({ signal }) => fetchDeployUrlCopies(signal),
    staleTime: 10_000,
  })
}

export function useDeployUrlCopies() {
  return useQuery(deployUrlCopiesQueryOptions())
}

// An empty mode clears the stored value so the env seed or default applies.
async function putDeployUrlCopies(
  mode: DeployUrlCopiesMode | '',
): Promise<DeployUrlCopies> {
  return apiRequest<DeployUrlCopies>(ENDPOINT, {
    method: 'PUT',
    body: { mode },
    fallbackMessage: 'update deploy url copies failed',
  })
}

export function useUpdateDeployUrlCopies() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: putDeployUrlCopies,
    onSuccess: (data) => {
      queryClient.setQueryData(deployUrlCopiesKeys.all, data)
    },
  })
}
