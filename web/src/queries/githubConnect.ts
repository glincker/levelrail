import {
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  GitHubConnectFlow,
  GitHubConnectPoll,
  GitHubConnectStatus,
} from '../types/githubConnect'
import { gitConnectionKeys } from './gitConnections'
import { gitProviderKeys } from './gitProviders'
import { gitRepoKeys } from './gitRepos'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export const githubConnectKeys = {
  status: ['github-connect', 'status'] as const,
  poll: (flowId: string) => ['github-connect', 'poll', flowId] as const,
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `github sign in failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useGitHubConnectStatus() {
  return useQuery({
    queryKey: githubConnectKeys.status,
    queryFn: ({ signal }) =>
      request<GitHubConnectStatus>('/api/v1/github-connect', {
        signal: readSignal(signal),
      }),
    // Non root users get a 403 here and simply do not see the option.
    retry: false,
  })
}

export function useStartGitHubConnect() {
  return useApiMutation<GitHubConnectFlow>({
    fn: () => request('/api/v1/github-connect/start', { method: 'POST' }),
    invalidate: [],
  })
}

export function refreshGitHubAccounts(queryClient: QueryClient) {
  for (const queryKey of [
    githubConnectKeys.status,
    gitConnectionKeys.all,
    gitProviderKeys.all,
    gitRepoKeys.all,
  ]) {
    void queryClient.invalidateQueries({ queryKey })
  }
}

export function useGitHubConnectPoll(flow: GitHubConnectFlow | undefined) {
  const queryClient = useQueryClient()
  return useQuery({
    queryKey: githubConnectKeys.poll(flow?.flow_id ?? ''),
    enabled: flow !== undefined,
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await request<GitHubConnectPoll>(
        '/api/v1/github-connect/poll',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ flow_id: flow?.flow_id }),
          signal,
        },
      )
      if (res.status === 'connected') refreshGitHubAccounts(queryClient)
      return res
    },
    refetchInterval: (query) => {
      const { data, error } = query.state
      if (error || (data && data.status !== 'pending')) return false
      return (data?.interval ?? flow?.interval ?? 0) * 1000 || false
    },
  })
}

// ref: c155257cffac
