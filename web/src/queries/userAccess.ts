// Role assignment and environment grants (internal/api/roles_handlers.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { EnvApiError } from './envProtection'
import { userKeys } from './users'
import type { UserResource } from './users'

export interface EnvironmentChoice {
  id: string
  name: string
  kind?: string
}

export const userAccessKeys = {
  grants: (userId: string) => ['users', 'grants', userId] as const,
  environments: () => ['access', 'environments'] as const,
}

async function failed(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export async function fetchGrants(
  userId: string,
  signal?: AbortSignal,
): Promise<string[]> {
  return (
    await apiRequest<{ environment_ids: string[] }>(
      `/api/v1/users/${encodeURIComponent(userId)}/environment-grants`,
      { fallbackMessage: 'fetch environment grants failed', signal },
    )
  ).environment_ids
}

export function grantsQueryOptions(userId: string) {
  return queryOptions({
    queryKey: userAccessKeys.grants(userId),
    queryFn: ({ signal }) => fetchGrants(userId, signal),
  })
}

export async function fetchEnvironmentChoices(
  signal?: AbortSignal,
): Promise<EnvironmentChoice[]> {
  return (
    (await apiRequest<EnvironmentChoice[] | null>('/api/v1/environments', {
      fallbackMessage: 'fetch environments failed',
      signal,
    })) ?? []
  )
}

export function useEnvironmentChoices(enabled: boolean) {
  return useQuery({
    queryKey: userAccessKeys.environments(),
    queryFn: ({ signal }) => fetchEnvironmentChoices(signal),
    enabled,
  })
}

export interface AssignRoleRequest {
  userId: string
  // Omitted writes only the grants, so a running expiry is left alone.
  roleId?: string
  environmentIds?: string[]
  // A Go duration such as "8h"; omitted means permanent.
  expiresIn?: string
}

// Grants are written after the role so a role change that fails never
// leaves grants saved for a user who still holds the old role.
async function putRole(
  base: string,
  roleId: string,
  expiresIn?: string,
): Promise<UserResource> {
  const roleRes = await fetch(`${base}/role`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ role_id: roleId, expires_in: expiresIn }),
  })
  // Throws EnvApiError so useStepUpGate can catch step_up_required.
  if (!roleRes.ok) {
    const body = (await roleRes.json().catch(() => null)) as {
      error?: string
      code?: string
    } | null
    throw new EnvApiError(
      roleRes.status,
      body?.error ?? `set role failed: ${roleRes.status}`,
      body?.code ?? '',
    )
  }
  return (await roleRes.json()) as UserResource
}

export async function assignRole(
  req: AssignRoleRequest,
): Promise<UserResource | null> {
  const base = `/api/v1/users/${encodeURIComponent(req.userId)}`
  const user = req.roleId
    ? await putRole(base, req.roleId, req.expiresIn)
    : null
  if (req.environmentIds) {
    const grantsRes = await fetch(`${base}/environment-grants`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ environment_ids: req.environmentIds }),
    })
    if (!grantsRes.ok) {
      throw await failed(grantsRes, 'set environment grants')
    }
  }
  return user
}

export function useAssignRole() {
  const queryClient = useQueryClient()
  return useMutation<UserResource | null, ApiError, AssignRoleRequest>({
    mutationFn: assignRole,
    onSuccess: (_user, req) => {
      void queryClient.invalidateQueries({ queryKey: userKeys.list() })
      void queryClient.invalidateQueries({ queryKey: ['roles'] })
      void queryClient.invalidateQueries({
        queryKey: userAccessKeys.grants(req.userId),
      })
    },
  })
}
