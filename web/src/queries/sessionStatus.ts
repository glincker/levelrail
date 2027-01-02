// The caller's own session clock (internal/api/session_limits.go). Reading it
// does not count as activity; extending restarts the idle timeout only.

import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { ssoRequest } from './sso'
import { useApiMutation } from './useApiMutation'

export interface SessionStatus {
  server_time: string
  ends_at: string
  reason: 'idle' | 'lifetime'
  expires_at: string
  idle_expires_at?: string
  notice_seconds: number
  remembered: boolean
  can_extend: boolean
}

const KEY = ['session-status'] as const
const POLL_MIN_MS = 15_000
const POLL_MAX_MS = 5 * 60_000

/** Milliseconds left when the server answered, so a wrong local clock changes nothing. */
export function timeLeft(s: SessionStatus): number {
  return Date.parse(s.ends_at) - Date.parse(s.server_time)
}

/** Reads again right when the warning is due, and at least every few minutes since other tabs move the clock. */
export function nextStatusRead(s: SessionStatus): number {
  const untilNotice = timeLeft(s) - s.notice_seconds * 1000
  return Math.min(POLL_MAX_MS, Math.max(POLL_MIN_MS, untilNotice))
}

export function sessionStatusQueryOptions() {
  return queryOptions({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      ssoRequest<SessionStatus>(
        '/api/v1/auth/session/status',
        undefined,
        undefined,
        signal,
      ),
    // A token session or an older server has no clock to show, so one refusal is enough.
    retry: false,
    refetchInterval: ({ state }) => {
      if (state.error instanceof ApiError) return false
      return state.data ? nextStatusRead(state.data) : POLL_MAX_MS
    },
    // A hidden tab still has to warn in time.
    refetchIntervalInBackground: true,
  })
}

export function useExtendSession() {
  const queryClient = useQueryClient()
  return useApiMutation<SessionStatus>({
    fn: () => ssoRequest<SessionStatus>('/api/v1/auth/session/extend', 'POST'),
    invalidate: [],
    onSuccess: (status) => {
      queryClient.setQueryData(KEY, status)
    },
  })
}

/** Turns "Keep me signed in" on or off for this session. Turning it on may answer step_up_required. */
export function useRememberSession() {
  const queryClient = useQueryClient()
  return async (remember: boolean): Promise<void> => {
    const status = await ssoRequest<SessionStatus>(
      '/api/v1/auth/session/remember',
      'POST',
      { remember },
    )
    queryClient.setQueryData(KEY, status)
    await queryClient.invalidateQueries({ queryKey: ['security'] })
    await queryClient.invalidateQueries({ queryKey: ['session-policy'] })
  }
}
