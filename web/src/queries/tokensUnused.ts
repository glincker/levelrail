import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// GET /api/v1/tokens/unused (internal/api/tokens_unused.go): the caller's own
// idle tokens. Items stay empty while tokens.unused_alert_days is 0 (off).
export interface UnusedToken {
  id: string
  name: string
  abilities: string[]
  created_at: string
  last_used_at?: string
}

export interface UnusedTokensResponse {
  alert_days: number
  items: UnusedToken[]
}

export const tokensUnusedKey = ['tokens', 'unused'] as const

async function fetchUnusedTokens(
  signal?: AbortSignal,
): Promise<UnusedTokensResponse> {
  const body = await apiRequest<Partial<UnusedTokensResponse>>(
    '/api/v1/tokens/unused',
    { signal, fallbackMessage: 'unused tokens' },
  )
  return { alert_days: body.alert_days ?? 0, items: body.items ?? [] }
}

export function tokensUnusedQueryOptions() {
  return queryOptions({
    queryKey: tokensUnusedKey,
    queryFn: ({ signal }) => fetchUnusedTokens(signal),
  })
}

export function useUnusedTokens() {
  return useQuery(tokensUnusedQueryOptions())
}
