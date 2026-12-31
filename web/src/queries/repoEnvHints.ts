import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// One env var name a repository documents (POST /api/v1/apps/repo-plan).
// The server never returns values, only names and hints.
export interface RepoEnvHint {
  name: string
  source: string
  required: boolean
  looks_secret: boolean
  has_default_hint: boolean
}

export interface RepoEnvHintRequest {
  repo_url: string
  ref?: string
  base_directory?: string
  /** One-shot token for a private repo; never part of the cache key. */
  token?: string
}

export const repoEnvHintKeys = {
  hints: (repoUrl: string, ref: string, dir: string, authed: boolean) =>
    ['repo-env-hints', repoUrl, ref, dir, authed] as const,
}

export async function fetchRepoEnvHints(
  req: RepoEnvHintRequest,
  signal?: AbortSignal,
): Promise<RepoEnvHint[]> {
  const body = await apiRequest<{ env?: RepoEnvHint[] | null }>(
    '/api/v1/apps/repo-plan',
    {
      method: 'POST',
      body: req,
      fallbackMessage: 'repo env scan failed',
      signal,
    },
  )
  return body.env ?? []
}

export function repoEnvHintOptions(req: RepoEnvHintRequest, enabled: boolean) {
  return queryOptions({
    queryKey: repoEnvHintKeys.hints(
      req.repo_url,
      req.ref ?? '',
      req.base_directory ?? '',
      Boolean(req.token),
    ),
    queryFn: ({ signal }) => fetchRepoEnvHints(req, signal),
    enabled,
    staleTime: 60_000,
    retry: false,
    meta: { errorToast: false },
  })
}
