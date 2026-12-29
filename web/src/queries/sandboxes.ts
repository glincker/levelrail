// /api/v1/sandboxes (internal/api/sandboxes.go). Env overrides are never returned.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type SandboxStatus = 'building' | 'ready' | 'failed' | 'expired'

export interface Sandbox {
  id: string
  name: string
  kind: string
  owner: string
  project_id: string
  environment_id: string
  source_environment_id?: string
  source_app?: string
  ref: string
  apps: string[]
  urls: string[]
  status: SandboxStatus
  created_at: string
  expires_at: string
}

export interface CreateSandboxInput {
  source_environment_id?: string
  source_app?: string
  ref: string
  name?: string
  ttl_seconds?: number
  env?: Record<string, string>
}

export const sandboxKeys = { all: ['sandboxes'] as const }

const BASE = '/api/v1/sandboxes'
const BUILD_POLL_MS = 5000

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function sandboxesQueryOptions() {
  return queryOptions({
    queryKey: sandboxKeys.all,
    queryFn: async ({ signal }): Promise<Sandbox[]> => {
      return (
        (await apiRequest<Sandbox[] | null>(BASE, {
          fallbackMessage: 'list sandboxes failed',
          signal,
        })) ?? []
      )
    },
    // A building sandbox changes state on its own, so poll only while one is.
    refetchInterval: (query) =>
      query.state.data?.some((s) => s.status === 'building')
        ? BUILD_POLL_MS
        : false,
  })
}

export function useSandboxes() {
  return useQuery(sandboxesQueryOptions())
}

export function useCreateSandbox() {
  return useApiMutation<Sandbox, CreateSandboxInput>({
    fn: async (body) => {
      return apiRequest<Sandbox>(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'create sandbox failed',
      })
    },
    invalidate: [sandboxKeys.all],
  })
}

export function useExtendSandbox() {
  return useApiMutation<Sandbox, { id: string; ttl_seconds: number }>({
    fn: async ({ id, ttl_seconds }) => {
      return apiRequest<Sandbox>(`${BASE}/${encodeURIComponent(id)}/extend`, {
        method: 'POST',
        body: { ttl_seconds },
        fallbackMessage: 'extend sandbox failed',
      })
    },
    invalidate: [sandboxKeys.all],
  })
}

export function useDeleteSandbox() {
  return useApiMutation<void, string>({
    fn: async (id) => {
      const res = await fetch(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
      if (!res.ok) throw await failure(res, 'delete sandbox')
    },
    invalidate: [sandboxKeys.all],
  })
}

// ref: da7c6a2071a6
