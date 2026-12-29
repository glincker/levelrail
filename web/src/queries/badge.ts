// GET/PUT /api/v1/apps/{name}/badge (internal/api/app_badge.go): the
// opt-in flag gating the public GET .../badge.svg route. Off by default,
// the opposite shape execAccess.ts's own opt-out toggle establishes:
// a badge exposes deploy status to anyone with the URL, so it must be
// an explicit per-app choice.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface BadgeSetting {
  enabled: boolean
}

export const badgeKeys = {
  detail: (appName: string) => [...appKeys.detail(appName), 'badge'] as const,
}

async function fetchBadgeSetting(
  appName: string,
  signal?: AbortSignal,
): Promise<BadgeSetting> {
  return apiRequest<BadgeSetting>(
    `/api/v1/apps/${encodeURIComponent(appName)}/badge`,
    { fallbackMessage: 'fetch badge setting failed', signal },
  )
}

export function badgeQueryOptions(appName: string) {
  return queryOptions({
    queryKey: badgeKeys.detail(appName),
    queryFn: ({ signal }) => fetchBadgeSetting(appName, signal),
  })
}

export function useBadgeSetting(appName: string) {
  return useSuspenseQuery(badgeQueryOptions(appName))
}

async function putBadgeSetting(
  appName: string,
  enabled: boolean,
): Promise<BadgeSetting> {
  return apiRequest<BadgeSetting>(
    `/api/v1/apps/${encodeURIComponent(appName)}/badge`,
    {
      method: 'PUT',
      body: { enabled },
      fallbackMessage: 'set badge setting failed',
    },
  )
}

export function useSetBadgeSetting(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<BadgeSetting, ApiError, boolean>({
    mutationFn: (enabled) => putBadgeSetting(appName, enabled),
    onSuccess: (result) => {
      queryClient.setQueryData(badgeKeys.detail(appName), result)
    },
  })
}
