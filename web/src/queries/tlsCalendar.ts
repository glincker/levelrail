// Expiry calendar feed tokens and the digest test, /api/v1/tls/calendar and /api/v1/tls/digest.
import { queryOptions } from '@tanstack/react-query'
import { ensureOk, getJSON, retry, sendJSON } from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export type CalendarScope = 'names' | 'counts'

export interface CalendarToken {
  id: string
  name: string
  scope: CalendarScope
  created_at: string
  last_used_at?: string
}

export interface CreatedCalendarToken extends CalendarToken {
  token: string
  path: string
}

export interface DigestTestResult {
  sent: number
  failed: string[]
}

const tokensKey = ['tls-calendar-tokens'] as const

export function calendarTokensQueryOptions() {
  return queryOptions({
    queryKey: tokensKey,
    queryFn: async ({ signal }) =>
      (
        await getJSON<{ tokens: CalendarToken[] }>(
          '/api/v1/tls/calendar/tokens',
          'fetch calendar tokens',
          signal,
        )
      ).tokens,
    retry,
  })
}

export function useCreateCalendarToken() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { name: string; scope: CalendarScope }) => {
      const res = await ensureOk(
        await sendJSON('/api/v1/tls/calendar/tokens', 'POST', v),
        'create calendar token',
      )
      return (await res.json()) as CreatedCalendarToken
    },
    invalidate: [tokensKey],
  })
}

export function useRevokeCalendarToken() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      await ensureOk(
        await fetch(`/api/v1/tls/calendar/tokens/${encodeURIComponent(id)}`, {
          method: 'DELETE',
        }),
        'revoke calendar token',
      )
    },
    invalidate: [tokensKey],
  })
}

export function useTestDigest() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async () => {
      const res = await ensureOk(
        await fetch('/api/v1/tls/digest/test', { method: 'POST' }),
        'send test digest',
      )
      return (await res.json()) as DigestTestResult
    },
    invalidate: [],
  })
}

// ref: 43dc3e2b3828
