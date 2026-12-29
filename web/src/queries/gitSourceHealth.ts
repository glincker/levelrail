import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { gitSourceKeys } from './gitSources'
import { useApiMutation } from './useApiMutation'

// Broken git sources and the bulk repoint (internal/api/git_source_health.go, git_source_repoint.go).

export interface GitHealthGroup {
  repo: string
  repo_url: string
  cause:
    | 'repo_not_found'
    | 'branch_missing'
    | 'login_refused'
    | 'unreachable'
    | 'webhook_missing'
    | 'repo_moved'
  branch?: string
  apps: { name: string; branch: string }[]
  hidden_apps: number
  suggested_url?: string
  suggested_branch?: string
  suggestion_source?: 'redirect' | 'default_branch' | 'same_name'
}

export interface GitHealth {
  groups: GitHealthGroup[] | null
  stacks:
    { name: string; repo_url: string; branch: string; code: string }[] | null
}

export interface RepointRequest {
  from: string
  to: string
  branch_map?: Record<string, string>
  dry_run?: boolean
  plan_hash?: string
  confirm_unproven?: string[]
}

export interface RepointRow {
  app: string
  old_repo_url: string
  new_repo_url: string
  old_branch: string
  new_branch: string
  credential?:
    'deploy_token' | 'git_connection' | 'github_app' | 'ssh_key' | 'none' | ''
  commit_state: 'found' | 'missing' | 'unknown' | 'never_deployed'
  needs_confirm: boolean
  blocked?: string
  default_branch?: string
  status?: 'repointed' | 'skipped' | 'failed'
  detail?: string
  webhook?: string
}

export interface RepointResult {
  dry_run: boolean
  plan_hash: string
  rows: RepointRow[] | null
  hidden_apps: number
}

export const gitHealthKeys = {
  all: ['git-source-health'] as const,
  forApp: (app: string) => [...gitHealthKeys.all, app] as const,
}

export function useGitSourceHealth(app = '') {
  return useQuery({
    queryKey: gitHealthKeys.forApp(app),
    staleTime: 60_000,
    retry: false,
    meta: { errorToast: false },
    queryFn: async ({ signal }): Promise<GitHealth> => {
      const query = app ? `?app=${encodeURIComponent(app)}` : ''
      return apiRequest<GitHealth>(`/api/v1/git-sources/health${query}`, {
        fallbackMessage: 'git source health',
        signal,
      })
    },
  })
}

export function useRepointGitSources() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (req: RepointRequest): Promise<RepointResult> => {
      return apiRequest<RepointResult>('/api/v1/git-sources/repoint', {
        method: 'POST',
        body: req,
        fallbackMessage: 'repoint git sources',
      })
    },
    invalidate: (_req, result) =>
      result.dry_run ? [] : [gitHealthKeys.all, gitSourceKeys.all],
  })
}

// ref: 0da9cb8c72d4
