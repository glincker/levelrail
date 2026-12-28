// GET/PUT /api/v1/apps/{name}/auto-rollback (internal/api/deploys.go):
// whether internal/alerting.MaybeAutoRollback rolls this app back
// automatically the next time a kind=crashloop alert rule fires for it.
// Off by default, the same opt-in shape queries/previewEnvironments.ts's
// preview-settings toggle already establishes.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface AutoRollbackSetting {
  enabled: boolean
}

export const autoRollbackKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'auto-rollback'] as const,
}

async function fetchAutoRollback(
  appName: string,
  signal?: AbortSignal,
): Promise<AutoRollbackSetting> {
  return apiRequest<AutoRollbackSetting>(
    `/api/v1/apps/${encodeURIComponent(appName)}/auto-rollback`,
    { fallbackMessage: 'fetch auto-rollback setting failed', signal },
  )
}

export function autoRollbackQueryOptions(appName: string) {
  return queryOptions({
    queryKey: autoRollbackKeys.detail(appName),
    queryFn: ({ signal }) => fetchAutoRollback(appName, signal),
  })
}

export function useAutoRollback(appName: string) {
  return useSuspenseQuery(autoRollbackQueryOptions(appName))
}

async function putAutoRollback(
  appName: string,
  enabled: boolean,
): Promise<AutoRollbackSetting> {
  return apiRequest<AutoRollbackSetting>(
    `/api/v1/apps/${encodeURIComponent(appName)}/auto-rollback`,
    {
      method: 'PUT',
      body: { enabled },
      fallbackMessage: 'set auto-rollback setting failed',
    },
  )
}

export function useSetAutoRollback(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<AutoRollbackSetting, ApiError, boolean>({
    mutationFn: (enabled) => putAutoRollback(appName, enabled),
    onSuccess: (result) => {
      queryClient.setQueryData(autoRollbackKeys.detail(appName), result)
    },
  })
}
