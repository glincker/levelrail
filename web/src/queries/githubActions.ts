// GET/PUT /api/v1/apps/{name}/github-actions (internal/api/app_github_actions.go):
// what the GitHub Actions deploy action reports back to the commit.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface GitHubActionsSetting {
  environment: string
  report_deployments: boolean
  report_checks: boolean
}

export const githubActionsKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'github-actions'] as const,
}

function url(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}/github-actions`
}

async function fetchSetting(
  appName: string,
  signal?: AbortSignal,
): Promise<GitHubActionsSetting> {
  return apiRequest<GitHubActionsSetting>(url(appName), {
    fallbackMessage: 'fetch github actions setting failed',
    signal,
  })
}

export function githubActionsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: githubActionsKeys.detail(appName),
    queryFn: ({ signal }) => fetchSetting(appName, signal),
  })
}

export function useGitHubActionsSetting(appName: string) {
  return useSuspenseQuery(githubActionsQueryOptions(appName))
}

async function putSetting(
  appName: string,
  input: GitHubActionsSetting,
): Promise<GitHubActionsSetting> {
  return apiRequest<GitHubActionsSetting>(url(appName), {
    method: 'PUT',
    body: input,
    fallbackMessage: 'save github actions setting failed',
  })
}

export function useSetGitHubActionsSetting(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<GitHubActionsSetting, ApiError, GitHubActionsSetting>({
    mutationFn: (input) => putSetting(appName, input),
    onSuccess: (data) => {
      queryClient.setQueryData(githubActionsKeys.detail(appName), data)
    },
  })
}
