// GET /api/v1/apps/{name}/git-source/decisions (internal/api/git_dep_filter.go):
// the recorded rebuild or skip verdict of recent pushes, newest first.

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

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
  signal?: AbortSignal,
): Promise<GitPushDecision[]> {
  return apiRequest<GitPushDecision[]>(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/decisions`,
    { fallbackMessage: 'load push decisions failed', signal },
  )
}

export function useGitPushDecisions(name: string) {
  return useQuery<GitPushDecision[], ApiError>({
    queryKey: gitPushDecisionKeys.list(name),
    queryFn: ({ signal }) => fetchGitPushDecisions(name, signal),
    retry: false,
  })
}

// ref: 7c04eb1d4454
