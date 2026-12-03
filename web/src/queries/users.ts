// Fetchers and hooks for internal/api/users.go: the read-only Users
// settings page, plus create/delete.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { DEDUPE_STALE_MS } from '../lib/queryStale'
import type { Ability } from '../types/token'

export interface UserResource {
  id: string
  email: string
  display_name: string
  has_password: boolean
  providers: string[]
  abilities: Ability[]
  // role is the curated preset (internal/api/roles.go) this user's
  // Abilities exactly matches, e.g. "operator"; absent when Abilities
  // doesn't match any preset (the "Custom" case).
  role?: string
  role_id?: string
  // Set while a temporary role grant runs.
  role_expires_at?: string
  is_first_user: boolean
  created_at: string
  last_login_at?: string
  disabled: boolean
  // Sign-in is refused until the user completes a password reset.
  must_change_password: boolean
}

export interface SetPasswordChangeRequiredRequest {
  id: string
  required: boolean
}

// PUT /api/v1/users/{id}/password-change-required: root only, never for
// the caller's own account. Requiring it ends the user's sessions.
export async function setPasswordChangeRequired(
  req: SetPasswordChangeRequiredRequest,
): Promise<UserResource> {
  const res = await fetch(
    `/api/v1/users/${encodeURIComponent(req.id)}/password-change-required`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ required: req.required }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `update password requirement failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as UserResource
}

export function useSetPasswordChangeRequired() {
  const queryClient = useQueryClient()
  return useMutation<UserResource, ApiError, SetPasswordChangeRequiredRequest>({
    mutationFn: setPasswordChangeRequired,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: userKeys.list() })
    },
  })
}

// CreateUserRequest's abilities/role are mutually exclusive: role, when
// set, takes precedence server-side (resolveAbilities), so callers
// should send exactly one.
export interface CreateUserRequest {
  email: string
  display_name?: string
  password: string
  abilities?: Ability[]
  role?: string
}

export const userKeys = {
  all: ['users'] as const,
  list: () => [...userKeys.all, 'list'] as const,
}

export async function fetchUsers(): Promise<UserResource[]> {
  const res = await fetch('/api/v1/users')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch users failed: ${res.status}`),
    )
  }
  return ((await res.json()) as UserResource[] | null) ?? []
}

export function userListQueryOptions() {
  return queryOptions({
    queryKey: userKeys.list(),
    queryFn: fetchUsers,
    staleTime: DEDUPE_STALE_MS,
  })
}

export function useUsers() {
  return useSuspenseQuery(userListQueryOptions())
}

// POST /api/v1/auth/users: AbilityRoot-gated (internal/api/handleCreateUser's
// own doc comment). The caller picks the new user's Abilities, so only a
// root caller may hand out any subset of them.
export async function createUser(
  req: CreateUserRequest,
): Promise<UserResource> {
  const res = await fetch('/api/v1/auth/users', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `create user failed: ${res.status}`),
    )
  }
  return (await res.json()) as UserResource
}

export function useCreateUser() {
  const queryClient = useQueryClient()
  return useMutation<UserResource, ApiError, CreateUserRequest>({
    mutationFn: createUser,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: userKeys.list() })
    },
  })
}

export async function deleteUser(id: string): Promise<void> {
  const res = await fetch(`/api/v1/users/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `remove user failed: ${res.status}`),
    )
  }
}

export function useDeleteUser() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: deleteUser,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: userKeys.list() })
    },
  })
}

// UpdateUserAbilitiesRequest's abilities/role are mutually exclusive,
// same precedence as CreateUserRequest.
export interface UpdateUserAbilitiesRequest {
  id: string
  abilities?: Ability[]
  role?: string
}

// PUT /api/v1/users/{id}/abilities: AbilityRoot-gated, and the handler
// itself refuses id === the caller's own user (handleUpdateUserAbilities's
// own doc comment, the self-lockout guard). This fetcher has no notion of
// "is this me": EditUserAbilitiesDialog is responsible for never rendering
// its trigger on the caller's own row, and the server enforces the rule
// regardless.
export async function updateUserAbilities(
  req: UpdateUserAbilitiesRequest,
): Promise<UserResource> {
  const res = await fetch(
    `/api/v1/users/${encodeURIComponent(req.id)}/abilities`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(
        req.role ? { role: req.role } : { abilities: req.abilities },
      ),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `update user abilities failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as UserResource
}

export function useUpdateUserAbilities() {
  const queryClient = useQueryClient()
  return useMutation<UserResource, ApiError, UpdateUserAbilitiesRequest>({
    mutationFn: updateUserAbilities,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: userKeys.list() })
    },
  })
}
