// /api/v1/apps/{name}/build-hooks (internal/api/build_hooks.go): secret incoming URLs that build and deploy an app.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '@/lib/apiRequest'

export interface BuildHook {
  id: string
  name: string
  branch?: string
  created_at: string
  last_triggered_at?: string
  last_result?: string
  trigger_count: number
  /** Source ranges that may call the hook; empty allows any address. */
  allowed_cidrs?: string[]
  /** Latest authenticated call, including refused ones. */
  last_used_at?: string
  /** Latest refused call, kept apart from last_result. */
  last_refusal?: string
  /** Set only on create and rotate, the one time the secret URL is visible. */
  path?: string
  token?: string
}

export interface CreateBuildHookInput {
  name: string
  branch: string
  allowed_cidrs?: string[]
}

/** The server refuses a missing or empty list; clearing must say allow_any. */
export type UpdateBuildHookAllowlistInput =
  { id: string; allowed_cidrs: string[] } | { id: string; allow_any: true }

/** splitCidrs turns a comma or space separated field into entries; the server validates and canonicalizes them. */
export function splitCidrs(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((part) => part.trim())
    .filter(Boolean)
}

export interface BuildHookRequest {
  id: string
  received_at: string
  outcome: 'accepted' | 'refused'
  reason?: string
  result?: string
  ref?: string
  sha?: string
  replay_of?: string
}

export const buildHookKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'build-hooks'] as const,
  requests: (appName: string, id: string) =>
    [...appKeys.detail(appName), 'build-hooks', id, 'requests'] as const,
}

function base(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}/build-hooks`
}

export function buildHooksQueryOptions(appName: string) {
  return queryOptions({
    queryKey: buildHookKeys.list(appName),
    queryFn: async ({ signal }) =>
      await apiRequest<BuildHook[]>(base(appName), {
        signal,
        fallbackMessage: 'fetch build hooks failed',
      }),
  })
}

export function useBuildHooks(appName: string) {
  return useSuspenseQuery(buildHooksQueryOptions(appName))
}

function useInvalidateHooks(appName: string) {
  const queryClient = useQueryClient()
  return () =>
    queryClient.invalidateQueries({ queryKey: buildHookKeys.list(appName) })
}

export function useCreateBuildHook(appName: string) {
  const invalidate = useInvalidateHooks(appName)
  return useMutation<BuildHook, ApiError, CreateBuildHookInput>({
    mutationFn: async (input) =>
      await apiRequest<BuildHook>(base(appName), {
        method: 'POST',
        body: input,
        fallbackMessage: 'create build hook failed',
      }),
    onSuccess: () => void invalidate(),
  })
}

export function useUpdateBuildHookAllowlist(appName: string) {
  const invalidate = useInvalidateHooks(appName)
  return useMutation<BuildHook, ApiError, UpdateBuildHookAllowlistInput>({
    mutationFn: async ({ id, ...body }) =>
      await apiRequest<BuildHook>(
        `${base(appName)}/${encodeURIComponent(id)}`,
        {
          method: 'PATCH',
          body: body,
          fallbackMessage: 'update build hook failed',
        },
      ),
    onSuccess: () => void invalidate(),
  })
}

export function useRotateBuildHook(appName: string) {
  const invalidate = useInvalidateHooks(appName)
  return useMutation<BuildHook, ApiError, string>({
    mutationFn: async (id) =>
      await apiRequest<BuildHook>(
        `${base(appName)}/${encodeURIComponent(id)}/rotate`,
        { method: 'POST', fallbackMessage: 'rotate build hook failed' },
      ),
    onSuccess: () => void invalidate(),
  })
}

export function useRevokeBuildHook(appName: string) {
  const invalidate = useInvalidateHooks(appName)
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      await apiRequest(`${base(appName)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'revoke build hook failed',
      })
    },
    onSuccess: () => void invalidate(),
  })
}

export function useBuildHookRequests(appName: string, id: string) {
  return useQuery({
    queryKey: buildHookKeys.requests(appName, id),
    queryFn: async ({ signal }) =>
      await apiRequest<BuildHookRequest[]>(
        `${base(appName)}/${encodeURIComponent(id)}/requests`,
        { signal, fallbackMessage: 'fetch build hook requests failed' },
      ),
  })
}

export function useRunBuildHookRequest(appName: string, id: string) {
  const invalidate = useInvalidateHooks(appName)
  return useMutation<BuildHookRequest, ApiError, string>({
    mutationFn: async (requestId) =>
      await apiRequest<BuildHookRequest>(
        `${base(appName)}/${encodeURIComponent(id)}/requests/${encodeURIComponent(requestId)}/run`,
        { method: 'POST', fallbackMessage: 'run build hook request failed' },
      ),
    onSuccess: () => void invalidate(),
  })
}
