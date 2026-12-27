// GET/PUT /api/v1/settings/deploy-freeze (internal/api/deploy_safety.go):
// freeze windows that apply to every app. PUT needs root.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import type { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { DeployFreeze, FreezeWindow } from './deployFreeze'
import { pollMs } from '@/lib/pollTier'

export const globalDeployFreezeKey = ['settings', 'deploy-freeze'] as const

const URL = '/api/v1/settings/deploy-freeze'

export function useGlobalDeployFreeze() {
  return useQuery({
    queryKey: globalDeployFreezeKey,
    queryFn: ({ signal }) =>
      apiRequest<DeployFreeze>(URL, {
        signal,
        fallbackMessage: 'load fleet-wide freeze failed',
      }),
    retry: false,
    refetchInterval: pollMs('idle'),
  })
}

export function useSetGlobalDeployFreeze() {
  const queryClient = useQueryClient()
  return useApiMutation<DeployFreeze, FreezeWindow[], ApiError>({
    fn: (windows) =>
      apiRequest<DeployFreeze>(URL, {
        method: 'PUT',
        body: { windows },
        fallbackMessage: 'save fleet-wide freeze failed',
      }),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(globalDeployFreezeKey, data)
      // Every app card lists these windows as inherited.
      void queryClient.invalidateQueries({
        predicate: (q) =>
          q.queryKey.at(-1) === 'deploy-freeze' && q.queryKey[0] !== 'settings',
      })
    },
  })
}

// ref: afc082f47efb
