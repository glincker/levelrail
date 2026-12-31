import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface RepoPlanWarning {
  code: string
  message: string
}

export interface RepoPlanRow {
  name: string
  package_name: string
  directory: string
  port: number | null
  port_source?: string
  build_kind: 'dockerfile' | 'buildpack' | 'static'
  dockerfile?: string
  watch_paths: string[]
  depends_on: string[]
  warnings: RepoPlanWarning[]
}

export interface RepoPlan {
  repo_url: string
  branch: string
  base_directory?: string
  tool?: string
  package_cap: number
  packages_found: number
  packages: RepoPlanRow[] | null
  warnings: RepoPlanWarning[] | null
  totals: { packages: number; warnings: number; flagged: number }
}

export interface RepoPlanRequest {
  repo_url: string
  branch?: string
  base_directory?: string
  /** One-shot token for a private pasted repo; never part of the cache key. */
  token?: string
}

export const repoPlanKeys = {
  plan: (repoUrl: string, branch: string, dir: string, authed: boolean) =>
    ['import-repo-plan', repoUrl, branch, dir, authed] as const,
}

export async function fetchRepoPlan(
  req: RepoPlanRequest,
  signal?: AbortSignal,
): Promise<RepoPlan> {
  return apiRequest<RepoPlan>('/api/v1/imports/repo/plan', {
    method: 'POST',
    body: req,
    fallbackMessage: 'plan import failed',
    signal,
  })
}

export function repoPlanOptions(req: RepoPlanRequest, enabled: boolean) {
  return queryOptions({
    queryKey: repoPlanKeys.plan(
      req.repo_url,
      req.branch ?? '',
      req.base_directory ?? '',
      Boolean(req.token),
    ),
    queryFn: ({ signal }) => fetchRepoPlan(req, signal),
    enabled,
    staleTime: 60_000,
    retry: false,
  })
}
