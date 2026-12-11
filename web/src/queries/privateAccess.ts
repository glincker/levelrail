import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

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

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function privateAccessQueryOptions() {
  return queryOptions({
    queryKey: privateAccessKeys.all,
    queryFn: async (): Promise<PrivateAccessStatus> => {
      const res = await fetch('/api/v1/system/private-access')
      if (!res.ok) throw await failure(res, 'fetch private access')
      return (await res.json()) as PrivateAccessStatus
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
      const res = await fetch('/api/v1/system/private-access/apply', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ apps }),
      })
      if (!res.ok) throw await failure(res, 'apply private access')
      return (await res.json()) as PrivateAccessApplyResult
    },
    invalidate: [privateAccessKeys.all],
  })
}

export function useRevertPrivateAccess() {
  return useApiMutation<PrivateAccessRevertResult, string[]>({
    meta: { errorToast: false },
    fn: async (apps) => {
      const res = await fetch('/api/v1/system/private-access/revert', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ apps }),
      })
      if (!res.ok) throw await failure(res, 'revert private access')
      return (await res.json()) as PrivateAccessRevertResult
    },
    invalidate: [privateAccessKeys.all],
  })
}

// ref: af264a5e761a
