import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'

export interface PrivateAccessLink {
  name: string
  kind: 'tailscale' | 'wireguard'
  addresses: string[]
}

export interface PrivateAccessExposure {
  app: string
  kind: 'port' | 'route'
  detail: string
  bind?: string
  scope: 'public' | 'private' | 'loopback'
}

// Matches internal/api's privateAccessResource.
export interface PrivateAccessStatus {
  detected: boolean
  links: PrivateAccessLink[]
  selected?: string
  address?: string
  enabled: boolean
  dashboard_url?: string
  urls: { app: string; url: string }[]
  apps: { app: string; eligible: boolean; reason?: string }[]
  exposures: PrivateAccessExposure[]
  rebound: PrivateAccessRebound[]
  public: PrivateAccessExposure[]
  public_fingerprint: string
}

export interface PrivateAccessRebound {
  app: string
  address: string
  previous?: string
  stale: boolean
  hint?: string
}

export interface PrivateAccessRevertResult {
  reverted: string[]
  skipped: { app: string; reason?: string }[]
}

export interface PrivateAccessApplyResult {
  applied: string[]
  skipped: { app: string; reason?: string }[]
  before: PrivateAccessExposure[]
  after: PrivateAccessExposure[]
  diff: { added: PrivateAccessExposure[]; removed: PrivateAccessExposure[] }
}

export const privateAccessKeys = {
  all: ['private-access'] as const,
}

export function privateAccessQueryOptions() {
  return queryOptions({
    queryKey: privateAccessKeys.all,
    queryFn: async ({ signal }): Promise<PrivateAccessStatus> => {
      return apiRequest<PrivateAccessStatus>('/api/v1/system/private-access', {
        fallbackMessage: 'fetch private access failed',
        signal,
      })
    },
    staleTime: 10_000,
  })
}

export function usePrivateAccess() {
  return useQuery(privateAccessQueryOptions())
}

export function useApplyPrivateAccess() {
  return useApiMutation<PrivateAccessApplyResult, string[]>({
    meta: { errorToast: false },
    fn: async (apps) => {
      return apiRequest<PrivateAccessApplyResult>(
        '/api/v1/system/private-access/apply',
        {
          method: 'POST',
          body: { apps },
          fallbackMessage: 'apply private access failed',
        },
      )
    },
    invalidate: [privateAccessKeys.all],
  })
}

export function useRevertPrivateAccess() {
  return useApiMutation<PrivateAccessRevertResult, string[]>({
    meta: { errorToast: false },
    fn: async (apps) => {
      return apiRequest<PrivateAccessRevertResult>(
        '/api/v1/system/private-access/revert',
        {
          method: 'POST',
          body: { apps },
          fallbackMessage: 'revert private access failed',
        },
      )
    },
    invalidate: [privateAccessKeys.all],
  })
}

// ref: af264a5e761a
