import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  RepoFix,
  RepoFixPreview,
  RepoFixPullRequest,
} from '../types/repoFix'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const REPO_FIX_STALE_MS = 300_000

const repoFixKey = (appName: string, deployId: string) =>
  [...appKeys.detail(appName), 'repo-fix', deployId] as const

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `repository fix failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useRepoFix(appName: string, deployId: string) {
  return useQuery({
    queryKey: repoFixKey(appName, deployId),
    queryFn: ({ signal }) =>
      request<RepoFixPreview>(
        `/api/v1/apps/${encodeURIComponent(appName)}/repo-fix?deploy_id=${encodeURIComponent(deployId)}`,
        { signal: readSignal(signal) },
      ),
    staleTime: REPO_FIX_STALE_MS,
    retry: false,
  })
}

export function useOpenRepoFix(appName: string, deployId: string) {
  const queryClient = useQueryClient()
  return useApiMutation({
    fn: (fix: RepoFix) =>
      request<RepoFixPullRequest>(
        `/api/v1/apps/${encodeURIComponent(appName)}/repo-fix/pull-request`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            deploy_id: deployId,
            code: fix.code,
            digest: fix.digest,
          }),
        },
      ),
    // The opened pull request stays on screen, so nothing is refetched.
    invalidate: [],
    // A refusal usually means the file moved on, so show the change again.
    onError: () => {
      void queryClient.invalidateQueries({
        queryKey: repoFixKey(appName, deployId),
      })
    },
  })
}
