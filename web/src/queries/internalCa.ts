// The root of the built-in CA for internal names, /api/v1/tls/internal-ca.
import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { getJSON } from './tlsLibrary'

export interface InternalCa {
  pem: string
  fingerprint_sha256: string
  subject: string
  not_after: string
  hosts: string[] | null
}

export function internalCaQueryOptions() {
  return queryOptions({
    queryKey: ['tls-internal-ca'] as const,
    queryFn: ({ signal }) =>
      getJSON<InternalCa>(
        '/api/v1/tls/internal-ca',
        'fetch internal CA',
        signal,
      ),
    // 404 means no internal name was served yet, which retrying cannot change.
    retry: (count, error: Error) =>
      count < 2 && !(error instanceof ApiError && error.status < 500),
    staleTime: 60_000,
  })
}

export interface InternalCaLink {
  profile_path: string
  certificate_path: string
  dashboard_url?: string
  expires_at: string
}

export const INTERNAL_CA_PROFILE_URL =
  '/api/v1/tls/internal-ca/file?format=mobileconfig'
export const INTERNAL_CA_CER_URL = '/api/v1/tls/internal-ca/file?format=cer'

// A browser clock that runs ahead must not turn the refresh into a tight loop.
const MIN_REFRESH_MS = 60_000

/** Short-lived paths a phone opens without signing in; renewed while shown. */
export function internalCaLinkQueryOptions() {
  return queryOptions({
    queryKey: ['tls-internal-ca', 'link'] as const,
    queryFn: ({ signal }) =>
      getJSON<InternalCaLink>(
        '/api/v1/tls/internal-ca/link',
        'fetch internal CA link',
        signal,
      ),
    retry: false,
    gcTime: 0,
    staleTime: 0,
    refetchInterval: (query) =>
      query.state.data
        ? Math.max(
            MIN_REFRESH_MS,
            Date.parse(query.state.data.expires_at) - Date.now(),
          )
        : false,
  })
}

// ref: d6c37dfa6ddc
