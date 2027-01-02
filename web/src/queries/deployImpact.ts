import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { DeployImpact } from '../types/deployImpact'
import { appKeys } from './apps'

// The after window is still filling, so ask again now and then.
const FILLING_POLL_MS = 60_000

export function useDeployImpact(app: string, deployId: string) {
  return useQuery({
    queryKey: [...appKeys.detail(app), 'deploy-impact', deployId],
    queryFn: ({ signal }) =>
      apiRequest<DeployImpact>(
        `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(deployId)}/impact`,
        {
          signal,
          priority: 'low',
          fallbackMessage: 'load deploy impact failed',
        },
      ),
    refetchInterval: (q) =>
      q.state.data?.before && !q.state.data.complete ? FILLING_POLL_MS : false,
  })
}

// ref: 4c61587eda6d
