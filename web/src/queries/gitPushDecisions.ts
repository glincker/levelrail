// GET /api/v1/apps/{name}/git-source/decisions (internal/api/git_dep_filter.go):
// the recorded rebuild or skip verdict of recent pushes, newest first.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface GitPushDecision {
  commit_sha: string
  ref: string
  rebuild: boolean
  code: string
  reason: string
  created_at: string
}

export const gitPushDecisionKeys = {
  list: (name: string) => ['git-sources', 'decisions', name] as const,
}

export async function fetchGitPushDecisions(
  name: string,
): Promise<GitPushDecision[]> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/decisions`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `load push decisions failed: ${res.status}`),
    )
  }
  return (await res.json()) as GitPushDecision[]
}

export function useGitPushDecisions(name: string) {
  return useQuery<GitPushDecision[], ApiError>({
    queryKey: gitPushDecisionKeys.list(name),
    queryFn: () => fetchGitPushDecisions(name),
    retry: false,
  })
}

// ref: 7c04eb1d4454
