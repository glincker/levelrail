// What every routed host really serves, /api/v1/tls/served.
import { queryOptions } from '@tanstack/react-query'
import { ensureOk, getJSON } from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export type ServedStatus =
  'ok' | 'mismatch' | 'expiring' | 'handshake_error' | 'not_covered'

export interface ServedHost {
  host: string
  expected: 'app_upload' | 'library' | 'automatic'
  cert_name?: string
  fingerprint?: string
  issuer?: string
  not_after?: string
  sans?: string[]
  status: ServedStatus
  detail?: string
}

export interface ServedReport {
  checked_at?: string
  interval_minutes: number
  skipped: number
  hosts: ServedHost[] | null
}

const servedKey = ['tls-served'] as const

export function servedQueryOptions() {
  return queryOptions({
    queryKey: servedKey,
    queryFn: ({ signal }) =>
      getJSON<ServedReport>(
        '/api/v1/tls/served',
        'fetch served certificates',
        signal,
      ),
    staleTime: 30_000,
    retry: false,
  })
}

/** Runs the check now; the server refuses a second run within a minute with 429. */
export function useCheckServed() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async () => {
      const res = await ensureOk(
        await fetch('/api/v1/tls/served/check', { method: 'POST' }),
        'check served certificates',
      )
      return (await res.json()) as ServedReport
    },
    invalidate: [servedKey],
  })
}

// ref: f2053185923b
