// Cancel, digest-pinned rollback and the cancel-superseded setting:
// POST /api/v1/apps/{name}/deploys/{deployId}/cancel and .../rollback,
// GET/PUT /api/v1/apps/{name}/cancel-superseded (internal/api/deploy_cancel.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type { DeployAttempt } from '../types/deployAttempt'
import { appKeys } from './apps'
import { deployAttemptKeys } from './deployAttempts'
import { applyTriggerDeployResult } from './deploys'
import type { TriggerDeployResult } from './deploys'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export async function postJson<T>(
  url: string,
  body: unknown,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, {
    method: 'POST',
    body,
    fallbackMessage: `${what} failed`,
    signal,
  })
}

export function useCancelDeploy(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<DeployAttempt, ApiError, string>({
    mutationFn: (deployId) =>
      postJson<DeployAttempt>(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/cancel`,
        {},
        'cancel deploy',
      ),
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(appName),
      })
    },
  })
}

export interface RollbackToInput {
  deployId: string
  confirm?: boolean
  overrideFreeze?: boolean
  overrideReason?: string
}

/** A rollback result carries serving ('pending' until the ingress picks up a Pages rollback). */
export type RollbackResult = TriggerDeployResult & { serving?: string }

export function useRollbackToDeploy(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<RollbackResult, ApiError, RollbackToInput>({
    mutationFn: (input) =>
      postJson<RollbackResult>(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(input.deployId)}/rollback`,
        {
          confirm: input.confirm ?? false,
          override_freeze: input.overrideFreeze ?? false,
          override_reason: input.overrideReason ?? '',
        },
        'roll back deploy',
      ),
    onSuccess: (result) =>
      applyTriggerDeployResult(queryClient, appName, result),
  })
}

export interface CancelSupersededSetting {
  enabled: boolean
}

export const cancelSupersededKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'cancel-superseded'] as const,
}

export function cancelSupersededQueryOptions(appName: string) {
  return queryOptions({
    queryKey: cancelSupersededKeys.detail(appName),
    queryFn: async ({ signal }): Promise<CancelSupersededSetting> => {
      return apiRequest<CancelSupersededSetting>(
        `/api/v1/apps/${encodeURIComponent(appName)}/cancel-superseded`,
        { fallbackMessage: 'fetch cancel-superseded setting failed', signal },
      )
    },
  })
}

export function useCancelSuperseded(appName: string) {
  return useQuery(cancelSupersededQueryOptions(appName))
}

export function useSetCancelSuperseded(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<CancelSupersededSetting, ApiError, boolean>({
    mutationFn: async (enabled) => {
      return apiRequest<CancelSupersededSetting>(
        `/api/v1/apps/${encodeURIComponent(appName)}/cancel-superseded`,
        {
          method: 'PUT',
          body: { enabled },
          fallbackMessage: 'set cancel-superseded setting failed',
        },
      )
    },
    onSuccess: (result) => {
      queryClient.setQueryData(cancelSupersededKeys.detail(appName), result)
    },
  })
}
