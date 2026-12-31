// GET /api/v1/apps/{name}/networks: declared compose networks and their state.
import { queryOptions, useQuery } from '@tanstack/react-query'
import type { DeclaredNetworks } from '../types/appNetworks'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'

const POLL_MS = Number(import.meta.env.VITE_APP_CONTAINERS_POLL_MS) || 15_000

export function appDeclaredNetworksQueryOptions(name: string) {
  return queryOptions({
    queryKey: [...appKeys.detail(name), 'declared-networks'] as const,
    queryFn: ({ signal }) =>
      apiRequest<DeclaredNetworks>(
        `/api/v1/apps/${encodeURIComponent(name)}/networks`,
        { fallbackMessage: 'fetch app networks failed', signal },
      ),
    refetchInterval: POLL_MS,
    refetchIntervalInBackground: false,
    retry: false,
  })
}

export function useAppDeclaredNetworks(name: string) {
  return useQuery(appDeclaredNetworksQueryOptions(name))
}

// ref: d6734d7250f9
