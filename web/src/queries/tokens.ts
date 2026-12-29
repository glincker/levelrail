// Query-key factory and fetchers for the /auth/tokens resource
// (internal/api/tokens.go), following the same shared-queryOptions
// pattern queries/apps.ts and queries/deploys.ts already established:
// one options object per query, used by both a route loader's
// queryClient.ensureQueryData call and the component's
// useSuspenseQuery/hook call.
//
// All three endpoints here are session-only (tokens.go's own doc
// comments on handleCreateToken/handleListTokens/handleRevokeToken): a
// bearer token can never mint, list, or revoke another token. That's a
// server-side guarantee, not something this module enforces, but it's
// why this file has no notion of "acting as a token" anywhere in it.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { myCredentialsKey } from './myCredentials'
import type {
  CreateTokenRequest,
  CreateTokenResponse,
  RotateTokenResponse,
  TokenResource,
} from '../types/token'
import { readSignal } from '../lib/apiRequest'

export const tokenKeys = {
  all: ['tokens'] as const,
  list: () => [...tokenKeys.all, 'list'] as const,
}

async function readErrorMessage(
  res: Response,
  fallback: string,
): Promise<string> {
  const body = (await res.json().catch(() => null)) as { error?: string } | null
  return body?.error ?? fallback
}

// GET /api/v1/auth/tokens (internal/api/tokens.go's handleListTokens).
// Revoked tokens stay in this array, they are not filtered out here:
// TokenTable is responsible for rendering their revoked status distinctly,
// not this fetcher for hiding them.
export async function fetchTokens(
  signal?: AbortSignal,
): Promise<TokenResource[]> {
  const res = await fetch('/api/v1/auth/tokens', { signal: readSignal(signal) })
  if (!res.ok) {
    throw new Error(`fetch tokens failed: ${res.status}`)
  }
  return ((await res.json()) as TokenResource[] | null) ?? []
}

export function tokenListQueryOptions() {
  return queryOptions({
    queryKey: tokenKeys.list(),
    queryFn: ({ signal }) => fetchTokens(signal),
  })
}

export function useTokens() {
  return useSuspenseQuery(tokenListQueryOptions())
}

// POST /api/v1/auth/tokens (internal/api/tokens.go's handleCreateToken).
// The response's `token` field is the plaintext credential, present only
// here: CreateTokenDialog is responsible for showing it exactly once and
// never persisting it into any query cache (that's why this mutation
// invalidates the list query on success rather than writing the response
// into it, unlike useUpdateApp's setQueryData pattern in queries/apps.ts:
// caching the plaintext anywhere, even transiently, would work against
// the entire point of "shown once").
export async function createToken(
  req: CreateTokenRequest,
): Promise<CreateTokenResponse> {
  const res = await fetch('/api/v1/auth/tokens', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    throw new Error(
      await readErrorMessage(res, `create token failed: ${res.status}`),
    )
  }
  return (await res.json()) as CreateTokenResponse
}

export function useCreateToken() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createToken,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
    },
  })
}

// DELETE /api/v1/auth/tokens/{id} (internal/api/tokens.go's
// handleRevokeToken). 204 on success, no body to parse.
export async function revokeToken(id: string): Promise<void> {
  const res = await fetch(`/api/v1/auth/tokens/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    throw new Error(
      await readErrorMessage(res, `revoke token failed: ${res.status}`),
    )
  }
}

export function useRevokeToken() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: revokeToken,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
    },
  })
}

// POST /api/v1/auth/tokens/{id}/rotate (internal/api/tokens_rotate.go). The
// response carries the new secret once, so like createToken it is returned to
// the caller and never written into a query cache. Errors keep their status:
// 404 unknown, 403 platform token, 409 already revoked.
export async function rotateToken(id: string): Promise<RotateTokenResponse> {
  const res = await fetch(
    `/api/v1/auth/tokens/${encodeURIComponent(id)}/rotate`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `rotate token failed: ${res.status}`),
    )
  }
  return (await res.json()) as RotateTokenResponse
}

export function useRotateToken() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: rotateToken,
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
      void queryClient.invalidateQueries({ queryKey: myCredentialsKey })
    },
  })
}

// POST /api/v1/auth/tokens/cleanup (internal/api/tokens_cleanup.go). Root only;
// olderThanDays is required; 0 removes every revoked token and sends confirm.
export async function cleanupTokens(
  olderThanDays: number,
): Promise<{ deleted: number }> {
  const res = await fetch('/api/v1/auth/tokens/cleanup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      older_than_days: olderThanDays,
      ...(olderThanDays === 0 ? { confirm: true } : {}),
    }),
  })
  if (!res.ok) {
    throw new Error(
      await readErrorMessage(res, `clean up tokens failed: ${res.status}`),
    )
  }
  return (await res.json()) as { deleted: number }
}

export function useCleanupTokens() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: cleanupTokens,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
    },
  })
}

// PUT /api/v1/auth/tokens/{id}/networks (internal/api/token_networks.go). Session
// only; an empty list lifts the limit. Errors keep their status and code.
export async function setTokenNetworks(vars: {
  id: string
  networks: string[]
}): Promise<string[]> {
  const res = await fetch(
    `/api/v1/auth/tokens/${encodeURIComponent(vars.id)}/networks`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ allowed_networks: vars.networks }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `update token networks failed: ${res.status}`,
      ),
    )
  }
  const body = (await res.json().catch(() => null)) as {
    allowed_networks?: string[]
  } | null
  return body?.allowed_networks ?? []
}

export function useSetTokenNetworks() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: setTokenNetworks,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.all })
    },
  })
}

export function useSetTokenConfirm() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (vars: { id: string; required: boolean }) => {
      const res = await fetch(
        `/api/v1/auth/tokens/${encodeURIComponent(vars.id)}/confirm`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirm_destructive: vars.required }),
        },
      )
      if (!res.ok) {
        throw new Error(
          await readErrorMessage(res, `set confirmation failed: ${res.status}`),
        )
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.all })
    },
  })
}
