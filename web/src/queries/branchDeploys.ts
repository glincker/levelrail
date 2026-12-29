import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type {
  BranchDeploys,
  BranchDeploySettingsUpdate,
} from '../types/branchDeploy'

export const branchDeployKeys = {
  all: ['branch-deploys'] as const,
  detail: (appName: string) => [...branchDeployKeys.all, appName] as const,
}

const DEPLOYING_POLL_INTERVAL_MS = 3_000

export function branchDeploysUrl(appName: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/branch-deploys`
}

export async function branchDeployFailure(
  res: Response,
  what: string,
): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export async function fetchBranchDeploys(
  appName: string,
  signal?: AbortSignal,
): Promise<BranchDeploys> {
  return apiRequest<BranchDeploys>(branchDeploysUrl(appName), {
    fallbackMessage: 'fetch branch deploys failed',
    signal,
  })
}

export function branchDeploysQueryOptions(appName: string) {
  return queryOptions({
    queryKey: branchDeployKeys.detail(appName),
    queryFn: ({ signal }) => fetchBranchDeploys(appName, signal),
    refetchInterval: (query) =>
      query.state.data?.deploys.some((d) => d.status === 'deploying')
        ? DEPLOYING_POLL_INTERVAL_MS
        : false,
  })
}

export function useBranchDeploys(appName: string) {
  return useQuery(branchDeploysQueryOptions(appName))
}

export function useSetBranchDeploySettings(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<BranchDeploys, ApiError, BranchDeploySettingsUpdate>({
    mutationFn: async (update) => {
      return apiRequest<BranchDeploys>(branchDeploysUrl(appName), {
        method: 'PUT',
        body: update,
        fallbackMessage: 'save branch deploy settings failed',
      })
    },
    onSuccess: (data) => {
      queryClient.setQueryData(branchDeployKeys.detail(appName), data)
    },
  })
}

export function useDeleteBranchDeploy(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: async (slug) => {
      const res = await fetch(
        `${branchDeploysUrl(appName)}/${encodeURIComponent(slug)}`,
        {
          method: 'DELETE',
        },
      )
      if (!res.ok && res.status !== 207) {
        throw await branchDeployFailure(res, 'delete branch deploy')
      }
    },
    onSettled: () =>
      queryClient.invalidateQueries({
        queryKey: branchDeployKeys.detail(appName),
      }),
  })
}
