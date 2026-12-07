// Read-only deploy log links: POST /api/v1/apps/{name}/deploys/{id}/share,
// GET /deploy-log-shares and DELETE /deploy-log-shares/{id} (internal/api/deploy_log_shares.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
    queryFn: async (): Promise<DeployLogShareList> => {
      const res = await fetch(`${base(app)}/deploy-log-shares`)
      if (!res.ok) return failed(res, 'load deploy log links')
      return (await res.json()) as DeployLogShareList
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
      const res = await fetch(
        `${base(app)}/deploys/${encodeURIComponent(deployId)}/share`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ttl }),
        },
      )
      if (!res.ok) return failed(res, 'create deploy log link')
      return (await res.json()) as DeployLogShareCreated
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
