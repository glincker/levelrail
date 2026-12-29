// Query-key factory and fetcher for the aggregated git provider
// capability summary (internal/api/git_providers.go).
//
// This replaces three separate useGitHubAppStatus/useGitLabAppStatus/
// useBitbucketAppStatus suspense queries in GitRepoSourcePicker.tsx: all
// three of those hit AbilityRoot endpoints, so a non-root deploy-scoped
// user opening the app creation wizard used to throw into an error
// boundary before this endpoint existed. This one call sits at
// AbilityReadSensitive instead, matching what GET .../repos already
// discloses at that same tier for each provider individually.

import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import type { GitProviderStatus } from '../types/gitProviders'
import { apiRequest } from '../lib/apiRequest'

export const gitProviderKeys = {
  all: ['git-providers'] as const,
}

export async function fetchGitProviders(
  signal?: AbortSignal,
): Promise<GitProviderStatus[]> {
  return (
    (await apiRequest<GitProviderStatus[] | null>('/api/v1/git-providers', {
      fallbackMessage: 'fetch git providers failed',
      signal,
    })) ?? []
  )
}

/** connectionCount is how many provider connections exist, so a caller can tell when one was added. */
export function connectionCount(
  providers: readonly GitProviderStatus[] | undefined,
): number {
  return (providers ?? []).reduce(
    (n, p) => n + (p.connected ? (p.connections ?? 1) : 0),
    0,
  )
}

export function gitProvidersQueryOptions() {
  return queryOptions({
    queryKey: gitProviderKeys.all,
    queryFn: ({ signal }) => fetchGitProviders(signal),
  })
}

export function useGitProviders() {
  return useSuspenseQuery(gitProvidersQueryOptions())
}
