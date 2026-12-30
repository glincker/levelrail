import { useMemo } from 'react'
import { useGitSourceSummariesOptional } from './gitSources'
import { normalizeRepoUrl } from '../lib/gitRepoOptions'
import type { GitSourceSummaryResource } from '../types/gitSource'

// One repository has many spellings: ssh or https, a port, .git, a slash.
export function repoIdentity(url: string | undefined): string {
  return normalizeRepoUrl((url ?? '').trim().replace(/\/+$/, '')).replace(
    /^([^/]+?):\d+(?=\/)/,
    '$1',
  )
}

export function appsByRepo(
  rows: readonly GitSourceSummaryResource[],
): Map<string, string[]> {
  const out = new Map<string, string[]>()
  for (const row of rows) {
    const key = repoIdentity(row.repo_url)
    if (key === '') continue
    out.set(key, [...(out.get(key) ?? []), row.service_name])
  }
  return out
}

// Empty while loading or after a failed read, so the repo list is unchanged.
export function useDeployedRepos(): Map<string, string[]> {
  const { data } = useGitSourceSummariesOptional()
  return useMemo(() => appsByRepo(data ?? []), [data])
}

// ref: a7598c16e3dc
