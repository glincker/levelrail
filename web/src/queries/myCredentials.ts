import { queryOptions, useQuery } from '@tanstack/react-query'
import {
  activeCliTokens,
  cliTokenStatus,
  listCliTokens,
} from '../lib/cliConnection'
import { ApiError } from '../lib/apiError'
import type { TokenResource } from '../types/token'
import { readSignal } from '../lib/apiRequest'

// GET /api/v1/auth/my-credentials (internal/api/account_credentials.go):
// the caller's own live sessions and active tokens, never a secret.
export interface MyCredentials {
  sessions: unknown[]
  tokens: TokenResource[]
}

export const myCredentialsKey = ['account', 'my-credentials'] as const

const REFETCH_MS = Number(import.meta.env.VITE_CLI_STATUS_REFETCH_MS ?? 30000)

export async function fetchMyCredentials(
  signal?: AbortSignal,
): Promise<MyCredentials> {
  const res = await fetch('/api/v1/auth/my-credentials', {
    cache: 'no-store',
    signal: readSignal(signal),
  })
  if (!res.ok) {
    throw new ApiError(res.status, `my credentials failed: ${res.status}`)
  }
  const body = (await res.json()) as Partial<MyCredentials>
  return { sessions: body.sessions ?? [], tokens: body.tokens ?? [] }
}

export function myCredentialsQueryOptions() {
  return queryOptions({
    queryKey: myCredentialsKey,
    queryFn: ({ signal }) => fetchMyCredentials(signal),
    retry: false,
    staleTime: REFETCH_MS,
    refetchInterval: REFETCH_MS,
  })
}

// Select runs outside render, so the expiry check can read the clock; the
// periodic refetch keeps the answer fresh.
export function useCliTokens() {
  return useQuery({
    ...myCredentialsQueryOptions(),
    select: (data) => activeCliTokens(data.tokens, Date.now()),
  })
}

// While a pairing command waits to be run, poll fast so the new CLI shows up.
const PAIRING_POLL_MS = Number(import.meta.env.VITE_CLI_PAIRING_POLL_MS ?? 3000)

export function useCliTokenRows(enabled: boolean, waiting = false) {
  return useQuery({
    ...myCredentialsQueryOptions(),
    enabled,
    refetchInterval: waiting ? PAIRING_POLL_MS : REFETCH_MS,
    select: (data) => {
      const now = Date.now()
      return listCliTokens(data.tokens).map((token) => ({
        token,
        status: cliTokenStatus(token, now),
      }))
    },
  })
}
