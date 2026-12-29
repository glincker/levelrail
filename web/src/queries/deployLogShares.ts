// Read-only deploy log links: POST /api/v1/apps/{name}/deploys/{id}/share,
// GET /deploy-log-shares and DELETE /deploy-log-shares/{id} (internal/api/deploy_log_shares.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface DeployLogShare {
  id: string
  deploy_id: string
  created_by: string
  created_at: string
  expires_at: string
  view_count: number
  last_viewed_at?: string
}

export interface DeployLogShareList {
  enabled: boolean
  max_ttl_seconds: number
  shares: DeployLogShare[]
}

export interface DeployLogShareCreated {
  id: string
  path: string
  url: string
  expires_at: string
}

export const deployLogShareKeys = {
  list: (app: string) => ['apps', app, 'deploy-log-shares'] as const,
}

const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

async function failed(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function deployLogSharesQueryOptions(app: string) {
  return queryOptions({
    queryKey: deployLogShareKeys.list(app),
    queryFn: async ({ signal }): Promise<DeployLogShareList> => {
      return apiRequest<DeployLogShareList>(`${base(app)}/deploy-log-shares`, {
        fallbackMessage: 'load deploy log links failed',
        signal,
      })
    },
  })
}

export function useDeployLogShares(app: string) {
  return useQuery(deployLogSharesQueryOptions(app))
}

export function useCreateDeployLogShare(app: string, deployId: string) {
  return useApiMutation<DeployLogShareCreated, string>({
    meta: { errorToast: false },
    fn: async (ttl) => {
      return apiRequest<DeployLogShareCreated>(
        `${base(app)}/deploys/${encodeURIComponent(deployId)}/share`,
        {
          method: 'POST',
          body: { ttl },
          fallbackMessage: 'create deploy log link failed',
        },
      )
    },
    invalidate: [deployLogShareKeys.list(app)],
  })
}

export function useRevokeDeployLogShare(app: string) {
  return useApiMutation<void, string>({
    fn: async (id) => {
      const res = await fetch(
        `${base(app)}/deploy-log-shares/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) return failed(res, 'revoke deploy log link')
    },
    invalidate: [deployLogShareKeys.list(app)],
  })
}

// ref: 25164d966134
